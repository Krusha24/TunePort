package search

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"tuneport/internal/storage"
)

func TestChartFillOnlyMisses(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := NewCatalogs(db)
	ctx := context.Background()
	src := Source{Title: "A & B", Artist: "Duo", Order: 10}
	existing := Result{Source: Source{Artist: "Other", Title: "Another"}, Status: "review", Candidates: []Candidate{{Origin: "ListenBrainz"}}}
	input := []Result{existing, {Source: src, Status: "none"}, {Source: src, Pending: true}, {Source: src, Unavailable: []Candidate{{}}}, {Source: src, Status: "none"}}
	input[4].Source.Order = 80
	const artist = "1111111111111111111111"
	const song = "2222222222222222222222"
	page := `<table><a href="../artist/` + artist + `.html">Duo</a><a href="../artist/3333333333333333333333.html">Other</a></table>`
	for _, path := range []string{"country/global_daily_totals", "artists"} {
		if err := db.Set("https://kworb.net/spotify/"+path+".html", []byte(page), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://kworb.net/spotify/artist/"+artist+".html" || r.Header.Get("Authorization") != "" {
			t.Fatal(r.URL)
		}
		body := `<table><a href="../track/` + song + `.html">A &amp; B</a><a href="../track/` + song + `.html">A &amp; B</a><a href="../track/4444444444444444444444.html">A &amp; B - Live</a></table>`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for range 2 {
		rows, err := c.FillFromCharts(ctx, input, nil)
		if err != nil || len(rows) != 5 || calls != 1 {
			t.Fatal(err, calls)
		}
		for i, r := range rows {
			if r.Source != input[i].Source {
				t.Fatal("order changed")
			}
			if i == 1 || i == 4 {
				if !r.ChartsChecked || len(r.Candidates) != 1 || r.Candidates[0].Track.ID != song || r.Status != "review" || r.Candidates[0].Origin != "Kworb" {
					t.Fatal(r)
				}
			} else if r.ChartsChecked {
				t.Fatal("changed existing row", r)
			}
		}
		if input[1].ChartsChecked || len(input[1].Candidates) > 0 || rows[0].Candidates[0].Origin != "ListenBrainz" {
			t.Fatal("mutated prior search")
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.FillFromCharts(cancelled, input, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRegionalChartSelection(t *testing.T) {
	paths := chartPages([]Source{{Artist: "Band", Title: "星の空"}, {Artist: "가수", Title: "노래"}})
	if !slices.Contains(paths, "country/kr_daily_totals") || !slices.Contains(paths, "country/jp_daily_totals") ||
		slices.Contains(paths, "country/ru_daily_totals") || strings.Count(strings.Join(paths, ","), "country/jp_") != 1 {
		t.Fatal(paths)
	}
}

func TestMissingChartsAndNegativeCache(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	calls := 0
	c := NewCatalogs(db)
	c.http.Transport = transport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
	})
	for range 2 {
		reader := charts{client: *c.http, db: db}
		if _, err := reader.get(context.Background(), "artist/missing"); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	input := []Result{{Source: Source{Title: "Signal", Artist: "Band"}}}
	if _, err := c.FillFromCharts(context.Background(), input, nil); err == nil || input[0].ChartsChecked {
		t.Fatal(err, input)
	}
}

func TestProviderRequiresOwnArray(t *testing.T) {
	for _, host := range []string{"api.deezer.com", "itunes.apple.com"} {
		for _, body := range []string{`{"data":null,"results":null}`, `{"data":[]}`, `{"results":[]}`} {
			var dst map[string]any
			err := decodeProvider(host, []byte(body), &dst)
			valid := host == "api.deezer.com" && body == `{"data":[]}` || host == "itunes.apple.com" && body == `{"results":[]}`
			if (err == nil) != valid {
				t.Fatal(host, body, err)
			}
		}
	}
}
