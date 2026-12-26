package search

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"tuneport/internal/matcher"
	"tuneport/internal/spotify"
	"tuneport/internal/storage"
)

type fakeCatalog struct {
	results    [][]spotify.Track
	queries    []string
	album      []spotify.Track
	albumCalls int
	webTracks  map[string]spotify.Track
}

func (c *fakeCatalog) Search(_ context.Context, q string) ([]spotify.Track, error) {
	c.queries = append(c.queries, q)
	if len(c.results) == 0 {
		return nil, nil
	}
	r := c.results[0]
	c.results = c.results[1:]
	return r, nil
}
func (c *fakeCatalog) Album(context.Context, spotify.Album) ([]spotify.Track, error) {
	c.albumCalls++
	return c.album, nil
}
func (c *fakeCatalog) Track(_ context.Context, id string) (spotify.Track, error) {
	return c.webTracks[id], nil
}
func track(id, name string) spotify.Track {
	return spotify.Track{ID: id, Name: name, Artists: []spotify.Artist{{Name: "Band"}}, Album: spotify.Album{ID: "album", Name: "Collection"}, DurationMS: 120000}
}

func TestTransliteratedSearchAfterBadResults(t *testing.T) {
	s := Source{Artist: "Буерак", Title: "Песня", DurationMS: 120000}
	right := track("right", "Песня")
	right.Artists[0].Name = "Buerak"
	c := &fakeCatalog{results: [][]spotify.Track{{track("x", "Другая")}, {track("x", "Другая")}, {right}}}
	r, err := New(c, nil, false, []Source{s}).Find(context.Background(), s)
	if err != nil || r.Status != "auto" || len(c.queries) != 3 || c.queries[2] != "Песня buerak" || len(r.Candidates) != 2 || r.Candidates[0].Track.ID != "right" {
		t.Fatal(r, c.queries, err)
	}
	u, _ := url.Parse(r.Google)
	if u.Query().Get("q") != "Буерак Песня spotify" {
		t.Fatal(u)
	}
}

func TestAlbumReuseAndManualMode(t *testing.T) {
	var rows []Source
	var tracks []spotify.Track
	for _, name := range []string{"River", "Forest", "Cloud"} {
		rows = append(rows, Source{Artist: "Band", Album: "Collection", Title: name})
		tracks = append(tracks, track(name, name))
	}
	c := &fakeCatalog{results: [][]spotify.Track{{tracks[0]}}, album: tracks}
	e := New(c, nil, true, rows)
	for _, s := range rows {
		r, err := e.Find(context.Background(), s)
		if err != nil || r.Status != "review" || r.Candidates[0].Track.Name != s.Title {
			t.Fatal(r, err)
		}
	}
	if len(c.queries) != 1 || c.albumCalls != 1 {
		t.Fatal(c.queries, c.albumCalls)
	}
}

func TestResumeLastAlbumTrack(t *testing.T) {
	var sources []Source
	var rows []Result
	for _, title := range []string{"One", "Two", "Three"} {
		s := Source{Artist: "Band", Album: "Collection", Title: title}
		sources = append(sources, s)
		rows = append(rows, Result{Source: s, Status: "auto", Candidates: []Candidate{{Track: track(title, title)}}})
	}
	rows[2] = Result{}
	c := &fakeCatalog{results: [][]spotify.Track{{track("three", "Three")}}}
	if err := New(c, nil, false, sources).Batch(context.Background(), sources, rows, nil); err != nil {
		t.Fatal(err)
	}
	if c.albumCalls != 0 || len(c.queries) != 1 || rows[2].Status != "auto" {
		t.Fatal(c.albumCalls, c.queries, rows[2])
	}
}

