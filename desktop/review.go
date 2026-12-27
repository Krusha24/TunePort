package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"tuneport/internal/portable"
	"tuneport/internal/search"
	"tuneport/internal/spotify"
)

// Review files are never used as authorization to change a Spotify library.
func (a *App) Review(src []search.Source) (*SavedReview, error) {
	a.work.Lock()
	defer a.work.Unlock()
	var rows []search.Result
	if len(src) > 0 {
		for _, s := range src {
			rows = append(rows, search.Result{Source: s, Status: "none"})
		}
	} else {
		name, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: a.text("Открыть результаты или черновик", "Open results or draft"), Filters: []runtime.FileFilter{{DisplayName: "TunePort", Pattern: "*.jsonl"}}})
		if err != nil || name == "" {
			return nil, err
		}
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		rows, err = portable.ReadResults(f)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			r := &rows[i]
			if r.Status != "skipped" && (len(r.Candidates) == 0 || !portable.Usable(r.Candidates[0].Track) || r.Pending) {
				r.Status = "review"
			}
			var valid []search.Candidate
			for _, c := range r.Candidates {
				if portable.Usable(c.Track) {
					valid = append(valid, c)
				}
			}
			r.Candidates = valid
		}
	}
	return a.beginReview(rows)
}

func (a *App) FreeSearch(src []search.Source) (*SavedReview, error) {
	ctx, end, err := a.begin()
	if err != nil {
		return nil, err
	}
	defer end()
	if len(src) == 0 {
		return nil, errors.New("Выберите треки для поиска")
	}
	rows, err := search.NewCatalogs(a.db).ListenBrainz(ctx, src, func(done, total int) {
		runtime.EventsEmit(a.ctx, "free-progress", done, total)
	})
	if err != nil {
		return nil, err
	}
	return a.beginReview(rows)
}

func (a *App) beginReview(rows []search.Result) (*SavedReview, error) {
	id, err := a.snapshot("review", rows, 0, false)
	if err != nil {
		return nil, err
	}
	a.rows, a.offline, a.active = rows, true, id
	return &SavedReview{ID: id, Rows: rows}, nil
}

