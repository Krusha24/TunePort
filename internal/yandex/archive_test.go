package yandex

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeka/zip"
)

func TestArchiveRejectsMissingLikeType(t *testing.T) {
	for _, item := range []string{"null", "{}"} {
		if _, err := archiveLikes([]byte(`[{"type":"track","id":1,"timestamp":"2020-01-01T00:00:00Z"},`+item+`]`), false); err == nil {
			t.Fatal(item)
		}
	}
}

func TestAmbiguousLikesRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "duplicate.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, name := range []string{"music/likes.json", `music\likes.json`} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, `[]`); err != nil {
			t.Fatal(err)
		}
	}
	if z.Close() != nil || f.Close() != nil {
		t.Fatal("failed to prepare archive")
	}
	if _, err := readArchive(path, ""); !errors.Is(err, errArchive) {
		t.Fatal("ambiguous archive accepted", err)
	}
}

func TestArchiveImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.7z")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	w, err := z.Encrypt("music/likes.json", "test-password", zip.AES128Encryption)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(w, `[
		{"id":"1","type":"own-track","title":"First","timestamp":"2020-01-01T00:00:00Z"},
		{"id":"not-a-track","type":"artist"},
		{"id":"2","type":"own-track","title":"Removed","timestamp":"2021-01-01T00:00:00Z"},
		{"id":"1","type":"own-track","title":"Again","timestamp":"2022-01-01T00:00:00Z"}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	client := NewClient("")
	calls := 0
	client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/tracks" || r.Header.Get("Authorization") != "" || string(body) != "track-ids=1&track-ids=2" {
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"result":[{"id":1,"title":"Song","artists":[{"name":"Band"}]}]}`))}, nil
	})
	if _, err = client.ImportArchive(context.Background(), path, "bad", false, nil); !errors.Is(err, errArchive) || calls != 0 {
		t.Fatal(err, calls)
	}
	for _, keep := range []bool{false, true} {
		rows, err := client.ImportArchive(context.Background(), path, "test-password", keep, nil)
		want := 2
		if keep {
			want = 3
		}
		if err != nil || len(rows) != want || rows[0].Artist != "Band" || rows[0].AddedAt != "2022-01-01T00:00:00Z" || rows[1].Title != "Removed" || !rows[1].Missing || rows[want-1].Order != want {
			t.Fatal(rows, err)
		}
	}
}
