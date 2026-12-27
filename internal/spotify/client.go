// Package spotify provides a sequential, budgeted Spotify catalog client.
package spotify

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"tuneport/internal/matcher"
	"tuneport/internal/storage"
)

type Artist struct {
	Name string `json:"name"`
}
type Album struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ReleaseDate string `json:"release_date,omitempty"`
}
type Track struct {
	Restrictions *struct {
		Reason string `json:"reason"`
	} `json:"restrictions,omitempty"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Artists    []Artist `json:"artists"`
	Album      Album    `json:"album"`
	DurationMS int      `json:"duration_ms"`
	Playable   *bool    `json:"is_playable,omitempty"`
}

func (t Track) Recording() matcher.Recording {
	var names []string
	for _, a := range t.Artists {
		names = append(names, a.Name)
	}
	return matcher.Recording{Title: t.Name, Artist: strings.Join(names, ", "), Album: t.Album.Name, DurationMS: t.DurationMS}
}

var ErrBudget = errors.New("достигнут заданный предел запросов")
var ErrNotFound = errors.New("запись Spotify недоступна")
var validID = regexp.MustCompile(`^[a-zA-Z0-9]{22}$`)

type Limit struct {
	Until time.Time
	Quota bool
}

func (l *Limit) Error() string {
	kind := "лимит частоты"
	if l.Quota {
		kind = "квота Spotify"
	}
	return kind + "; продолжить после " + l.Until.Local().Format("02.01.2006 15:04:05")
}

type Client struct {
	DisplayName         string
	OnPause             func(*Limit)
	OnShortWait         func(time.Time)
	Waited              time.Duration
	Requests            map[string]int
	Country             string
	http                *http.Client
	cache               *storage.Cache
	account, app        string
	Budget, Calls, Hits int
	next                time.Time
}

func (c *Client) CacheScope() string { return c.account }

func (c *Client) VisitSearches(ctx context.Context, visit func([]Track)) error {
	return c.cache.VisitSearches(ctx, c.account, func(b []byte) error {
		var result searchResponse
		if err := decodeCatalog(b, &result); err != nil {
			return nil // Ignore invalid legacy entries; get will fetch them again.
		}
		visit(result.Tracks.Items)
		return nil
	})
}

func (c *Client) CachedEditions(ctx context.Context, code string) ([]Track, error) {
	data, err := c.cache.TracksByISRC(ctx, c.account, code)
	if err != nil {
		return nil, err
	}
	var tracks []Track
	for _, b := range data {
		var t Track
		if err := json.Unmarshal(b, &t); err != nil {
			return nil, err
		}
		tracks = append(tracks, t)
	}
	return tracks, nil
}

// net/http errors can include the full search query or library IDs.
func requestError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrLoginExpired) {
		return ErrLoginExpired
	}
	return errors.New("Не удалось связаться со Spotify. Проверьте подключение и повторите попытку")
}

func Connect(ctx context.Context, h *http.Client, db *storage.Cache, clientID string, budget int) (*Client, error) {
	return ConnectWithPause(ctx, h, db, clientID, budget, nil)
}

func ConnectWithPause(ctx context.Context, h *http.Client, db *storage.Cache, clientID string, budget int, pause func(*Limit)) (*Client, error) {
	c := &Client{http: h, cache: db, Budget: budget, app: clientID, OnPause: pause}
	var me struct {
		ID, Country string
		Name        string `json:"display_name"`
	}
	if err := c.get(ctx, "/me", &me); err != nil {
		return nil, err
	}
	if me.ID == "" {
		return nil, errors.New("Spotify не вернул ID аккаунта")
	}
	c.account = fmt.Sprintf("%x", sha256.Sum256([]byte(clientID+":"+me.ID+":"+me.Country)))
	c.Country = me.Country
	c.DisplayName = me.Name
	return c, nil
}

func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func retryAt(header string) time.Time {
	if seconds, err := strconv.ParseInt(header, 10, 32); err == nil && seconds > 0 {
		return time.Now().Add(time.Duration(seconds) * time.Second)
	}
	if t, err := http.ParseTime(header); err == nil && t.After(time.Now()) {
		return t
	}
	return time.Now().Add(time.Second)
}

func (c *Client) limit(endpoint string, res *http.Response, b []byte) (*Limit, error) {
	var body struct{ Error struct{ Reason string } }
	_ = json.Unmarshal(b, &body)
	header := res.Header.Get("Retry-After")
	l := &Limit{Until: retryAt(header), Quota: body.Error.Reason == "QUOTA_EXCEEDED"}
	prefix := "rate:"
	if l.Quota {
		prefix = "quota:"
		if header == "" {
			l.Until = time.Now().Add(24 * time.Hour)
		}
	}
	if c.cache != nil {
		data, _ := l.Until.MarshalText()
		if err := c.cache.Set(prefix+c.app+":"+endpoint, data, l.Until.Add(time.Second)); err != nil {
			return nil, err
		}
	}
	return l, nil
}

func (c *Client) deadline(ctx context.Context, endpoint string) (*Limit, error) {
	if c.cache == nil {
		return nil, nil
	}
	var latest *Limit
	for _, prefix := range []string{"quota:", "rate:"} {
		b, err := c.cache.GetContext(ctx, prefix+c.app+":"+endpoint)
		if err != nil {
			return nil, err
		}
		if b == nil {
			continue
		}
		var until time.Time
		if err := until.UnmarshalText(b); err != nil {
			return nil, err
		}
		if until.After(time.Now()) && (latest == nil || until.After(latest.Until)) {
			latest = &Limit{until, prefix == "quota:"}
		}
	}
	return latest, nil
}

func (c *Client) waitLimit(ctx context.Context, l *Limit, attempt int) error {
	if c.Budget > 0 && c.Calls >= c.Budget {
		return errors.Join(ErrBudget, l)
	}
	if attempt >= 3 {
		return l
	}
	if l.Quota || time.Until(l.Until) > 30*time.Second {
		return c.pause(ctx, l)
	}
	if c.OnShortWait != nil {
		c.OnShortWait(l.Until)
	}
	return c.waitForRetry(ctx, l.Until)
}

type searchResponse struct{ Tracks struct{ Items []Track } }
type albumPage struct {
	Items []Track
	Next  string
}

func decodeCatalog(b []byte, dst any) error {
	invalid := errors.New("Spotify вернул неполные данные. Повторите поиск позже.")
	if err := json.Unmarshal(b, dst); err != nil {
		return invalid
	}
	var items []Track
	switch v := dst.(type) {
	case *searchResponse:
		items = v.Tracks.Items
	case *albumPage:
		items = v.Items
	case *Track:
		if v.ID == "" {
			return invalid
		}
		return nil
	default:
		return nil
	}
	if items == nil {
		return invalid
	}
	for _, t := range items {
		if t.ID == "" {
			return invalid
		}
	}
	return nil
}

func (c *Client) get(ctx context.Context, path string, dst any) error {
	key := "spotify:" + c.account + ":" + path
	if path != "/me" {
		b, err := c.cache.GetContext(ctx, key)
		if err != nil {
			return err
		}
		if b != nil && decodeCatalog(b, dst) == nil {
			c.Hits++
			return nil
		} else if b != nil {
			// A partial decode must never supply fields missing from the retry.
			switch v := dst.(type) {
			case *searchResponse:
				*v = searchResponse{}
			case *albumPage:
				*v = albumPage{}
			case *Track:
				*v = Track{}
			}
		}
	}
	endpoint := strings.Split(strings.SplitN(path, "?", 2)[0], "/")[1]
	if l, err := c.deadline(ctx, endpoint); err != nil {
		return err
	} else if l != nil {
		if err := c.waitLimit(ctx, l, 0); err != nil {
			return err
		}
	}
	refreshed := false
	for attempt := 0; ; attempt++ {
		if c.Budget > 0 && c.Calls >= c.Budget {
			return ErrBudget
		}
		if err := wait(ctx, time.Until(c.next)); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "https://api.spotify.com/v1"+path, nil)
		if err != nil {
			return err
		}
		c.Calls++
		if c.Requests == nil {
			c.Requests = map[string]int{}
		}
		c.Requests[endpoint]++
		c.next = time.Now().Add(300 * time.Millisecond)
		res, err := c.http.Do(req)
		if err != nil {
			return requestError(ctx, err)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		if err != nil {
			return err
		}
		if res.StatusCode == 401 {
			if err := c.unauthorized(!refreshed); err != nil {
				return err
			}
			refreshed = true
			continue
		}
		if res.StatusCode == 429 {
			l, err := c.limit(endpoint, res, b)
			if err != nil {
				return err
			}
			if err = c.waitLimit(ctx, l, attempt); err != nil {
				return err
			}
			continue
		}
		if res.StatusCode == http.StatusForbidden && path == "/me" {
			return errors.New("Spotify отказал в доступе к профилю (HTTP 403). Проверьте подключение и доступность Spotify в вашем регионе. Если используете VPN, убедитесь, что он работает и для TunePort. Проверьте аккаунт в браузере, Client ID и разрешения в Spotify Dashboard.")
		}
		if res.StatusCode == 404 {
			return ErrNotFound
		}
		if res.StatusCode != 200 {
			return fmt.Errorf("Spotify %s: HTTP %d", endpoint, res.StatusCode)
		}
		if err := decodeCatalog(b, dst); err != nil {
			return err
		}
		if path == "/me" {
			return nil
		}
		return c.cache.SetContext(ctx, key, b, time.Now().Add(24*time.Hour))
	}
}

func (c *Client) pause(ctx context.Context, l *Limit) error {
	if c.OnPause == nil {
		return l
	}
	c.OnPause(l)
	return c.waitForRetry(ctx, l.Until.Add(time.Second))
}

func (c *Client) waitForRetry(ctx context.Context, until time.Time) error {
	start := time.Now()
	err := wait(ctx, time.Until(until))
	c.Waited += time.Since(start)
	return err
}

func (c *Client) Search(ctx context.Context, q string) ([]Track, error) {
	var result searchResponse
	err := c.get(ctx, "/search?type=track&limit=10&q="+url.QueryEscape(q), &result)
	return result.Tracks.Items, err
}

func (c *Client) Track(ctx context.Context, id string) (Track, error) {
	var track Track
	if !validID.MatchString(id) {
		return track, errors.New("неверный Spotify ID")
	}
	err := c.get(ctx, "/tracks/"+id, &track)
	return track, err
}

func (c *Client) Album(ctx context.Context, album Album) ([]Track, error) {
	if !validID.MatchString(album.ID) {
		return nil, errors.New("неверный ID альбома")
	}
	var all []Track
	for offset := 0; ; {
		var page albumPage
		err := c.get(ctx, fmt.Sprintf("/albums/%s/tracks?limit=10&offset=%d", album.ID, offset), &page)
		if err != nil {
			return nil, err
		}
		for _, t := range page.Items {
			t.Album = album
			all = append(all, t)
		}
		if page.Next == "" {
			return all, nil
		}
		if len(page.Items) == 0 || len(all) > 5000 {
			return nil, errors.New("ошибка пагинации альбома")
		}
		offset += len(page.Items)
	}
}