// Extend the current offline review in place. The separate .edits file keeps
// prior choices keyed by position, including deliberate skips and duplicates.
func (a *App) FindMissing() ([]search.Result, error) {
	ctx, end, err := a.begin()
	if err != nil {
		return nil, err
	}
	defer end()
	if !a.offline || !strings.HasPrefix(a.active, "review-") || len(a.rows) == 0 {
		return nil, errors.New("Откройте список для ручной проверки")
	}
	// Enrichment replaces the row status, so migrate implicit skips first.
	if err := a.preserveMarks(); err != nil {
		return nil, err
	}
	rows, err := search.NewCatalogs(a.db).FillFromCharts(ctx, a.rows, func(done, total int) {
		runtime.EventsEmit(a.ctx, "charts-progress", done, total)
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("Не удалось загрузить чарты Kworb. Повторите поиск позже. Прежние результаты сохранены.")
	}
	entry := LocalEntry{ID: a.active, Kind: "review", Total: len(rows), Title: rows[0].Source.Title}
	for _, r := range rows {
		if !r.Pending {
			entry.Complete++
		}
	}
	if err := a.record(entry, localData{Rows: rows}); err != nil {
		return nil, err
	}
	a.rows = rows
	return rows, nil
}

func (a *App) preserveMarks() error {
	var e edits
	if err := a.readLocal(a.active, ".edits", &e); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(e.Marks) == len(a.rows) {
		return nil
	}
	e.Marks = e.reviewMarks(a.rows)
	return writeFile(a.localPath(a.active, ".edits"), e)
}

func (a *App) OpenSearch(index int, google bool) {
	a.work.Lock()
	defer a.work.Unlock()
	if index < 0 || index >= len(a.rows) {
		return
	}
	s := a.rows[index].Source
	link := "https://open.spotify.com/search/" + url.PathEscape(strings.TrimSpace(s.Artist+" "+s.Title)) + "/tracks"
	if google {
		link = search.GoogleLink(s.Recording())
	}
	runtime.BrowserOpenURL(a.ctx, link)
}

func (a *App) PasteTrack(index int, link, reviewID string) (search.Candidate, error) {
	a.work.Lock()
	defer a.work.Unlock()
	var empty search.Candidate
	if reviewID != a.active || index < 0 || index >= len(a.rows) || a.rows[index].Pending {
		return empty, errors.New("Недоступная позиция")
	}
	link = strings.TrimSpace(link)
	if strings.HasPrefix(link, "spotify:track:") {
		link = "https://open.spotify.com/track/" + strings.TrimPrefix(link, "spotify:track:")
	}
	id := search.TrackID(link)
	if id == "" {
		return empty, errors.New("Нужна ссылка open.spotify.com/track/… или URI spotify:track:…")
	}
	r := &a.rows[index]
	for _, c := range r.Unavailable {
		if c.Track.ID == id {
			return empty, errors.New("Эта запись недоступна для аккаунта")
		}
	}
	for _, c := range r.Candidates {
		if c.Track.ID == id {
			return c, nil
		}
	}
	item := search.Candidate{Origin: "pasted", Track: spotify.Track{ID: id, Name: "Ссылка вручную · " + id, Artists: []spotify.Artist{}}}
	r.Candidates = append(r.Candidates, item)
	return item, nil
}

func reviewOutput(rows []search.Result, choices []string, duplicates bool) ([]string, []search.Result, error) {
	if len(rows) != len(choices) || len(rows) == 0 {
		return nil, nil, errors.New("Обновите результаты поиска")
	}
	seen := map[string]bool{}
	var links []string
	draft := append([]search.Result(nil), rows...)
	for i, id := range choices {
		r := &draft[i]
		if id == "" {
			if !r.Pending {
				r.Status = "skipped"
			}
			continue
		}
		match := -1
		for j, c := range r.Candidates {
			if c.Track.ID == id && portable.Usable(c.Track) {
				match = j
				break
			}
		}
		if r.Pending || match < 0 {
			return nil, nil, errors.New("Запись недоступна или не найдена среди вариантов")
		}
		if !seen[id] || duplicates {
			links = append(links, "https://open.spotify.com/track/"+id)
		}
		seen[id] = true
		if match != 0 || r.Status != "auto" {
			r.Status = "manual"
			r.Candidates = append([]search.Candidate(nil), r.Candidates...)
			r.Candidates[0], r.Candidates[match] = r.Candidates[match], r.Candidates[0]
		}
	}
	return links, draft, nil
}

// A history entry may belong to a different collection than the current one.
func (a *App) unselectedJSON(draft []search.Result, withOptions bool) ([]byte, error) {
	var tracks []LibraryTrack
	for _, row := range draft {
		if row.Pending || row.Status != "skipped" || (len(row.Candidates) > 0) != withOptions {
			continue
		}
		s := row.Source
		if !validMetadata(s.ID, s.Title, s.Artist) {
			return nil, errors.New("Проверьте список треков")
		}
		track := LibraryTrack{Source: s}
		if s.Order > 0 && s.Order <= len(a.imported) {
			var original LibraryTrack
			if json.Unmarshal(a.imported[s.Order-1], &original) == nil {
				original.Order = s.Order
				if original.Source == s {
					track = original
				}
			}
		}
		tracks = append(tracks, track)
	}
	if len(tracks) == 0 {
		return nil, errors.New("В этой группе нет треков для экспорта")
	}
	return encodeCollection(tracks)
}

func (a *App) Output(kind string, choices []string, duplicates bool, marks []string) (string, error) {
	a.work.Lock()
	defer a.work.Unlock()
	links, draft, err := reviewOutput(a.rows, choices, duplicates)
	if err != nil {
		return "", err
	}
	if kind != "draft" && kind != "missing" && kind != "undecided" && len(links) == 0 {
		return "", errors.New("Выберите хотя бы одну запись")
	}
	text := strings.Join(links, "\r\n")
	if kind == "copy" {
		if err := runtime.ClipboardSetText(a.ctx, text); err != nil {
			return "", err
		}
		if _, err := a.snapshot("copy", draft, len(links), duplicates); err != nil {
			return "", errors.New("Ссылки скопированы, но не удалось сохранить историю")
		}
		return "", nil
	}
	name, ext := "TunePort-Spotify", ".txt"
	switch kind {
	case "missing", "undecided":
		name, ext = "TunePort-Missing", ".json"
		if kind == "undecided" {
			name = "TunePort-Unselected"
		}
		b, err := a.unselectedJSON(draft, kind == "undecided")
		if err != nil {
			return "", err
		}
		text = string(b)
	case "draft":
		name, ext = "TunePort-Review", ".jsonl"
		for i, row := range draft {
			// A portable draft must not turn every untouched row into a skip.
			if row.Status == "skipped" && i < len(marks) && marks[i] == "" {
				draft[i].Status = "review"
			}
		}
		b, err := portable.EncodeDraft(draft)
		if err != nil {
			return "", err
		}
		text = string(b)
	case "txt":
	default:
		return "", errors.New("Неизвестный формат")
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: a.text("Сохранить", "Save"), DefaultFilename: name + ext, Filters: []runtime.FileFilter{{DisplayName: name, Pattern: "*" + ext}}})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ext) {
		return "", errors.New("Ожидается расширение " + ext)
	}
	return path, writeBytes(path, []byte(text))
}
