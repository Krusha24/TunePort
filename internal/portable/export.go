// Package portable builds a standalone, local report. It never needs OAuth.
package portable

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/url"
	"strconv"
	"strings"

	"tuneport/internal/search"
	"tuneport/internal/spotify"
)

//go:embed export.html
var layout string

type entry struct {
	Source                   search.Source
	Search, Google, Selected string
	Options                  []option
}
type option struct{ ID, Name string }

func Usable(t spotify.Track) bool {
	return t.ID != "" && search.TrackID("https://open.spotify.com/track/"+t.ID) == t.ID &&
		(t.Playable == nil || *t.Playable) && (t.Restrictions == nil || t.Restrictions.Reason == "")
}

const (
	MaxLine       = 4 << 20
	maxDraftBytes = 128 << 20
	maxDraftRows  = 100000
)

var errDraftSize = errors.New("Слишком большой черновик. Допустимо до 128 МиБ и 100 000 позиций")
var errDraftLine = errors.New("Размер одной записи превышает 4 МиБ")

func ReadResults(r io.Reader) ([]search.Result, error) {
	return readResults(r, maxDraftBytes, maxDraftRows)
}

func EncodeDraft(rows []search.Result) ([]byte, error) {
	if len(rows) == 0 {
		return nil, errors.New("В файле нет результатов")
	}
	if len(rows) > maxDraftRows {
		return nil, errDraftSize
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for _, row := range rows {
		if row.Status == "" || row.Source.Title == "" && row.Source.ID == "" {
			return nil, errors.New("Проверьте список треков")
		}
		CleanDraft(&row)
		start := b.Len()
		if err := enc.Encode(row); err != nil {
			return nil, err
		}
		if b.Len()-start-1 > MaxLine {
			return nil, errDraftLine
		}
		if b.Len() > maxDraftBytes {
			return nil, errDraftSize
		}
	}
	return b.Bytes(), nil
}

// Keep track references, not tracking parameters, external URLs or diagnostics.
func CleanDraft(row *search.Result) {
	row.Warnings, row.Google = nil, ""
	var links []string
	for _, link := range row.Links {
		if id := search.TrackID(link); id != "" {
			links = append(links, "https://open.spotify.com/track/"+id)
		}
	}
	row.Links = links
}

func readResults(r io.Reader, maxBytes int64, maxRows int) ([]search.Result, error) {
	var rows []search.Result
	limited := &io.LimitedReader{R: r, N: maxBytes + 1}
	scan := bufio.NewScanner(limited)
	scan.Buffer(nil, MaxLine+2) // allow LF or CRLF after an exact-limit record
	for scan.Scan() {
		if len(scan.Bytes()) > MaxLine {
			return nil, errDraftLine
		}
		if limited.N == 0 || len(rows) >= maxRows {
			return nil, errDraftSize
		}
		var row search.Result
		if err := json.Unmarshal(scan.Bytes(), &row); err != nil || row.Status == "" || row.Source.Title == "" && row.Source.ID == "" {
			return nil, errors.New("Ожидается файл результатов TunePort results-*.jsonl")
		}
		CleanDraft(&row)
		rows = append(rows, row)
	}
	if err := scan.Err(); err != nil {
		return nil, errors.New("Не удалось прочитать черновик. Размер одной записи не должен превышать 4 МиБ")
	}
	if len(rows) == 0 {
		return nil, errors.New("В файле нет результатов")
	}
	return rows, nil
}

// A nil selection uses confident matches only; an explicit empty ID means skip.
func Write(w io.Writer, rows []search.Result, choices []string) error {
	return WriteLocalized(w, rows, choices, false)
}

func WriteLocalized(w io.Writer, rows []search.Result, choices []string, english bool) error {
	text := func(ru, en string) string {
		if english {
			return en
		}
		return ru
	}
	if len(rows) == 0 || choices != nil && len(choices) != len(rows) {
		return errors.New("Проверьте список треков")
	}
	items := make([]entry, 0, len(rows))
	for i, r := range rows {
		s := r.Source
		q := strings.TrimSpace(s.Artist + " " + s.Title)
		e := entry{Source: s}
		if q != "" {
			e.Search = "https://open.spotify.com/search/" + url.PathEscape(q)
			e.Google = search.GoogleLink(s.Recording())
		}
		for j, c := range r.Candidates {
			t := c.Track
			if !Usable(t) {
				continue
			}
			label := t.Recording().Artist + " — " + t.Name + " · " + t.Album.Name
			if c.Origin == "ListenBrainz" {
				label = text("ListenBrainz · Ссылка ", "ListenBrainz · Link ") + strconv.Itoa(j+1) + text(" · проверьте в Spotify", " · check in Spotify")
			} else if c.Origin == "pasted" {
				label = text("Ссылка вручную · ", "Pasted link · ") + strconv.Itoa(j+1)
			}
			e.Options = append(e.Options, option{t.ID, label})
			if !r.Pending && (choices == nil && (r.Status == "auto" || r.Status == "manual") && j == 0 || choices != nil && choices[i] == t.ID) {
				e.Selected = t.ID
			}
		}
		items = append(items, e)
	}
	page, err := template.New("portable").Funcs(template.FuncMap{"tr": text}).Parse(layout)
	if err != nil {
		return err
	}
	return page.Execute(w, items)
}
