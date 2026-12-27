package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"tuneport/internal/portable"
	"tuneport/internal/search"
	"tuneport/internal/spotify"
)

// Only the small index files are read when opening History.
type LocalEntry struct {
	ID, Kind, When, Title  string
	Total, Complete, Links int
}

type localData struct {
	Source           []search.Source `json:",omitempty"`
	Account, Mode    string
	Catalogs, Manual bool
	Rows             []search.Result `json:",omitempty"`
}

type edits struct {
	Choices    map[int]string
	Duplicates bool
	// Offline review positions never move, even when Kworb adds candidates.
	Marks    []string       `json:",omitempty"`
	JobMarks map[int]string `json:",omitempty"`
}

type SavedReview struct {
	ID, SearchAfter                      string
	Rows                                 []search.Result
	Source                               []search.Source
	Choices                              []string
	Marks                                []string
	Duplicates, Resume, Manual, Catalogs bool
	Mode                                 string
}

func (e edits) reviewMarks(rows []search.Result) []string {
	marks := make([]string, len(rows))
	for i, r := range rows {
		if i < len(e.Marks) {
			marks[i] = e.Marks[i]
		} else if r.Status == "skipped" {
			marks[i] = "skip"
		} else if choice, edited := e.Choices[i]; edited && choice == "" {
			// Old saves wrote an empty choice for every unselected row.
			marks[i] = "legacy"
		}
	}
	return marks
}

var localID = regexp.MustCompile(`^(job-[a-f0-9]{64}|(copy|review)-[a-f0-9]{32})$`)

func (a *App) localPath(id, suffix string) string {
	return filepath.Join(a.dir, id+suffix)
}

func (a *App) readLocal(id, suffix string, value any) error {
	if !localID.MatchString(id) {
		return errors.New("Неизвестная запись истории")
	}
	b, err := os.ReadFile(a.localPath(id, suffix))
	if err != nil {
		return err
	}
	// Older history entries are plain JSON. Only data snapshots are compressed;
	// the small index and append-only checkpoint remain independently readable.
	if suffix == ".data" && bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
		reader, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return err
		}
		defer reader.Close()
		dec := json.NewDecoder(reader)
		if err := dec.Decode(value); err != nil {
			return err
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			if err != nil {
				return err
			}
			return errors.New("Лишние данные в сохранённом списке")
		}
		return nil
	}
	return json.Unmarshal(b, value)
}

func (a *App) LocalHistory() ([]LocalEntry, error) {
	a.work.Lock()
	defer a.work.Unlock()
	return a.localHistory()
}

func (a *App) localHistory() ([]LocalEntry, error) {
	files, err := os.ReadDir(a.dir)
	if err != nil {
		return nil, err
	}
	var list []LocalEntry
	for _, f := range files {
		if filepath.Ext(f.Name()) == ".jsonl" {
			id := strings.TrimSuffix(f.Name(), ".jsonl")
			if !strings.HasPrefix(id, "job-") || !localID.MatchString(id) {
				continue
			}
			if _, err := os.Stat(a.localPath(id, ".meta")); !errors.Is(err, os.ErrNotExist) {
				continue
			}
			// Older builds kept only processed positions, without the original list.
			total, _, title, err := a.checkpointSummary(id)
			info, statErr := f.Info()
			if err != nil || statErr != nil || total == 0 {
				continue
			}
			entry := LocalEntry{ID: id, Kind: "review", Title: title,
				Total: total, When: info.ModTime().UTC().Format(time.RFC3339Nano)}
			_ = writeFile(a.localPath(id, ".meta"), entry)
			list = append(list, entry)
			continue
		}
		if filepath.Ext(f.Name()) != ".meta" {
			continue
		}
		id := f.Name()[:len(f.Name())-5]
		var entry LocalEntry
		if a.readLocal(id, ".meta", &entry) == nil && entry.ID == id {
			if entry.Kind == "job" && entry.Complete < entry.Total {
				// The process may have exited before the final index update.
				if info, err := os.Stat(a.localPath(id, ".jsonl")); err == nil {
					if updated, err := time.Parse(time.RFC3339Nano, entry.When); err == nil && info.ModTime().After(updated) {
						if _, done, _, err := a.checkpointSummary(id); err == nil {
							entry.Complete = done
							entry.When = info.ModTime().UTC().Format(time.RFC3339Nano)
							_ = writeFile(a.localPath(id, ".meta"), entry)
						}
					}
				}
			}
			list = append(list, entry)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].When > list[j].When })
	return list, nil
}

