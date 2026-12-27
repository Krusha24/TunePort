package yandex

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlaylist(t *testing.T) {
	client := NewClient("")
	client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.URL.Host != "api.music.yandex.net" {
			t.Fatal("unexpected auth or host")
		}
		var body string
		switch r.URL.RequestURI() {
		case "/playlist/test-uuid":
			body = `{"result":{"trackCount":4,"tracks":[{"id":1},{"id":"3"},{"id":1},{"id":9,"track":{"id":"9","title":"B","artists":[{"name":"Duo"}]}}]}}`
		case "/tracks":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Method != "POST" || strings.Join(r.PostForm["track-ids"], ",") != "1,3" {
				t.Fatalf("unexpected batch %v", r.PostForm)
			}
			body = `{"result":[{"id":"1","title":"A","artists":[{"name":"X"},{"name":"Y"}],"version":"Live","albums":[{"title":"Album"}],"durationMs":130000,"available":false}]}`
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	tracks, err := client.Playlist(context.Background(), "https://music.yandex.ru/playlists/test-uuid?utm_source=share")
	if err != nil || len(tracks) != 4 {
		t.Fatalf("%v %v", tracks, err)
	}
	a := tracks[0]
	if a.Title != "A (Live)" || a.Artist != "X, Y" || a.Album != "Album" || a.DurationMS != 130000 || a.Available == nil || *a.Available || a.Missing {
		t.Fatalf("metadata: %+v", a)
	}
	if !tracks[1].Missing || tracks[1].ID != "3" || tracks[2].ID != "1" || tracks[3].Order != 1 || tracks[3].Title != "B" {
		t.Fatalf("positions: %+v", tracks)
	}
}

func TestPlaylistOccurrenceMetadata(t *testing.T) {
	client := NewClient("")
	body := `{"result":{"tracks":[
	{"id":1,"track":{"id":1,"title":"First","artists":[{"name":"A"}]}},
	{"id":1,"track":{"id":1,"title":"Second","artists":[{"name":"B"}],"available":false}},
	{"id":2,"track":{"id":2,"title":"Lost","available":false,"error":"no-rights"}}]}}`
	client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		b := body
		if r.URL.Path == "/tracks" {
			b = `{"result":[]}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(b))}, nil
	})
	const link = "https://music.yandex.ru/playlists/test-uuid"
	rows, err := client.Playlist(context.Background(), link)
	if err != nil || len(rows) != 3 || rows[0].Title != "First" || rows[1].Title != "Second" || rows[2].Title != "Lost" || rows[2].Available == nil || *rows[2].Available || rows[2].CatalogError != "no-rights" {
		t.Fatal(rows, err)
	}
	for _, invalid := range []string{body + " garbage", `{"result":{"tracks":[{"id":2,"track":{"id":3}}]}}`} {
		body = invalid
		if _, err := client.Playlist(context.Background(), link); err == nil {
			t.Fatal("invalid playlist accepted")
		}
	}
}

func TestCatalogRights(t *testing.T) {
	client := NewClient("")
	client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		body := `{"result":[{"id":"42","available":false,"error":"no-rights","title":"Track"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	rows, err := client.Lookup(context.Background(), []string{"42", "43"})
	if err != nil || len(rows) != 2 || rows[0].CatalogError != "no-rights" || rows[0].Available == nil || *rows[0].Available || rows[1].Available != nil {
		t.Fatal(rows, err)
	}
	if _, err := client.Lookup(context.Background(), []string{"local-example"}); err == nil {
		t.Fatal("local ID accepted")
	}
}

func TestPartialPlaylist(t *testing.T) {
	client := NewClient("")
	client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/users/artist/playlists/3" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"result":{"trackCount":2755,"tracks":[{"id":1}]}}`))}, nil
	})
	rows, err := client.Playlist(context.Background(), "https://music.yandex.ru/users/artist/playlists/3")
	if err == nil || rows != nil || !strings.Contains(err.Error(), "2755") {
		t.Fatalf("partial list accepted: %v %v", rows, err)
	}
}

func TestLargeCollection(t *testing.T) {
	var refs []Like
	for i := 1; i <= 2755; i++ {
		refs = append(refs, Like{ID: fmt.Sprint(i)})
	}
	calls := 0
	client := NewClient("test")
	client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		ids := r.PostForm["track-ids"]
		if len(ids) > 100 || len(ids) == 0 {
			t.Fatalf("batch: %d", len(ids))
		}
		var entries []string
		for i := len(ids) - 1; i >= 0; i-- {
			entries = append(entries, fmt.Sprintf(`{"id":"%s","title":"T%s","artists":[{"name":"A"}]}`, ids[i], ids[i]))
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"result":[` + strings.Join(entries, ",") + `]}`))}, nil
	})
	rows, err := client.resolve(context.Background(), refs, nil)
	if err != nil || calls != 28 || len(rows) != 2755 {
		t.Fatalf("%d calls, %d rows, %v", calls, len(rows), err)
	}
	for i, row := range rows {
		if row.Title != "T"+refs[i].ID || row.Order != 2755-i {
			t.Fatal(i, row)
		}
	}
}

func TestLoginCallback(t *testing.T) {
	codes := make(chan string, 1)
	handler := callback("valid", codes)
	for _, suffix := range []string{"?state=other&code=1", "/other?state=valid&code=2"} {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("GET", RedirectURI+suffix, nil))
		if w.Code != 400 || len(codes) != 0 {
			t.Fatal("invalid callback accepted")
		}
	}
	w := httptest.NewRecorder()
	handler(w, httptest.NewRequest("GET", RedirectURI+"?state=valid&code=1234", nil))
	if w.Code != 200 || len(codes) != 1 || <-codes != "1234" {
		t.Fatal("expected authorization code")
	}
}
