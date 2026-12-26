package spotify

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

const RedirectURI = "http://127.0.0.1:8888/callback"

// Login requests a read-only session. The refresh token lives in memory only.
func Login(ctx context.Context, clientID string, open func(string) error) (*http.Client, error) {
	t, err := login(ctx, clientID, open, []string{"user-read-private"}, false)
	if err != nil {
		return nil, err
	}
	return SessionClient(ctx, clientID, t, nil), nil
}

func LoginLibrary(ctx context.Context, clientID string, open func(string) error, switchUser bool) (*oauth2.Token, error) {
	return login(ctx, clientID, open, []string{"user-read-private", "user-library-read", "user-library-modify"}, switchUser)
}

func config(clientID string) oauth2.Config {
	return oauth2.Config{ClientID: clientID, RedirectURL: RedirectURI,
		Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.spotify.com/authorize", TokenURL: "https://accounts.spotify.com/api/token", AuthStyle: oauth2.AuthStyleInParams}}
}

func oauthContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})
}

var ErrLoginExpired = errors.New("Spotify отозвал доступ. Войдите снова")

// Keep the replacement refresh token before using a rotated access token.
// A transient network error must not discard a working login.
type sessionSource struct {
	mu     sync.Mutex
	source oauth2.TokenSource
	last   string
	save   func(string) error
}

func (s *sessionSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.source.Token()
	if err != nil {
		var response *oauth2.RetrieveError
		if errors.As(err, &response) && response.ErrorCode == "invalid_grant" {
			if s.save != nil {
				if err := s.save(""); err != nil {
					return nil, err
				}
			}
			return nil, ErrLoginExpired
		}
		return nil, errors.New("Не удалось обновить вход в Spotify. Проверьте подключение и повторите попытку")
	}
	if s.save != nil && t.RefreshToken != "" && t.RefreshToken != s.last {
		if err := s.save(t.RefreshToken); err != nil {
			return nil, err
		}
		s.last = t.RefreshToken
	}
	return t, nil
}

func SessionClient(ctx context.Context, id string, t *oauth2.Token, save func(string) error) *http.Client {
	cfg := config(id)
	ctx = oauthContext(ctx)
	src := &sessionSource{source: cfg.TokenSource(ctx, t), last: t.RefreshToken, save: save}
	client := oauth2.NewClient(ctx, src)
	client.Timeout = 25 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

func login(ctx context.Context, clientID string, open func(string) error, scopes []string, switchUser bool) (*oauth2.Token, error) {
	if clientID == "" {
		return nil, errors.New("нужен Spotify Client ID")
	}
	cfg := config(clientID)
	cfg.Scopes = scopes
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	l, err := net.Listen("tcp4", "127.0.0.1:8888")
	if err != nil {
		return nil, err
	}
	defer l.Close()
	code := make(chan string, 1)
	server := http.Server{ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		q := r.URL.Query()
		if r.Method != "GET" || r.Host != "127.0.0.1:8888" || r.URL.Path != "/callback" || q.Get("state") != state {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case code <- q.Get("code"):
			io.WriteString(w, "Вернитесь в TunePort. Эту вкладку можно закрыть.\nReturn to TunePort. You can close this tab.")
		default:
			w.WriteHeader(http.StatusConflict)
		}
	})}
	defer server.Close()
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(l) }()
	options := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}
	if switchUser {
		options = append(options, oauth2.SetAuthURLParam("show_dialog", "true"))
	}
	if err := open(cfg.AuthCodeURL(state, options...)); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Minute):
		return nil, errors.New("время для входа истекло")
	case err := <-stopped:
		return nil, err
	case value := <-code:
		if value == "" {
			return nil, errors.New("вход отменён")
		}
		token, err := cfg.Exchange(oauthContext(ctx), value, oauth2.VerifierOption(verifier))
		if err != nil {
			return nil, errors.New("не удалось подтвердить вход в Spotify")
		}
		return token, nil
	}
}