func TestWebRejectsFirstWrongVersion(t *testing.T) {
	const bad = "0000000000000000000001"
	const good = "0000000000000000000002"
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("q") != "Band A & B spotify" {
			t.Error(r.URL)
		}
		fmt.Fprintf(w, `{"results":[{"url":"https://open.spotify.com/track/%s"},{"url":"https://open.spotify.com/intl-ru/track/%s?si=test"}]}`, bad, good)
	}))
	defer server.Close()
	cache, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	web, err := NewWeb(server.URL, cache)
	if err != nil {
		t.Fatal(err)
	}
	s := Source{Artist: "Band", Title: "A & B"}
	c := &fakeCatalog{webTracks: map[string]spotify.Track{bad: track(bad, "A & B (Live)"), good: track(good, "A & B")}}
	for range 2 {
		r, err := New(c, web, false, nil).Find(context.Background(), s)
		if err != nil || r.Status != "auto" || r.Candidates[0].Track.ID != good || r.Candidates[0].Origin != "web" {
			t.Fatal(r, err)
		}
	}
	if requests != 1 {
		t.Fatal(requests)
	}
	for _, raw := range []string{"https://open.spotify.com.bad/track/" + good, "https://open.spotify.com/album/" + good, "https://example.com/?q=https://open.spotify.com/track/" + good} {
		if TrackID(raw) != "" {
			t.Fatal(raw)
		}
	}
}

func TestAmbiguityAndGuest(t *testing.T) {
	s := Source{Artist: "Band", Title: "Track"}
	c := &fakeCatalog{results: [][]spotify.Track{{track("a", "Track"), track("b", "Track")}}}
	r, err := New(c, nil, false, nil).Find(context.Background(), s)
	if err != nil || r.Status != "review" || !strings.Contains(r.Note, "близких") {
		t.Fatal(r, err)
	}
	a := matcher.Recording{Artist: "Alpha feat. Shared", Title: "Title"}
	b := matcher.Recording{Artist: "Beta, Shared", Title: "Title"}
	if matcher.Compare(a, b).Status == "auto" {
		t.Fatal("guest alone must not be enough")
	}
}

func TestRequestedRelease(t *testing.T) {
	s := Source{Title: "Track", Artist: "Band", Album: "Collection", DurationMS: 120000}
	a, b := track("original", "Track"), track("edition", "Track")
	b.Album.Name = "Collection II"
	r := Result{Source: s, Candidates: []Candidate{{Track: b}, {Track: a}}}
	r.Rescore()
	if r.Status != "auto" || r.Candidates[0].Track.ID != "original" {
		t.Fatal(r)
	}
	r.Candidates[1].Track.DurationMS += 300
	r.Rescore()
	if r.Status != "review" {
		t.Fatal("different timing", r)
	}
	r.Candidates[1].Track.DurationMS = s.DurationMS
	r.Candidates[1].Track.Album.Name = s.Album
	r.Rescore()
	if r.Status != "review" {
		t.Fatal("ambiguous album", r)
	}
}

func TestCollaborationRemixForReview(t *testing.T) {
	s := Source{Title: "Track", Artist: "Band, Guest", Album: "Collection", DurationMS: 120000}
	solo, remix := track("solo", "Track"), track("remix", "Track - Guest Remix")
	solo.DurationMS += 20000
	remix.Artists = append(remix.Artists, spotify.Artist{Name: "Guest"})
	r := Result{Source: s, Candidates: []Candidate{{Track: solo}, {Track: remix}}}
	r.Rescore()
	if r.Status != "review" || r.Candidates[0].Track.ID != "remix" {
		t.Fatal(r)
	}
	r.Source.DurationMS = 0
	r.Rescore()
	if r.Status != "review" || r.Candidates[0].Track.ID != "solo" {
		t.Fatal(r)
	}
}

func TestSameRecordingPrefersAlbumWithReversedCredits(t *testing.T) {
	s := Source{Title: "Song", Artist: "Луна, Свет", Album: "Collection", DurationMS: 120000}
	single, album := track("single", "Song"), track("album", "Song")
	single.Album.Name = "Song"
	single.Artists = []spotify.Artist{{Name: "Luna"}, {Name: "Svet"}}
	album.Artists = []spotify.Artist{{Name: "Svet"}, {Name: "Luna"}}
	single.ExternalIDs.ISRC = "USAB12345678"
	album.ExternalIDs = single.ExternalIDs
	c := &fakeCatalog{results: [][]spotify.Track{{single, album}}}
	r, err := New(c, nil, false, nil).Find(context.Background(), s)
	if err != nil || r.Status != "auto" || r.Candidates[0].Track.ID != "album" {
		t.Fatal(r, err)
	}
	s.Artist = "Луна feat. Свет"
	if matcher.Compare(s.Recording(), album.Recording()).Status == "auto" {
		t.Fatal("swapped guest")
	}
}
