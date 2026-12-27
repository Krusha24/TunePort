package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"tuneport/internal/yandex"
)

const maxCollectionBytes = 32 << 20
const maxCollectionRows = 100000

func validMetadata(id, title, artist string) bool {
	return strings.TrimSpace(title) != "" && strings.TrimSpace(artist) != "" ||
		id != "" && len(id) <= 20 && strings.Trim(id, "0123456789") == ""
}

func encodeCollection[T LibraryTrack | yandex.Track](tracks []T) ([]byte, error) {
	if len(tracks) == 0 {
		return nil, errors.New("Проверьте список треков")
	}
	if len(tracks) > maxCollectionRows {
		return nil, errors.New("В коллекции больше 100 000 позиций")
	}
	var b bytes.Buffer
	b.WriteByte('[')
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for i, track := range tracks {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := enc.Encode(track); err != nil {
			return nil, err
		}
		if b.Len()+1 > maxCollectionBytes {
			return nil, errors.New("Размер коллекции превышает 32 МиБ")
		}
	}
	b.WriteByte(']')
	return b.Bytes(), nil
}

// Keep only the public track schema, including when re-exporting older imports.
func cleanTrack(t *yandex.Track) {
	t.URL = ""
	if t.ID != "" && len(t.ID) <= 20 && strings.Trim(t.ID, "0123456789") == "" {
		t.URL = "https://music.yandex.ru/track/" + t.ID
	}
	if strings.ContainsAny(t.CoverURI, "?#") {
		t.CoverURI = ""
	}
}

func readCollectionFile(r io.Reader) ([]byte, error) {
	return decodeCollection(context.Background(), r)
}

func decodeCollection(ctx context.Context, r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxCollectionBytes+1))
	if err != nil {
		return nil, errors.New("Не удалось прочитать файл коллекции")
	}
	if len(b) > maxCollectionBytes {
		return nil, errors.New("Размер коллекции превышает 32 МиБ")
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})))
	invalid := errors.New("Нужен JSON со списком треков TunePort")
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, invalid
	}
	var tracks []yandex.Track
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(tracks) >= maxCollectionRows {
			return nil, errors.New("В коллекции больше 100 000 позиций")
		}
		var t yandex.Track
		if dec.Decode(&t) != nil || !validMetadata(t.ID, t.Title, t.Artist) {
			return nil, fmt.Errorf("Некорректный трек в позиции %d", len(tracks)+1)
		}
		cleanTrack(&t)
		tracks = append(tracks, t)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim(']') {
		return nil, invalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, invalid
	}
	return json.Marshal(tracks)
}

type Collection struct {
	ID        string
	Tracks    []LibraryTrack
	Selected  []int // nil = select all on import; [] = explicitly deselected
	Recovered bool
}

type collectionFile struct {
	ID        string
	Original  json.RawMessage
	Recovered bool
}

type selectionFile struct {
	ID       string
	Selected []int
	Excluded []int `json:",omitempty"`
}

func (a *App) collectionPath() string { return filepath.Join(a.dir, "collection.json") }
func (a *App) selectionPath() string  { return filepath.Join(a.dir, "collection-selection.json") }

func parseCollection(b []byte) ([]LibraryTrack, []json.RawMessage, error) {
	var tracks []LibraryTrack
	if json.Unmarshal(b, &tracks) != nil || len(tracks) == 0 {
		return nil, nil, errors.New("Нужен JSON со списком треков TunePort")
	}
	for i := range tracks {
		tracks[i].Order = i + 1
		if !validMetadata(tracks[i].ID, tracks[i].Title, tracks[i].Artist) {
			return nil, nil, fmt.Errorf("Некорректный трек в позиции %d", i+1)
		}
	}
	var original []json.RawMessage
	if err := json.Unmarshal(b, &original); err != nil {
		return nil, nil, err
	}
	return tracks, original, nil
}

func (a *App) replaceCollection(b []byte, recovered bool) (*Collection, error) {
	return a.commitCollection(context.Background(), b, recovered)
}

