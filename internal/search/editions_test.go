package search

import (
	"context"
	"encoding/json"
	"testing"

	"tuneport/internal/spotify"
)

func TestMarketEditionStillRequiresMatch(t *testing.T) {
	var blocked spotify.Track
	err := json.Unmarshal([]byte(`{"id":"original","name":"Song","artists":[{"name":"Band"}],"duration_ms":120000,"external_ids":{"isrc":"USAB12345678"},"is_playable":false,"restrictions":{"reason":"market"}}`), &blocked)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		artist   string
		duration int
		auto     bool
	}{
		{"Band", 120100, true}, {"Other", 120000, false}, {"Band", 150000, false},
	} {
		valid := track("other", "Song")
		valid.DurationMS = tc.duration
		valid.Artists[0].Name = tc.artist
		valid.ExternalIDs.ISRC = "usab12345678"
		ok := true
		valid.Playable = &ok
		wrong := valid
		wrong.ID = "wrong"
		wrong.ExternalIDs.ISRC = "USAB12345679"
		unknown := valid
		unknown.ID = "unknown"
		unknown.Playable = nil
		c := &fakeCatalog{results: [][]spotify.Track{{blocked}, nil, {wrong, unknown, blocked, valid, valid}}}
		r, err := New(c, nil, false, nil).Find(context.Background(), Source{Title: "Song", Artist: "Band"})
		if err != nil || len(r.Candidates) != 1 || r.Candidates[0].Track.ID != "other" || (r.Status == "auto") != tc.auto || len(c.queries) != 3 || c.queries[2] != "isrc:USAB12345678" {
			t.Fatal(r, err, c.queries)
		}
	}
}
