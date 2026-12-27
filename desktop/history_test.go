package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"tuneport/internal/search"
	"tuneport/internal/spotify"
	"tuneport/internal/storage"
)

func historyApp(t *testing.T, library func(string) (string, error)) *App {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := &App{dir: t.TempDir(), ctx: context.Background(), db: db}
	a.http = &http.Client{Transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"id":"test"}`
		if r.URL.Path != "/v1/me" {
			b, err := library(r.Method)
			if err != nil {
				return nil, err
			}
			body = b
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	client, err := spotify.Connect(a.ctx, a.http, db, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	a.account = client.CacheScope()
	return a
}

func TestUndoProtectsLaterTransfer(t *testing.T) {
	id := strings.Repeat("a", 22)
	deletes := 0
	a := historyApp(t, func(method string) (string, error) {
		if method != "DELETE" {
			t.Fatal(method)
		}
		deletes++
		return "", nil
	})
	if err := writeFile(a.historyPath(), []Transfer{{When: "B", Added: []string{id}}, {When: "A", Added: []string{id}}}); err != nil {
		t.Fatal(err)
	}
	for i, op := range []string{"A", "B", "A"} {
		if err := a.Undo(op); err != nil || deletes != min(i, 1) {
			t.Fatal(op, deletes, err)
		}
	}
	h, err := a.History()
	if err != nil || h[1].Superseded != 1 || h[1].Removed != 0 || h[0].Removed != 1 {
		t.Fatal(h, err)
	}
}

func TestLostLibraryResponse(t *testing.T) {
	for _, removing := range []bool{false, true} {
		id := strings.Repeat("b", 22)
		liked, writes := removing, 0
		a := historyApp(t, func(method string) (string, error) {
			if method == "GET" {
				if liked {
					return "[true]", nil
				}
				return "[false]", nil
			}
			writes++
			liked = method == "PUT"
			return "", io.ErrUnexpectedEOF
		})
		a.rows = []search.Result{{Status: "auto", Candidates: []search.Candidate{{Track: spotify.Track{ID: id}}}}}
		var err error
		if removing {
			if err = writeFile(a.historyPath(), []Transfer{{When: "A", Added: []string{id}}}); err != nil {
				t.Fatal(err)
			}
			err = a.Undo("A")
		} else {
			_, err = a.Transfer([]string{id})
		}
		if !errors.Is(err, errPending) || writes != 1 {
			t.Fatal(err, writes)
		}
		restart := App{dir: a.dir, ctx: a.ctx, account: a.account, http: a.http, db: a.db}
		h, err := restart.History()
		if err != nil || len(h) != 1 || len(h[0].Pending) != 1 || h[0].Pending[0] != id || h[0].Removing != removing {
			t.Fatal(h, err)
		}
		if err = restart.Undo(h[0].When); !errors.Is(err, errPending) {
			t.Fatal(err)
		}
		h, err = restart.Reconcile(h[0].When)
		if err != nil || len(h[0].Pending) != 0 || len(h[0].Added) != 0 || writes != 1 {
			t.Fatal(h, err)
		}
		if removing && h[0].Removed != 1 || !removing && len(h[0].Unverified) != 1 {
			t.Fatal(h)
		}
	}
}
