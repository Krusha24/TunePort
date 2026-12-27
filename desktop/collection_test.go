package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"tuneport/internal/search"
	"tuneport/internal/yandex"
)

func TestCollectionFilePrivacy(t *testing.T) {
	const entry = `{"id":"42","artist":"Band","title":"Song","available":false,"addedAt":"2021-02-01","url":"https://music.yandex.ru/track/42?private","coverUri":"cover?private","session":{"token":"private"}}`
	tracks, err := decodeCollection(context.Background(), strings.NewReader("\ufeff["+entry+","+entry+"]"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(tracks)
	if err != nil || bytes.Contains(b, []byte("private")) || !bytes.Contains(b, []byte("2021-02-01")) {
		t.Fatal("unexpected fields in normalized collection", err)
	}
	rows, err := libraryRows(context.Background(), tracks)
	if err != nil || len(rows) != 2 || rows[1].Order != 2 || rows[0].Available == nil || *rows[0].Available {
		t.Fatal("lost order, duplicates or availability", err)
	}
	for _, invalid := range []string{"[" + entry, "[" + entry + "]{}", "[" + entry + ",]"} {
		if _, err := decodeCollection(context.Background(), strings.NewReader(invalid)); err == nil {
			t.Fatal("partial collection accepted")
		}
	}
}

func TestUnavailableSelectionRoundTrip(t *testing.T) {
	const entry = `{"id":"42","title":"Lost","available":false}`
	for _, bad := range []string{"null", `{}`, `{"wrong":1}`} {
		if _, err := decodeCollection(context.Background(), strings.NewReader("["+entry+","+bad+"]")); err == nil || !strings.Contains(err.Error(), "2") {
			t.Fatal(bad, err)
		}
	}
	a := App{imported: []yandex.Track{{ID: "42", Title: "Lost", Available: new(bool)}}}
	b, err := a.unselectedJSON([]search.Result{{Source: search.Source{ID: "42", Title: "Lost", Order: 1}, Status: "skipped"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	data, err := decodeCollection(context.Background(), bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := libraryRows(context.Background(), data)
	if err != nil || len(rows) != 1 || rows[0].ID != "42" || rows[0].Available == nil || *rows[0].Available {
		t.Fatal(rows, err)
	}
}

func TestCollectionSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	a := App{dir: dir}
	const track = `{"id":"42","artist":"Band","title":"Song","available":false,"coverUri":"art","addedAt":"2021-02-01","order":7}`
	raw := []byte("[" + track + `,{"id":"3","missing":true},` + track + "]")
	c, err := a.replaceCollection(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SaveSelection(c.ID, 2, []int{3, 2}); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveSelection(c.ID, 1, []int{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.replaceCollection([]byte(`[]`), false); err == nil {
		t.Fatal("empty import replaced library")
	}
	restart := App{dir: dir}
	v, err := restart.LoadCollection()
	if err != nil || v.ID != c.ID || len(v.Tracks) != 3 || !slices.Equal(v.Selected, []int{3, 2}) || v.Tracks[2].Order != 3 || v.Tracks[2].CoverURI != "art" || v.Tracks[0].Available == nil || *v.Tracks[0].Available {
		t.Fatal(v, err)
	}
	var expected []yandex.Track
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	export, err := json.Marshal(restart.imported)
	want, _ := json.Marshal(expected)
	if err != nil || !bytes.Equal(export, want) {
		t.Fatal("lost original metadata", string(export), err)
	}
	if err := restart.SaveSelection(v.ID, 1, []int{}); err != nil {
		t.Fatal(err)
	}
	v, err = restart.LoadCollection()
	if err != nil || v.Selected == nil || len(v.Selected) != 0 {
		t.Fatal("empty selection lost")
	}
	if _, err = restart.replaceCollection(raw, false); err != nil {
		t.Fatal(err)
	}
	if err = restart.SaveSelection(c.ID, 3, []int{1}); err != nil {
		t.Fatal(err)
	}
	v, err = restart.LoadCollection()
	if err != nil || v.Selected != nil {
		t.Fatal("stale selection used on replacement")
	}
}

func TestCompactSelectionSurvivesRestart(t *testing.T) {
	a := App{dir: t.TempDir()}
	c, err := a.replaceCollection([]byte(`[{"id":"7"},{"id":"8"},{"id":"7"}]`), false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.SaveExclusions(c.ID, 2, []int{1}); err != nil {
		t.Fatal(err)
	}
	if err = a.SaveSelection(c.ID, 1, []int{1}); err != nil {
		t.Fatal(err)
	}
	restart := App{dir: a.dir}
	view, err := restart.LoadCollection()
	if err != nil || !slices.Equal(view.Selected, []int{2, 3}) {
		t.Fatal(view, err)
	}
	if err = a.SaveExclusions(c.ID, 3, []int{}); err != nil {
		t.Fatal(err)
	}
	view, err = restart.LoadCollection()
	if err != nil || view.Selected != nil {
		t.Fatal(view, err)
	}
}

func TestCollectionRecoveryAndClearing(t *testing.T) {
	a := App{dir: t.TempDir()}
	job := LocalEntry{ID: "job-" + strings.Repeat("1", 64), Kind: "job", Total: 2}
	data := localData{Source: []search.Source{{Title: "One", Artist: "Band", Order: 1}, {Title: "Two", Artist: "Band", Order: 2}}}
	if err := a.record(job, data); err != nil {
		t.Fatal(err)
	}
	c, err := a.LoadCollection()
	if err != nil || c == nil || !c.Recovered || len(c.Tracks) != 2 {
		t.Fatal(c, err)
	}
	if err := a.ClearData("collection"); err != nil {
		t.Fatal(err)
	}
	restart := App{dir: a.dir}
	c, err = restart.LoadCollection()
	if err != nil || c != nil {
		t.Fatal("removed library came back")
	}
	if saved, err := restart.OpenLocal(job.ID); err != nil || len(saved.Source) != 2 {
		t.Fatal("lost history")
	}
}
