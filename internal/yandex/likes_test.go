package yandex

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Replaces the network, keeping the real request construction and decoding.
type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestLikes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   int
	}{
		{"empty", 200, `{"result":{"library":{"tracks":[]}}}`, 0},
		{"order", 200, `{"result":{"library":{"tracks":[{"id":"92","timestamp":"2026-01-01"},{"id":11},{"id":92}]}}}`, 3},
		{"missing list", 200, `{"result":{}}`, -1},
		{"missing id", 200, `{"result":{"library":{"tracks":[{"id":"1"},{}]}}}`, -1},
		{"forbidden", 403, `access denied`, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient("test-only")
			client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "OAuth test-only" || r.Method != "GET" || r.URL.Host != "api.music.yandex.net" {
					t.Fatal("unexpected request")
				}
				status, body := tc.status, tc.body
				switch r.URL.RequestURI() {
				case "/account/status":
					status, body = 200, `{"result":{"account":{"uid":42}}}`
				case "/users/42/likes/tracks?if-modified-since-revision=0":
				default:
					t.Fatalf("unexpected path: %s", r.URL.Path)
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			got, err := client.Likes(context.Background())
			if tc.want < 0 {
				if err == nil || got != nil {
					t.Fatal("expected error without partial data")
				}
				return
			}
			if err != nil || len(got) != tc.want {
				t.Fatalf("likes=%v, err=%v", got, err)
			}
			if len(got) > 0 && (got[0].ID != "92" || got[1].ID != "11" || got[2].ID != "92" || got[0].Timestamp != "2026-01-01") {
				t.Fatalf("order or metadata lost: %v", got)
			}
		})
	}
}
