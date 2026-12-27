package spotify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuneport/internal/storage"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func TestRequestPrivacy(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	failure := errors.New("private-transport-detail")
	h := &http.Client{Transport: fakeTransport(func(*http.Request) (*http.Response, error) {
		return nil, failure
	})}
	c := Client{cache: db, http: h}
	_, err = c.Search(context.Background(), "private-title")
	if err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "https://") {
		t.Fatal("network error leaked request details")
	}
	failure = ErrLoginExpired
	if _, err := Connect(context.Background(), h, db, "test", 1); !errors.Is(err, ErrLoginExpired) {
		t.Fatal("lost login expiration signal")
	}
}

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Retry-After": []string{"120"}}}
}

func TestPersistentQuotaAndCache(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.sqlite")
	calls := 0
	h := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Query().Get("q") == "first" {
			return response(200, `{"tracks":{"items":[{"id":"ok"}]}}`), nil
		}
		return response(429, `{"error":{"reason":"QUOTA_EXCEEDED"}}`), nil
	})}
	for range 2 {
		db, err := storage.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		c := Client{cache: db, http: h, app: "a", account: "u"}
		got, err := c.Search(context.Background(), "first")
		if err != nil || len(got) != 1 || got[0].ID != "ok" {
			t.Fatal(got, err)
		}
		_, err = c.Search(context.Background(), "other")
		var l *Limit
		if !errors.As(err, &l) || !l.Quota || time.Until(l.Until) < time.Minute {
			t.Fatal(err)
		}
		db.Close()
	}
	if calls != 2 {
		t.Fatal("unexpected network retries", calls)
	}
}

func TestRateLimitThenSuccess(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	n := 0
	client := Client{cache: db, http: &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		n++
		if n == 1 {
			resp := response(429, `{"error":{"status":429}}`)
			resp.Header.Set("Retry-After", "1")
			return resp, nil
		}
		return response(200, `{"tracks":{"items":[]}}`), nil
	})}}
	var retry time.Time
	client.OnShortWait = func(until time.Time) { retry = until }
	start := time.Now()
	_, err = client.Search(context.Background(), "test")
	if err != nil || n != 2 || time.Since(start) < time.Second || retry.Before(start.Add(time.Second)) || client.Waited < 900*time.Millisecond {
		t.Fatal(n, err, retry, client.Waited)
	}
}

func TestQuotaPauseIsCancelableAndDoesNotSpendBudget(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := Client{cache: db, Budget: 2, http: &http.Client{Transport: fakeTransport(func(*http.Request) (*http.Response, error) {
		return response(429, `{"error":{"reason":"QUOTA_EXCEEDED"}}`), nil
	})}, OnPause: func(l *Limit) {
		if !l.Quota {
			t.Fatal(l)
		}
		cancel()
	}}
	_, err = c.Search(ctx, "test")
	if !errors.Is(err, context.Canceled) || c.Calls != 1 {
		t.Fatal(c.Calls, err)
	}
}

func TestIndexUsesOnlyCurrentAccountAndUnexpiredSearches(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for path, ttl := range map[string]time.Duration{"a:/search?q=ok": time.Hour, "b:/search?q=other": time.Hour, "a:/search?q=expired": -time.Hour, "a:/tracks/example": time.Hour} {
		if err := db.Set("spotify:"+path, []byte(`{"tracks":{"items":[{"id":"`+path+`"}]}}`), time.Now().Add(ttl)); err != nil {
			t.Fatal(err)
		}
	}
	c := Client{cache: db, account: "a"}
	var tracks []Track
	err = c.VisitSearches(context.Background(), func(items []Track) { tracks = append(tracks, items...) })
	if err != nil || len(tracks) != 1 || tracks[0].ID != "a:/search?q=ok" {
		t.Fatal(tracks, err)
	}
}

func TestPagesAndBudget(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.spotify.com" {
			t.Fatal(r.URL)
		}
		if r.URL.Query().Get("offset") == "0" {
			return response(200, `{"items":[{"id":"x"}],"next":"https://other.invalid/"}`), nil
		}
		return response(200, `{"items":[{"id":"y"}]}`), nil
	})}
	c := Client{cache: db, http: h, Budget: 2}
	rows, err := c.Album(context.Background(), Album{ID: strings.Repeat("a", 22), Name: "test"})
	if err != nil || len(rows) != 2 || rows[1].Album.Name != "test" {
		t.Fatal(rows, err)
	}
	if _, err = c.Search(context.Background(), "outside"); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
}
