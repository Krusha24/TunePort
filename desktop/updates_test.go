package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCandidateUpdates(t *testing.T) {
	for _, tc := range []struct{ current, tag, status string }{
		{"0.9.0-rc.1", "v0.8.7", "current"},
		{"0.9.0-rc.1", "v0.9.0", "available"},
		{"0.9.0-rc.2", "v0.10.0", "available"},
		{"0.9.0-rc.1", "v0.9.0-rc.2", "failed"},
		{"0.9.0-rc.0", "v0.9.0", "failed"},
		{"0.9.0-rc.65535", "v0.9.0", "failed"},
		{"0.9.0-rc.01", "v0.9.0", "failed"},
	} {
		got := checkRelease(context.Background(), tc.current, releaseTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"tag_name":"` + tc.tag + `"}`))}, nil
		}))
		if got.Status != tc.status {
			t.Errorf("%s → %s: %s, want %s", tc.current, tc.tag, got.Status, tc.status)
		}
	}
}

func TestCheckRelease(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		want UpdateResult
	}{
		{"numeric", 200, `{"tag_name":"v0.10.0","html_url":"https://example.org"}`, UpdateResult{"available", "0.10.0"}},
		{"equal", 200, `{"tag_name":"v0.8.2"}`, UpdateResult{Status: "current"}},
		{"older", 200, `{"tag_name":"v0.7.99"}`, UpdateResult{Status: "current"}},
		{"draft", 200, `{"tag_name":"v1.0.0","draft":true}`, UpdateResult{Status: "unavailable"}},
		{"preview", 200, `{"tag_name":"v1.0.0","prerelease":true}`, UpdateResult{Status: "unavailable"}},
		{"invalid tag", 200, `{"tag_name":"v1.0.0/../../other"}`, UpdateResult{Status: "failed"}},
		{"truncated", 200, `{"tag_name":`, UpdateResult{Status: "failed"}},
		{"oversize", 200, `{"tag_name":"v2.0.0"}` + strings.Repeat(" ", 1<<20), UpdateResult{Status: "failed"}},
		{"private", 404, "", UpdateResult{Status: "unavailable"}},
		{"rate limit", 429, "", UpdateResult{Status: "limited"}},
		{"redirect", 302, "", UpdateResult{Status: "failed"}},
		{"offline", 0, "", UpdateResult{Status: "failed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got := checkRelease(context.Background(), "0.8.2", releaseTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls != 1 || r.Method != "GET" || r.URL.String() != latestRelease || r.Body != nil ||
					r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Fatal("unexpected update request")
				}
				if tc.code == 0 {
					return nil, context.DeadlineExceeded
				}
				return &http.Response{StatusCode: tc.code, Header: http.Header{"Location": {"https://example.org"}},
					Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			}))
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
