package search

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"tuneport/internal/storage"
)

func TestListenBrainzReview(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := NewCatalogs(db)
	calls := 0
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.URL.String() != listenURL || r.Header.Get("Authorization") != "" ||
			string(body) != `[{"artist_name":"Band","release_name":"Album","track_name":"A"},{"artist_name":"Band","release_name":"","track_name":"B"}]` {
			t.Fatal(string(body), err)
		}
		// Responses may arrive in a different order. A repeated source
		// must not be sent twice or overwrite the other result.
		data := `[{"artist_name":"Band","release_name":"","track_name":"B","spotify_track_ids":[]},
		{"artist_name":"Band","release_name":"Album","track_name":"A","spotify_track_ids":["bad","1234567890123456789012","1234567890123456789012"]}]`
		if calls == 1 {
			data = strings.Replace(data, `"B"`, `"C"`, 1)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	input := []Source{{Title: "A", Artist: "Band", Album: "Album", ID: "private", Order: 1}, {Title: "B", Artist: "Band", Order: 2}, {Title: "A", Artist: "Band", Album: "Album", Order: 3}, {Title: "Unknown", Order: 4}}
	if _, err = c.ListenBrainz(context.Background(), input, nil); err == nil {
		t.Fatal("accepted mismatched response")
	}
	for range 2 {
		rows, err := c.ListenBrainz(context.Background(), input, nil)
		if err != nil || len(rows) != len(input) || calls != 2 {
			t.Fatal(err, len(rows), calls)
		}
		for i, row := range rows {
			if row.Source != input[i] {
				t.Fatal("order changed")
			}
			if i == 0 || i == 2 {
				if row.Status != "review" || len(row.Candidates) != 1 || row.Candidates[0].Track.ID != "1234567890123456789012" ||
					row.Candidates[0].Track.Name != "" {
					t.Fatal(row)
				}
			} else if row.Status != "none" || len(row.Candidates) != 0 {
				t.Fatal(row)
			}
		}
	}
}
