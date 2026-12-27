package main

import (
	"strings"
	"testing"

	"tuneport/internal/search"
	"tuneport/internal/spotify"
)

func TestReviewOutput(t *testing.T) {
	a, b := strings.Repeat("a", 22), strings.Repeat("b", 22)
	const base = "https://open.spotify.com/track/"
	first := search.Candidate{Track: spotify.Track{ID: a}}
	rows := []search.Result{{Status: "auto", Candidates: []search.Candidate{first}}, {Candidates: []search.Candidate{first}}, {Status: "auto", Candidates: []search.Candidate{first}}, {Candidates: []search.Candidate{first}}}
	app := App{rows: rows}
	if _, err := app.PasteTrack(0, "https://open.spotify.com/album/"+b, app.active); err == nil {
		t.Fatal("album accepted")
	}
	for _, link := range []string{"spotify:track:" + b, "https://open.spotify.com/intl-pt/track/" + b + "?si=abc"} {
		if _, err := app.PasteTrack(0, link, app.active); err != nil {
			t.Fatal(err)
		}
	}
	if len(rows[0].Candidates) != 2 {
		t.Fatal("duplicate candidate")
	}
	choices := []string{b, a, "", a}
	links, draft, err := reviewOutput(rows, choices, false)
	if err != nil || strings.Join(links, ",") != base+b+","+base+a {
		t.Fatal(links, err)
	}
	if draft[0].Status != "manual" || draft[0].Candidates[0].Track.ID != b || draft[2].Status != "skipped" || rows[0].Candidates[0].Track.ID != a {
		t.Fatal("draft lost selection or mutated ranking")
	}
	links, _, err = reviewOutput(rows, choices, true)
	if err != nil || len(links) != 3 || links[2] != base+a {
		t.Fatal(links, err)
	}
	rows[1].Pending = true
	if _, _, err = reviewOutput(rows, choices, true); err == nil {
		t.Fatal("pending accepted")
	}
	rows[1].Pending = false
	no := false
	rows[1].Candidates[0].Track.Playable = &no
	if _, _, err = reviewOutput(rows, choices, true); err == nil {
		t.Fatal("unavailable accepted")
	}
}
