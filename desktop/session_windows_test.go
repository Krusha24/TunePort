package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tuneport/internal/spotify"
	"tuneport/internal/storage"
)

type oauthTransport func(*http.Request) (*http.Response, error)

func TestForgetLoginWithoutRestore(t *testing.T) {
	a := App{dir: t.TempDir(), ctx: context.Background()}
	s := Settings{ClientID: strings.Repeat("c", 32), SessionOnly: true, Mode: "balanced", Budget: 100}
	if err := a.storeLogin(s.ClientID, "test-refresh"); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	invalid := s
	invalid.ClientID = "bad"
	if a.SaveSettings(invalid) == nil || a.Settings().ClientID != s.ClientID {
		t.Fatal("invalid setting persisted")
	}
	if _, err := a.Connect(invalid.ClientID); !errors.Is(err, errClientID) {
		t.Fatal(err)
	}
	restart := App{dir: a.dir, ctx: context.Background()}
	if name, err := restart.RestoreSession(); err != nil || name != "" || !restart.HasSavedLogin() {
		t.Fatal(name, err)
	}
	if err := restart.Disconnect(); err != nil || restart.HasSavedLogin() {
		t.Fatal(err)
	}
}

func (f oauthTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProtectedSessionLifecycle(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "cache.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	newApp := func() *App { return &App{dir: dir, db: db, ctx: context.Background()} }
	a := newApp()
	settings := Settings{ClientID: strings.Repeat("b", 32), Budget: 100, Mode: "balanced"}
	if err := a.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := a.storeLogin(settings.ClientID, "test-refresh-1"); err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(a.loginPath())
	var encrypted []byte
	if err != nil || json.Unmarshal(blob, &encrypted) != nil || bytes.Contains(encrypted, []byte("test-refresh-1")) {
		t.Fatal("unprotected login")
	}
	if _, err := a.loadLogin("other"); err == nil {
		t.Fatal("wrong application accepted")
	}
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	mode, expected := "offline", "test-refresh-1"
	http.DefaultTransport = oauthTransport(func(r *http.Request) (*http.Response, error) {
		code := 200
		var body string
		switch r.URL.String() {
		case "https://accounts.spotify.com/api/token":
			if r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != expected || r.FormValue("client_id") != settings.ClientID {
				t.Fatal("unexpected refresh request")
			}
			switch mode {
			case "offline":
				return nil, errors.New("offline")
			case "revoked":
				code, body = 400, `{"error":"invalid_grant"}`
			case "rotate":
				// A user can start a local operation while OAuth is pending.
				_, end, err := a.begin()
				if err != nil {
					t.Fatal("background sign-in blocked local work", err)
				}
				end()
				body = `{"access_token":"test-access","token_type":"Bearer","expires_in":3600,"refresh_token":"test-refresh-2"}`
			default:
				body = `{"access_token":"test-access","token_type":"Bearer","expires_in":3600}`
			}
		case "https://api.spotify.com/v1/me":
			if r.Header.Get("Authorization") != "Bearer test-access" {
				t.Fatal("profile not authenticated")
			}
			body = `{"id":"test-account","display_name":"Test"}`
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if _, err := a.RestoreSession(); err == nil {
		t.Fatal("offline accepted")
	}
	mode = "rotate"
	if name, err := a.RestoreSession(); err != nil || name != "Test" {
		t.Fatal(name, err)
	}
	scope := a.account
	a.endSession()
	a = newApp()
	mode, expected = "keep", "test-refresh-2"
	if _, err := a.RestoreSession(); err != nil || a.account != scope {
		t.Fatal("restart", err)
	}
	a.endSession()
	mode = "revoked"
	if _, err := a.RestoreSession(); !errors.Is(err, spotify.ErrLoginExpired) {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.loginPath()); !os.IsNotExist(err) {
		t.Fatal("revoked login retained")
	}
	if err := a.storeLogin(settings.ClientID, expected); err != nil {
		t.Fatal(err)
	}
	mode = "keep"
	if _, err := a.RestoreSession(); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil || a.http != nil || a.account != "" {
		t.Fatal("logout", err)
	}
	if name, err := newApp().RestoreSession(); err != nil || name != "" {
		t.Fatal("logout not persisted")
	}
}
