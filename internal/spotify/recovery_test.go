package spotify

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"tuneport/internal/storage"
)

func testCache(t *testing.T) *storage.Cache {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestLastCallLimitSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	calls := 0
	h := &http.Client{Transport: fakeTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return response(429, `{}`), nil
	})}
	db := testCache(t)
	c := Client{cache: db, http: h, Budget: 2, Calls: 1, app: "app", OnPause: func(*Limit) { t.Fatal("waiting with no remaining calls") }}
	_, err := c.Search(ctx, "first")
	var l *Limit
	if !errors.Is(err, ErrBudget) || !errors.As(err, &l) || l.Quota {
		t.Fatal(err)
	}
	if err := db.ClearCatalog(); err != nil {
		t.Fatal(err)
	}
	next := Client{cache: db, http: h, app: "app"}
	if _, err = next.Search(ctx, "second"); !errors.As(err, &l) || calls != 1 {
		t.Fatal(err, calls)
	}
	for range 2 {
		next := Client{cache: db, http: h, app: "app"}
		if _, err = next.ContainsBatch(ctx, []string{strings.Repeat("a", 22)}); !errors.As(err, &l) {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestInvalidSearchNeverCached(t *testing.T) {
	db := testCache(t)
	key := "spotify:u:/search?type=track&limit=10&q=test"
	if err := db.Set(key, []byte(`{}`), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	bodies := []string{`{}`, `{"tracks":{"items":null}}`, `{"tracks":{"items":[null]}}`, `{"tracks":{"items":[]}}`}
	c := Client{cache: db, account: "u", http: &http.Client{Transport: fakeTransport(func(*http.Request) (*http.Response, error) {
		body := bodies[0]
		bodies = bodies[1:]
		return response(200, body), nil
	})}}
	for i := range 5 {
		c.next = time.Time{}
		_, err := c.Search(context.Background(), "test")
		if (err != nil) != (i < 3) {
			t.Fatal(i, err)
		}
	}
	if c.Hits != 1 || c.Calls != 4 {
		t.Fatal(c.Hits, c.Calls)
	}
}

func TestProfileForbidden(t *testing.T) {
	calls := 0
	h := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/v1/me" {
			t.Fatal(r.URL.Path)
		}
		return response(http.StatusForbidden, "private diagnostic"), nil
	})}
	client, err := Connect(context.Background(), h, testCache(t), "client", 2)
	if client != nil || calls != 1 || err == nil || !strings.Contains(err.Error(), "403") ||
		!strings.Contains(err.Error(), "Client ID") || strings.Contains(err.Error(), "private diagnostic") {
		t.Fatal(client, calls, err)
	}
}

func TestRefreshStopsWithRequest(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	http.DefaultTransport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		cancel()
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(time.Second):
			t.Fatal("refresh ignored request cancellation")
			return nil, context.DeadlineExceeded
		}
	})
	h := SessionClient(context.Background(), "client", &oauth2.Token{RefreshToken: "fake"}, nil)
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.spotify.com/v1/me", nil)
	if _, err := h.Do(req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestUnauthorizedReadRefreshesOnce(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		old := http.DefaultTransport
		defer func() { http.DefaultTransport = old }()
		refresh, reads := 0, 0
		http.DefaultTransport = fakeTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "accounts.spotify.com" {
				refresh++
				res := response(200, `{"access_token":"new","token_type":"Bearer","refresh_token":"rotated","expires_in":3600}`)
				res.Header.Set("Content-Type", "application/json")
				return res, nil
			}
			reads++
			if repeat || r.Header.Get("Authorization") != "Bearer new" {
				return response(401, ""), nil
			}
			return response(200, `{"tracks":{"items":[]}}`), nil
		})
		var saved []string
		h := SessionClient(context.Background(), "client", &oauth2.Token{AccessToken: "old", RefreshToken: "refresh"}, func(v string) error { saved = append(saved, v); return nil })
		c := Client{cache: testCache(t), http: h, Budget: 2}
		_, err := c.Search(context.Background(), "song")
		if refresh != 1 || reads != 2 || c.Calls != 2 || len(saved) == 0 || saved[0] != "rotated" || repeat != errors.Is(err, ErrLoginExpired) || !repeat && err != nil {
			t.Fatal(refresh, reads, saved, err)
		}
		if repeat && saved[len(saved)-1] != "" {
			t.Fatal(saved)
		}
	}
}

func TestUnauthorizedWriteIsNotReplayed(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	calls := 0
	http.DefaultTransport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "DELETE" {
			t.Fatal(r.Method)
		}
		return response(401, ""), nil
	})
	ctx := context.Background()
	h := SessionClient(ctx, "client", &oauth2.Token{AccessToken: "old", RefreshToken: "refresh"}, nil)
	c := Client{http: h}
	if err := c.RemoveBatch(ctx, []string{strings.Repeat("x", 22)}); err == nil || calls != 1 {
		t.Fatal(err, calls)
	}
}
