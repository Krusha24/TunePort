package search

import (
	"context"
	"errors"
	"testing"

	"tuneport/internal/spotify"
)

func TestBatchResumesBeforeRefinement(t *testing.T) {
	s := []Source{{Title: "First", Artist: "Band"}, {Title: "Other", Artist: "Band"}}
	rows := make([]Result, 2)
	c := &fakeCatalog{results: [][]spotify.Track{nil, {track("2", "Other")}}}
	e := New(c, nil, false, s)
	err := e.Batch(context.Background(), s, rows, func(i int, r Result) error {
		if i == 1 {
			return spotify.ErrBudget
		}
		return nil
	})
	if !errors.Is(err, spotify.ErrBudget) || !rows[0].Pending || rows[1].Status != "auto" || c.queries[1] != "Other Band" {
		t.Fatal(rows, c.queries, err)
	}
	c = &fakeCatalog{results: [][]spotify.Track{{track("1", "First")}}}
	if err := New(c, nil, false, s).Batch(context.Background(), s, rows, nil); err != nil {
		t.Fatal(err)
	}
	if len(c.queries) != 1 || c.queries[0] != `track:"First" artist:"Band"` || rows[0].Pending || rows[0].Status != "auto" {
		t.Fatal(rows, c.queries)
	}
}

func TestIndexRequiresRightAlbumAndHonorsRejections(t *testing.T) {
	for _, tc := range []struct {
		album  string
		reject bool
		calls  int
	}{
		{"Collection", false, 1}, {"Other", false, 2}, {"Collection", true, 2},
	} {
		s := []Source{{Title: "First", Artist: "Band"}, {ID: "source", Title: "Second", Artist: "Band", Album: tc.album, DurationMS: 120000}}
		extra := track("old", "Second")
		yes := true
		extra.Playable = &yes
		preferred := track("new", "Second")
		preferred.Album.Name = tc.album
		c := &fakeCatalog{results: [][]spotify.Track{{track("1", "First"), extra}, {preferred}}}
		rows := make([]Result, 2)
		e := New(c, nil, false, s)
		e.Decisions = map[string]Decision{"source": {Rejected: map[string]bool{"old": tc.reject}}}
		if err := e.Batch(context.Background(), s, rows, nil); err != nil {
			t.Fatal(err)
		}
		if len(c.queries) != tc.calls || rows[1].Status != "auto" || (rows[1].Candidates[0].Track.ID == "old") != (tc.calls == 1) {
			t.Fatal(tc, c.queries, rows)
		}
	}
}

func TestDecisionOverride(t *testing.T) {
	d := map[string]Decision{}
	if err := ImportDecisions([]byte(`[{"ID":"src","Original":"1234567890123456789012","Expected":"2234567890123456789012"}]`), d); err != nil {
		t.Fatal(err)
	}
	if !d["src"].Rejected["1234567890123456789012"] {
		t.Fatal(d)
	}
	s := []Source{{ID: "src", Artist: "Band", Title: "Song"}}
	t1 := track("2234567890123456789012", "Song")
	ok := true
	t1.Playable = &ok
	c := &fakeCatalog{webTracks: map[string]spotify.Track{t1.ID: t1}}
	e := New(c, nil, false, s)
	e.Decisions = d
	rows := make([]Result, 1)
	if err := e.Batch(context.Background(), s, rows, nil); err != nil || len(c.queries) != 0 || rows[0].Status != "auto" {
		t.Fatal(rows, c.queries, err)
	}
}
