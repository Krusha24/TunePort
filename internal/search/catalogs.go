package search

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"tuneport/internal/matcher"
	"tuneport/internal/storage"
)

// Catalogs is used sequentially by the search worker. No Spotify credentials
// are attached to public catalog requests.
type Catalogs struct {
	db     *storage.Cache
	http   *http.Client
	next   map[string]time.Time
	paused map[string]bool
}

func NewCatalogs(db *storage.Cache) *Catalogs {
	return &Catalogs{db, &http.Client{
		Timeout:       12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, map[string]time.Time{}, map[string]bool{}}
}

type Hint struct {
	Provider  string
	Recording matcher.Recording
	ISRC      string
}

var codePattern = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{3}[0-9]{7}$`)

func isrc(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if !codePattern.MatchString(s) {
		return ""
	}
	return s
}

func (c *Catalogs) get(ctx context.Context, host, query string, interval time.Duration, dst any) error {
	address := "https://" + host + query
	b, err := c.db.GetContext(ctx, address)
	if err != nil {
		return err
	}
	if b != nil && decodeProvider(host, b, dst) == nil {
		return nil
	}
	if c.paused[host] {
		return fmt.Errorf("запросы приостановлены до следующего запуска")
	}
	if d := time.Until(c.next[host]); d > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return err
	}
	c.next[host] = time.Now().Add(interval)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 || resp.StatusCode == 403 {
		c.paused[host] = true
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if err = decodeProvider(host, b, dst); err != nil {
		return err
	}
	return c.db.SetContext(ctx, address, b, time.Now().Add(24*time.Hour))
}

func decodeProvider(host string, b []byte, dst any) error {
	var envelope struct {
		Error         *struct{ Message string }
		Data, Results json.RawMessage
	}
	if err := json.Unmarshal(b, &envelope); err != nil {
		return err
	}
	if envelope.Error != nil {
		return fmt.Errorf("ошибка каталога: %s", envelope.Error.Message)
	}
	items := envelope.Data
	if host == "itunes.apple.com" {
		items = envelope.Results
	}
	if len(items) == 0 || items[0] != '[' {
		return fmt.Errorf("нет списка записей")
	}
	return json.Unmarshal(b, dst)
}

func (c *Catalogs) Lookup(ctx context.Context, s matcher.Recording) ([]Hint, []string) {
	q := url.QueryEscape(clean(s.Artist + " " + s.Title))
	var hints []Hint
	var warnings []string
	add := func(h Hint) {
		r := matcher.Compare(s, h.Recording)
		if r.Status == "auto" && r.Title == 1 && r.Artist >= 0.95 {
			hints = append(hints, h)
		}
	}
	var dz struct {
		Data []struct {
			Title, ISRC string
			Duration    int
			Artist      struct{ Name string }
			Album       struct{ Title string }
		}
	}
	err := c.get(ctx, "api.deezer.com", "/search?limit=10&q="+q, 500*time.Millisecond, &dz)
	if err != nil {
		warnings = append(warnings, "Deezer: не удалось уточнить запись")
	} else {
		for _, t := range dz.Data {
			add(Hint{"Deezer", matcher.Recording{Title: t.Title, Artist: t.Artist.Name, Album: t.Album.Title, DurationMS: t.Duration * 1000}, isrc(t.ISRC)})
		}
	}
	for _, h := range hints {
		if h.ISRC != "" {
			return hints, warnings
		}
	}
	var apple struct {
		Results []struct {
			TrackName, ArtistName, CollectionName string
			TrackTimeMillis                       int
		}
	}
	err = c.get(ctx, "itunes.apple.com", "/search?entity=song&limit=10&country=US&term="+q, 3100*time.Millisecond, &apple)
	if err != nil {
		warnings = append(warnings, "iTunes: не удалось уточнить запись")
	} else {
		for _, t := range apple.Results {
			add(Hint{"iTunes", matcher.Recording{Title: t.TrackName, Artist: t.ArtistName, Album: t.CollectionName, DurationMS: t.TrackTimeMillis}, ""})
		}
	}
	return hints, warnings
}
