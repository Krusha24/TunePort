package search

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"tuneport/internal/spotify"
	"tuneport/internal/storage"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCatalogFallback(t *testing.T) {
	for _, apple := range []bool{false, true} {
		db, err := storage.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		c := NewCatalogs(db)
		calls := 0
		c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Header.Get("Authorization") != "" {
				t.Fatal("unexpected authorization")
			}
			body := `{"data":[{"title":"Song","artist":{"name":"Band"},"isrc":"USAB12345678","duration":120}]}`
			status := 200
			if apple {
				if r.URL.Host == "api.deezer.com" {
					status = 429
				} else {
					body = `{"results":[{"trackName":"Song","artistName":"Band","collectionName":"Collection","trackTimeMillis":120000}]}`
				}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		s := Source{Title: "Song", Artist: "Band", DurationMS: 120000}
		for range 2 {
			good, bad := track("good", "Song"), track("bad", "Song")
			good.ExternalIDs.ISRC = "USAB12345678"
			items := []spotify.Track{good}
			if !apple {
				items = append(items, bad)
			}
			cat := &fakeCatalog{results: [][]spotify.Track{nil, nil, items}}
			e := New(cat, nil, false, []Source{s})
			e.Catalogs = c
			got, err := e.Find(context.Background(), s)
			if err != nil || got.Status != "auto" || len(got.Candidates) != 1 || len(cat.queries) != 3 {
				t.Fatal(got, err, cat.queries)
			}
			if !apple && cat.queries[2] != "isrc:USAB12345678" {
				t.Fatal(cat.queries)
			}
			if apple && (!strings.Contains(cat.queries[2], `album:"Collection"`) || len(got.Warnings) != 1) {
				t.Fatal(got)
			}
		}
		if calls != 1 && !apple || calls != 2 && apple {
			t.Fatal(calls)
		}
	}
}

func TestEquivalentIDsDoNotHideThirdCandidate(t *testing.T) {
	s := Source{Title: "Song", Artist: "Band", DurationMS: 120000}
	a, b, d := track("a", "Song"), track("b", "Song"), track("d", "Song")
	a.ExternalIDs.ISRC = "USAB12345678"
	b.ExternalIDs.ISRC = a.ExternalIDs.ISRC
	for _, tc := range []struct {
		items []spotify.Track
		want  string
	}{
		{[]spotify.Track{a, b}, "auto"},
		{[]spotify.Track{a, b, d}, "review"},
	} {
		c := &fakeCatalog{results: [][]spotify.Track{tc.items}}
		got, err := New(c, nil, false, nil).Find(context.Background(), s)
		if err != nil || got.Status != tc.want {
			t.Fatal(got, err)
		}
	}
}
