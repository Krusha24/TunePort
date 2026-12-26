package yandex

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RedirectURI must match the URL registered for this developer's application.
const RedirectURI = "http://127.0.0.1:8796/callback"

func randomValue() (string, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes[:]), nil
}

func callback(state string, codes chan<- string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		q := r.URL.Query()
		if r.Host != "127.0.0.1:8796" || r.URL.Path != "/callback" || r.Method != "GET" || q.Get("state") != state {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		code := q.Get("code")
		if q.Get("error") != "" {
			code = ""
		}
		select {
		case codes <- code:
			io.WriteString(w, "Вернитесь в TunePort для проверки доступа к музыке.")
		default:
			w.WriteHeader(http.StatusConflict)
		}
	}
}

// Login uses Yandex ID's authorization-code flow with PKCE. Only an app
// granted Music access can subsequently call ImportLikes.
func Login(ctx context.Context, clientID string, open func(string) error) (*Client, error) {
	if clientID == "" {
		return nil, errors.New("не настроен Client ID Яндекса")
	}
	state, err := randomValue()
	if err != nil {
		return nil, err
	}
	verifier, err := randomValue()
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {clientID}, "response_type": {"code"}, "redirect_uri": {RedirectURI},
		"state": {state}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])},
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:8796")
	if err != nil {
		return nil, errors.New("порт входа 8796 занят")
	}
	codes := make(chan string, 1)
	server := http.Server{Handler: callback(state, codes), ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	defer server.Close()
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()
	if err := open("https://oauth.yandex.ru/authorize?" + query.Encode()); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-stopped:
		return nil, err
	case code := <-codes:
		if code == "" {
			return nil, errors.New("вход отменён или Яндекс не предоставил доступ")
		}
		client := NewClient("")
		if err := client.exchange(ctx, clientID, verifier, code); err != nil {
			return nil, err
		}
		return client, nil
	}
}

func (c *Client) exchange(ctx context.Context, clientID, verifier, code string) error {
	form := url.Values{"client_id": {clientID}, "grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth.yandex.ru/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var result struct {
		Token string `json:"access_token"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil || result.Token == "" {
		return errors.New("Яндекс не подтвердил авторизацию приложения")
	}
	c.token = result.Token
	return nil
}
