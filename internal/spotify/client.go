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

func (c *Client) VisitSearches(visit func([]Track)) error {
	return c.cache.VisitSearches(c.account, func(b []byte) error {
		var result struct{ Tracks struct{ Items []Track } }
		if err := json.Unmarshal(b, &result); err != nil {
			return err
		}
		visit(result.Tracks.Items)
		return nil
	})
}

func (c *Client) CachedEditions(code string) ([]Track, error) {
	data, err := c.cache.TracksByISRC(c.account, code)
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

func (c *Client) get(ctx context.Context, path string, dst any) error {
	key := "spotify:" + c.account + ":" + path
	if path != "/me" {
		b, err := c.cache.Get(key)
		if err != nil {
			return err
		}
		if b != nil {
			c.Hits++
			return json.Unmarshal(b, dst)
		}
	}
	endpoint := strings.Split(strings.SplitN(path, "?", 2)[0], "/")[1]
	block := "quota:" + c.app + ":" + endpoint
	if b, err := c.cache.Get(block); err != nil {
		return err
	} else if b != nil {
		var until time.Time
		if err := until.UnmarshalText(b); err != nil {
			return err
		}
		if err := c.pause(ctx, &Limit{until, true}); err != nil {
			return err
		}
	}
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
		if res.StatusCode == 429 {
			var body struct {
				Error struct {
					Reason string `json:"reason"`
				} `json:"error"`
			}
			_ = json.Unmarshal(b, &body)
			until := retryAt(res.Header.Get("Retry-After"))
			if body.Error.Reason == "QUOTA_EXCEEDED" {
				if res.Header.Get("Retry-After") == "" {
					until = time.Now().Add(24 * time.Hour)
				}
				encoded, _ := until.MarshalText()
				if err := c.cache.Set(block, encoded, until.Add(time.Second)); err != nil {
					return err
				}
				if attempt >= 3 {
					return &Limit{until, true}
				}
				if err := c.pause(ctx, &Limit{until, true}); err != nil {
					return err
				}
				continue
			}
			if attempt >= 3 {
				return &Limit{until, false}
			}
			if time.Until(until) > 30*time.Second {
				if err := c.pause(ctx, &Limit{until, false}); err != nil {
					return err
				}
				continue
			}
			if c.Calls < c.Budget || c.Budget <= 0 {
				if c.OnShortWait != nil {
					c.OnShortWait(until)
				}
				if err := c.waitForRetry(ctx, until); err != nil {
					return err
				}
			}
			c.next = until
			continue
		}
		if res.StatusCode == 404 {
			return ErrNotFound
		}
		if res.StatusCode != 200 {
			return fmt.Errorf("Spotify %s: HTTP %d", endpoint, res.StatusCode)
		}
		if err := json.Unmarshal(b, dst); err != nil {
			return err
		}
		if path == "/me" {
			return nil
		}
		return c.cache.Set(key, b, time.Now().Add(24*time.Hour))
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
	var result struct {
		Tracks struct {
			Items []Track `json:"items"`
		} `json:"tracks"`
	}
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
		var page struct {
			Items []Track `json:"items"`
			Next  string  `json:"next"`
		}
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
