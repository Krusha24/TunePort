package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"tuneport/internal/storage"
)

type imageTransport func(*http.Request) (*http.Response, error)

func (f imageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCoverCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "images.sqlite")
	const cover = "/covers/get-music-content/22503874/1456be7e.a.4482607-3"
	var imageData bytes.Buffer
	if err := jpeg.Encode(&imageData, image.NewGray(image.Rect(0, 0, 100, 100)), nil); err != nil {
		t.Fatal(err)
	}
	requests := 0
	for pass := 0; pass < 2; pass++ {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		server := newCoverServer(db)
		server.client.Transport = imageTransport(func(r *http.Request) (*http.Response, error) {
			requests++
			if r.URL.String() != "https://avatars.yandex.net/get-music-content/22503874/1456be7e.a.4482607-3/100x100" {
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(imageData.Bytes()))}, nil
		})
		get := func(route string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			server.ServeHTTP(w, httptest.NewRequest("GET", route, nil))
			return w
		}
		if r := get(cover); r.Code != 200 || !bytes.Equal(r.Body.Bytes(), imageData.Bytes()) || requests != 1 {
			t.Fatal(pass, r.Code, requests)
		}
		if r := get("/covers/get-music-content/1/../profile"); r.Code != 404 {
			t.Fatal("invalid path accepted")
		}
		if err := db.TrimCovers(); err != nil {
			t.Fatal(err)
		}
		if pass == 1 {
			if err := db.ClearCovers(); err != nil {
				t.Fatal(err)
			}
			if r := get(cover); r.Code != 200 || requests != 2 {
				t.Fatal("not reloaded")
			}
		}
		db.Close()
	}
}
