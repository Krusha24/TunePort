package main

import (
	"encoding/json"
	"testing"

	"tuneport/internal/search"
	"tuneport/internal/spotify"
)

func TestMissingRoundTrip(t *testing.T) {
	s := search.Source{ID: "a", Artist: "Band", Title: "Song", Order: 1}
	again := s
	again.Order = 5
	a := App{rows: []search.Result{
		{Source: s, Unavailable: []search.Candidate{{}}},
		{Source: s, Pending: true},
		{Source: s, Status: "skipped", Candidates: []search.Candidate{{}}},
		{Source: again},
		{Source: again, Candidates: []search.Candidate{{Track: spotify.Track{ID: "1234567890123456789012"}}}},
	}, imported: []json.RawMessage{[]byte(`{"id":"a","artist":"Band","title":"Song","available":false}`),
		nil, nil, nil, []byte(`{"id":"other","available":true}`)}}
	_, draft, err := reviewOutput(a.rows, []string{"", "", "", "", "1234567890123456789012"}, false)
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.unselectedJSON(draft, true)
	if err != nil {
		t.Fatal(err)
	}
	var skipped []search.Source
	if json.Unmarshal(other, &skipped) != nil || len(skipped) != 1 || skipped[0] != s {
		t.Fatal(skipped)
	}
	b, err := a.unselectedJSON(draft, false)
	if err != nil {
		t.Fatal(err)
	}
	tracks, raw, err := parseCollection(b)
	if err != nil || len(tracks) != 2 || tracks[0].Available == nil || *tracks[0].Available || tracks[1].Available != nil || tracks[1].ID != "a" {
		t.Fatal(tracks, err)
	}
	var exported search.Source
	if json.Unmarshal(raw[1], &exported) != nil || exported != again {
		t.Fatal(exported)
	}
}
