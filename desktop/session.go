package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/oauth2"
	"tuneport/internal/spotify"
)

type storedLogin struct {
	ClientID string
	Refresh  string
}

func (a *App) loginPath() string { return filepath.Join(a.dir, "spotify-session.bin") }

func (a *App) forgetLogin() error {
	if err := os.Remove(a.loginPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("Не удалось удалить сохранённый вход Spotify")
	}
	return nil
}

func (a *App) storeLogin(id, refresh string) error {
	if refresh == "" {
		return a.forgetLogin()
	}
	buf, err := json.Marshal(storedLogin{id, refresh})
	if err != nil {
		return err
	}
	defer clear(buf)
	encrypted, err := protect(buf, false)
	if err != nil {
		return errors.New("Windows не удалось защитить вход. Выберите вход на один сеанс")
	}
	return writeFile(a.loginPath(), encrypted)
}

func (a *App) loadLogin(id string) (string, error) {
	f, err := os.Open(a.loginPath())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	bad := errors.New("Не удалось прочитать сохранённый вход. Войдите в Spotify заново")
	if err != nil {
		return "", bad
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil || len(data) > 2<<20 {
		return "", bad
	}
	var encrypted []byte
	if json.Unmarshal(data, &encrypted) != nil {
		return "", bad
	}
	buf, err := protect(encrypted, true)
	if err != nil {
		return "", bad
	}
	defer clear(buf)
	var login storedLogin
	if json.Unmarshal(buf, &login) != nil || login.Refresh == "" {
		return "", bad
	}
	if login.ClientID != id {
		return "", errors.New("Client ID изменился. Войдите в Spotify заново")
	}
	return login.Refresh, nil
}

func (a *App) RestoreSession() (string, error) {
	s := a.Settings()
	if s.SessionOnly {
		return "", nil
	}
	if s.ClientID != "" && !clientIDPattern.MatchString(s.ClientID) {
		return "", errClientID
	}
	return a.signIn(s.ClientID, true, false)
}

func (a *App) Connect(id string) (string, error) {
	if !clientIDPattern.MatchString(id) {
		return "", errClientID
	}
	return a.signIn(id, false, a.Settings().SessionOnly)
}

func (a *App) HasSavedLogin() bool {
	_, err := os.Stat(a.loginPath())
	return !errors.Is(err, os.ErrNotExist)
}

func (a *App) signIn(id string, restore, temporary bool) (string, error) {
	if !a.auth.TryLock() {
		return "", errors.New("Операция уже выполняется")
	}
	defer a.auth.Unlock()
	ctx, cancel := context.WithCancel(a.ctx)
	// Startup verification can overlap a local import, review or export.
	// Only interactive login owns the foreground cancellation slot.
	if !restore {
		if !a.work.TryLock() {
			cancel()
			return "", errors.New("Операция уже выполняется")
		}
		defer a.work.Unlock()
		a.mu.Lock()
		a.cancel = cancel
		a.mu.Unlock()
		defer func() {
			a.mu.Lock()
			a.cancel = nil
			a.mu.Unlock()
		}()
	}
	connected := false
	defer func() {
		if !connected {
			cancel()
		}
	}()
	var token *oauth2.Token
	if restore {
		refresh, err := a.loadLogin(id)
		if err != nil || refresh == "" {
			return "", err
		}
		token = &oauth2.Token{RefreshToken: refresh}
	} else {
		var err error
		token, err = spotify.LoginLibrary(ctx, id, func(url string) error {
			runtime.BrowserOpenURL(a.ctx, url)
			return nil
		}, true) // A new PC may already have a different Spotify account in the browser.
		if err != nil {
			return "", err
		}
	}
	// Do not replace an existing session until the new account passes /me.
	refresh := token.RefreshToken
	h := spotify.SessionClient(ctx, id, token, func(value string) error {
		refresh = value
		if value == "" && connected {
			a.expired = true
		}
		if temporary || (!restore && !connected) {
			return nil
		}
		return a.storeLogin(id, value)
	})
	// Reserve a second /me call for a single refresh after HTTP 401.
	c, err := spotify.Connect(ctx, h, a.db, id, 2)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		if errors.Is(err, spotify.ErrLoginExpired) {
			return "", spotify.ErrLoginExpired
		}
		return "", err
	}
	if !restore {
		if temporary {
			if err := a.forgetLogin(); err != nil {
				return "", err
			}
		} else {
			if refresh == "" {
				return "", errors.New("Spotify не разрешил сохранить вход. Выберите вход на один сеанс")
			}
			if err := a.storeLogin(id, refresh); err != nil {
				return "", err
			}
		}
	}
	if restore {
		a.work.Lock()
		defer a.work.Unlock()
	}
	if a.session != nil {
		a.session()
	}
	if !a.offline {
		a.rows = nil
	}
	a.expired = false
	a.http, a.account, a.clientID, a.session = h, c.CacheScope(), id, cancel
	connected = true
	if c.DisplayName == "" {
		return "Spotify", nil
	}
	return c.DisplayName, nil
}

func (a *App) endSession() {
	if a.session != nil {
		a.session()
	}
	a.session = nil
	a.http = nil
	a.rows = nil
	a.account, a.clientID = "", ""
	a.expired = false
}

func (a *App) Disconnect() error {
	a.auth.Lock()
	defer a.auth.Unlock()
	a.work.Lock()
	defer a.work.Unlock()
	if err := a.forgetLogin(); err != nil {
		return err
	}
	a.endSession()
	return nil
}