func (a *App) commitCollection(ctx context.Context, b []byte, recovered bool) (*Collection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tracks, original, err := parseCollection(b)
	if err != nil {
		return nil, err
	}
	id := rand.Text()
	data, err := json.Marshal(collectionFile{id, b, recovered})
	if err != nil {
		return nil, err
	}
	if err := writeBytesContext(ctx, a.collectionPath(), data); err != nil {
		return nil, err
	}
	// Only discard the previous selection after the new collection is durable.
	_ = os.Remove(a.selectionPath())
	a.imported, a.collectionID, a.pickSequence = original, id, 0
	return &Collection{ID: id, Tracks: tracks, Recovered: recovered}, nil
}

func (a *App) LoadCollection() (*Collection, error) {
	a.work.Lock()
	defer a.work.Unlock()
	b, err := os.ReadFile(a.collectionPath())
	if errors.Is(err, os.ErrNotExist) {
		// Earlier builds retained only the input of searches. Do not merge
		// jobs or mistake a selection with gaps for the whole library.
		items, err := a.localHistory()
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item.Kind != "job" {
				continue
			}
			var d localData
			if err := a.readLocal(item.ID, ".data", &d); err != nil {
				return nil, err
			}
			if len(d.Source) == 0 || len(d.Source) != item.Total {
				return nil, nil
			}
			for i, s := range d.Source {
				if s.Order != i+1 {
					return nil, nil
				}
			}
			raw, err := json.Marshal(d.Source)
			if err != nil {
				return nil, err
			}
			return a.replaceCollection(raw, true)
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var saved collectionFile
	if err := json.Unmarshal(b, &saved); err != nil {
		return nil, errors.New("Не удалось прочитать сохранённую коллекцию")
	}
	if saved.ID == "" {
		return nil, nil
	}
	tracks, original, err := parseCollection(saved.Original)
	if err != nil {
		return nil, err
	}
	var choice selectionFile
	if data, err := os.ReadFile(a.selectionPath()); err == nil {
		if err := json.Unmarshal(data, &choice); err != nil {
			return nil, errors.New("Не удалось восстановить выделение треков")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	out := &Collection{ID: saved.ID, Tracks: tracks, Recovered: saved.Recovered}
	if choice.ID == saved.ID {
		out.Selected = choice.Selected
		if len(choice.Excluded) > 0 {
			omit := make(map[int]bool, len(choice.Excluded))
			for _, n := range choice.Excluded {
				omit[n] = true
			}
			out.Selected = make([]int, 0, len(tracks))
			for i := range tracks {
				if !omit[i+1] {
					out.Selected = append(out.Selected, i+1)
				}
			}
		}
	}
	a.imported, a.collectionID, a.pickSequence = original, saved.ID, 0
	return out, nil
}

// Store only positions on selection changes. Duplicate recordings are independent.
func (a *App) SaveSelection(id string, sequence int, orders []int) error {
	return a.savePositions(id, sequence, orders, false)
}

func (a *App) SaveExclusions(id string, sequence int, orders []int) error {
	return a.savePositions(id, sequence, orders, true)
}

func (a *App) savePositions(id string, sequence int, orders []int, excluded bool) error {
	a.work.Lock()
	defer a.work.Unlock()
	if id == "" || id != a.collectionID || sequence <= a.pickSequence {
		return nil
	}
	for _, n := range orders {
		if n < 1 || n > len(a.imported) {
			return errors.New("Коллекция изменилась")
		}
	}
	if orders == nil {
		orders = []int{}
	}
	choice := selectionFile{ID: id, Selected: orders}
	if excluded {
		choice.Selected, choice.Excluded = nil, orders
	}
	if err := writeFile(a.selectionPath(), choice); err != nil {
		return err
	}
	a.pickSequence = sequence
	return nil
}

func (a *App) clearCollection() error {
	// An empty marker prevents re-importing a deleted collection from history.
	if err := writeFile(a.collectionPath(), collectionFile{}); err != nil {
		return err
	}
	a.imported, a.collectionID, a.pickSequence = nil, "", 0
	if err := os.Remove(a.selectionPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
