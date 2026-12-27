package search

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tuneport/internal/storage"
)

type WebClient struct {
	endpoint string
	rss      bool
	cache    *storage.Cache
	client   *http.Client
	next     time.Time
}

func NewBing(db *storage.Cache) *WebClient {
	w, _ := NewWeb("https://www.bing.com", db)
	w.rss = true
	return w
}

func NewWeb(raw string, db *storage.Cache) (*WebClient, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return nil, errors.New("укажите HTTPS-адрес SearXNG или локальный сервер")
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + "/search"
	return &WebClient{endpoint: u.String(), cache: db, client: &http.Client{Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (s *WebClient) Find(ctx context.Context, q string) ([]string, error) {
	address := s.endpoint + "?format=json&q=" + url.QueryEscape(q)
	if s.rss {
		address = s.endpoint + "?format=rss&q=" + url.QueryEscape(q)
	}
	data, err := s.cache.GetContext(ctx, address)
	if err != nil {
		return nil, err
	}
	var ids []string
	if data != nil {
		err = json.Unmarshal(data, &ids)
		return ids, err
	}
	if d := time.Until(s.next); d > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(d):
		}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	s.next = time.Now().Add(time.Second)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s HTTP %d", req.URL.Hostname(), resp.StatusCode)
	}
	links, err := decodeLinks(io.LimitReader(resp.Body, 4<<20), s.rss)
	if err != nil {
		return nil, err
	}
	ids = trackIDs(links)
	data, err = json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return ids, s.cache.SetContext(ctx, address, data, time.Now().Add(24*time.Hour))
}

func decodeLinks(r io.Reader, rss bool) ([]string, error) {
	var links []string
	if rss {
		var feed struct {
			XMLName xml.Name `xml:"rss"`
			Channel *struct {
				Items []struct {
					Link string `xml:"link"`
				} `xml:"item"`
			} `xml:"channel"`
		}
		if err := xml.NewDecoder(r).Decode(&feed); err != nil {
			return nil, err
		}
		if feed.Channel == nil {
			return nil, errors.New("нет канала RSS")
		}
		for _, item := range feed.Channel.Items {
			links = append(links, item.Link)
		}
		return links, nil
	}
	var page struct {
		Results []struct {
			URL string `json:"url"`
		} `json:"results"`
	}
	if err := json.NewDecoder(r).Decode(&page); err != nil {
		return nil, err
	}
	if page.Results == nil {
		return nil, errors.New("нет массива results в ответе SearXNG")
	}
	for _, item := range page.Results {
		links = append(links, item.URL)
	}
	return links, nil
}

func trackIDs(links []string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, link := range links {
		if id := TrackID(link); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

type SavedLinks map[string][]string

func (s SavedLinks) Find(ctx context.Context, q string) ([]string, error) {
	return trackIDs(s[q]), ctx.Err()
}

// Discover keeps unverified URLs separate from scored Spotify tracks.
func Discover(ctx context.Context, s Source, w Web) (Result, error) {
	r := Result{Source: s, Status: "none", Google: GoogleLink(s.Recording())}
	if w == nil || clean(s.Title) == "" || clean(s.Artist) == "" {
		return r, nil
	}
	seen := map[string]bool{}
	for _, q := range GoogleQueries(s.Recording()) {
		ids, err := w.Find(ctx, q)
		if err != nil {
			return r, err
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				r.Links = append(r.Links, "https://open.spotify.com/track/"+id)
				r.Status = "review"
			}
		}
		if len(r.Links) >= 3 {
			break
		}
	}
	return r, nil
}