// Recover counts without allocating the candidates of every historical track.
func (a *App) checkpointSummary(id string) (int, int, string, error) {
	f, err := os.Open(a.localPath(id, ".jsonl"))
	if err != nil {
		return 0, 0, "", err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(nil, portable.MaxLine+2)
	complete := map[int]bool{}
	first, title := -1, ""
	for scan.Scan() {
		var item struct {
			Index  int
			Result struct {
				Source  struct{ Title string }
				Pending bool
				Status  string
			}
		}
		if json.Unmarshal(scan.Bytes(), &item) != nil || item.Index < 0 || item.Result.Status == "" {
			continue
		}
		complete[item.Index] = !item.Result.Pending
		if first < 0 || item.Index <= first {
			first, title = item.Index, item.Result.Source.Title
		}
	}
	done := 0
	for _, ok := range complete {
		if ok {
			done++
		}
	}
	return len(complete), done, title, scan.Err()
}

func (a *App) legacyRows(id string) ([]search.Result, error) {
	f, err := os.Open(a.localPath(id, ".jsonl"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(nil, portable.MaxLine+2)
	byIndex := map[int]search.Result{}
	for scan.Scan() {
		var item savedRow
		if json.Unmarshal(scan.Bytes(), &item) == nil && item.Index >= 0 && item.Result.Status != "" {
			byIndex[item.Index] = item.Result
		}
	}
	var indices []int
	for i := range byIndex {
		indices = append(indices, i)
	}
	sort.Ints(indices)
	var rows []search.Result
	for _, i := range indices {
		rows = append(rows, byIndex[i])
	}
	return rows, scan.Err()
}

// A resumed job keeps its checkpoint even if another transfer changed decisions.
func (a *App) resumeID(src []search.Source, s Settings, fallback string) string {
	var data localData
	if strings.HasPrefix(a.active, "job-") && a.readLocal(a.active, ".data", &data) == nil &&
		data.Account == a.account && data.Mode == s.Mode && data.Manual == s.Manual &&
		data.Catalogs == s.Catalogs && slices.Equal(src, data.Source) {
		return a.active
	}
	return fallback
}

func (a *App) record(entry LocalEntry, data localData) error {
	entry.When = time.Now().UTC().Format(time.RFC3339Nano)
	var buf bytes.Buffer
	z, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(z).Encode(data); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	if err := writeBytes(a.localPath(entry.ID, ".data"), buf.Bytes()); err != nil {
		return err
	}
	return writeFile(a.localPath(entry.ID, ".meta"), entry)
}

func (a *App) snapshot(kind string, rows []search.Result, links int, duplicates bool) (string, error) {
	if len(rows) == 0 {
		return "", nil
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	id := fmt.Sprintf("%s-%x", kind, nonce)
	entry := LocalEntry{ID: id, Kind: kind, Total: len(rows), Links: links, Title: rows[0].Source.Title}
	for _, r := range rows {
		if !r.Pending {
			entry.Complete++
		}
	}
	if err := writeFile(a.localPath(id, ".edits"), edits{Duplicates: duplicates}); err != nil {
		return "", err
	}
	return id, a.record(entry, localData{Rows: rows})
}

func (a *App) SaveReview(choices []string, duplicates bool, marks []string, reviewID string) error {
	a.work.Lock()
	defer a.work.Unlock()
	if reviewID != a.active {
		return errors.New("Обновите результаты поиска")
	}
	if a.active == "" {
		return nil
	}
	if _, _, err := reviewOutput(a.rows, choices, duplicates); err != nil {
		return err
	}
	e := edits{Choices: map[int]string{}, Duplicates: duplicates}
	if strings.HasPrefix(a.active, "review-") {
		if len(marks) != len(choices) {
			return errors.New("Обновите результаты поиска")
		}
		e.Marks = marks
	} else {
		e.JobMarks = make(map[int]string)
	}
	for i, row := range a.rows {
		if !row.Pending {
			key := i
			if strings.HasPrefix(a.active, "job-") {
				key = row.Source.Order
				if i < len(marks) {
					e.JobMarks[key] = marks[i]
				}
			}
			e.Choices[key] = choices[i]
		}
	}
	return writeFile(a.localPath(a.active, ".edits"), e)
}

func (a *App) saved(id string) (SavedReview, error) {
	var out SavedReview
	var data localData
	if err := a.readLocal(id, ".data", &data); err != nil {
		if !errors.Is(err, os.ErrNotExist) || !strings.HasPrefix(id, "job-") {
			return out, err
		}
		data.Rows, err = a.legacyRows(id)
		if err != nil {
			return out, err
		}
	}
	var e edits
	if err := a.readLocal(id, ".edits", &e); err != nil && !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	out.Duplicates = e.Duplicates
	out.Rows = data.Rows
	if strings.HasPrefix(id, "review-") {
		out.Marks = e.reviewMarks(out.Rows)
	}
	if len(data.Source) > 0 {
		rows := make([]search.Result, len(data.Source))
		if err := restore(a.localPath(id, ".jsonl"), data.Source, rows); err != nil {
			return out, err
		}
		out.Source, out.Rows = data.Source, search.SortedResults(rows)
		out.Mode, out.Catalogs, out.Manual = data.Mode, data.Catalogs, data.Manual
		out.Resume = a.account != "" && a.account == data.Account
	}
	out.applyChoices(id, e)
	return out, nil
}

func (out *SavedReview) applyChoices(id string, e edits) {
	for i := range out.Rows {
		r := &out.Rows[i]
		key := i
		if strings.HasPrefix(id, "job-") {
			key = r.Source.Order
			mark, known := e.JobMarks[key]
			if choice, edited := e.Choices[key]; !known && edited && choice == "" {
				mark = "legacy"
			}
			out.Marks = append(out.Marks, mark)
		}
		choice, edited := e.Choices[key]
		if !edited && !r.Pending && (r.Status == "auto" || r.Status == "manual") && len(r.Candidates) > 0 {
			choice = r.Candidates[0].Track.ID
		}
		if edited && choice != "" {
			found := false
			for _, c := range r.Candidates {
				if c.Track.ID == choice {
					found = true
					break
				}
			}
			if !found && search.TrackID("https://open.spotify.com/track/"+choice) == choice {
				r.Candidates = append(r.Candidates, search.Candidate{Origin: "pasted", Track: spotify.Track{ID: choice, Name: "Ссылка вручную · " + choice}})
			}
		}
		out.Choices = append(out.Choices, choice)
	}
}

func (a *App) CanResume(id string) (bool, error) {
	a.work.Lock()
	defer a.work.Unlock()
	var data localData
	if err := a.readLocal(id, ".data", &data); err != nil {
		return false, err
	}
	return a.account != "" && a.account == data.Account, nil
}

func (a *App) OpenLocal(id string) (SavedReview, error) {
	a.work.Lock()
	defer a.work.Unlock()
	out, err := a.saved(id)
	if err != nil {
		return out, err
	}
	out.ID = id
	if len(out.Source) != 0 {
		clientID := a.clientID
		if a.account == "" {
			clientID = a.Settings().ClientID
		}
		out.SearchAfter, err = a.searchAfter(clientID)
		if err != nil {
			return out, err
		}
	}
	a.rows, a.offline, a.active = out.Rows, true, id
	if strings.HasPrefix(id, "copy-") {
		a.active = ""
	}
	return out, nil
}

func (a *App) CopyLocal(id string) (int, error) {
	a.work.Lock()
	defer a.work.Unlock()
	out, err := a.saved(id)
	if err != nil {
		return 0, err
	}
	links, _, err := reviewOutput(out.Rows, out.Choices, out.Duplicates)
	if err != nil {
		return 0, err
	}
	if len(links) == 0 {
		return 0, errors.New("Нет выбранных треков")
	}
	return len(links), runtime.ClipboardSetText(a.ctx, strings.Join(links, "\r\n"))
}

func (a *App) DeleteLocal(id string) error {
	a.work.Lock()
	defer a.work.Unlock()
	return a.deleteLocal(id)
}

var localSuffixes = []string{".jsonl", ".edits", ".data", ".meta"}

func (a *App) deleteLocal(id string) error {
	if !localID.MatchString(id) {
		return errors.New("Неизвестная запись истории")
	}
	for _, suffix := range localSuffixes {
		err := os.Remove(a.localPath(id, suffix))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if a.active == id {
		a.active = ""
	}
	return nil
}
