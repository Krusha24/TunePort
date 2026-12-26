package yandex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Track uses the existing TunePort export schema. A missing catalog entry
// retains its position and ID so a later lookup can recover it.
type Track struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Artist       string `json:"artist"`
	Album        string `json:"album"`
	CoverURI     string `json:"coverUri,omitempty"`
	DurationMS   int    `json:"durationMs"`
	Available    *bool  `json:"available"`
	AddedAt      string `json:"addedAt"`
	URL          string `json:"url"`
	Order        int    `json:"order"`
	Missing      bool   `json:"missing,omitempty"`
	CatalogError string `json:"catalogError,omitempty"`
}

type catalogTrack struct {
	Error    string      `json:"error"`
	ID       json.Number `json:"id"`
	Title    string      `json:"title"`
	Version  string      `json:"version"`
	CoverURI string      `json:"coverUri"`
	Artists  []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Albums []struct {
		Title    string `json:"title"`
		CoverURI string `json:"coverUri"`
	} `json:"albums"`
	DurationMS int   `json:"durationMs"`
	Available  *bool `json:"available"`
}

var (
	modernURL = regexp.MustCompile(`^/playlists/([a-zA-Z0-9._-]{3,120})/?$`)
	legacyURL = regexp.MustCompile(`^/users/([a-zA-Z0-9._-]{1,100})/playlists/([0-9]{1,20})/?$`)
)

func playlistPath(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil && u.Scheme == "https" && u.User == nil && u.Host == "music.yandex.ru" {
		if m := modernURL.FindStringSubmatch(u.Path); m != nil && strings.Trim(m[1], ".") != "" {
			return "/playlist/" + m[1], nil
		}
		if m := legacyURL.FindStringSubmatch(u.Path); m != nil && strings.Trim(m[1], ".") != "" {
			return "/users/" + m[1] + "/playlists/" + m[2], nil
		}
	}
	return "", errors.New("нужна полная ссылка https://music.yandex.ru/playlists/… или /users/…/playlists/…")
}

// Playlist returns the exact order displayed by Yandex, including duplicates.
func (c *Client) Playlist(ctx context.Context, raw string) ([]Track, error) {
	path, err := playlistPath(raw)
	if err != nil {
		return nil, err
	}
	var result struct {
		Count  *int `json:"trackCount"`
		Tracks []struct {
			ID        json.Number  `json:"id"`
			Timestamp string       `json:"timestamp"`
			Track     catalogTrack `json:"track"`
		} `json:"tracks"`
	}
	if err := c.get(ctx, path, &result); err != nil {
		return nil, err
	}
	if result.Tracks == nil {
		return nil, errors.New("Яндекс не вернул список треков. Возможно, плейлист закрыт")
	}
	if result.Count != nil && *result.Count != len(result.Tracks) {
		return nil, fmt.Errorf("неполный ответ Яндекса: %d из %d записей", len(result.Tracks), *result.Count)
	}
	refs := make([]Like, len(result.Tracks))
	known := make(map[string]catalogTrack)
	for i, item := range result.Tracks {
		id := item.ID.String()
		if id == "" {
			id = item.Track.ID.String()
		}
		if id == "" {
			return nil, fmt.Errorf("нет ID у записи №%d", i+1)
		}
		refs[i] = Like{ID: id, Timestamp: item.Timestamp}
		if item.Track.Title != "" && len(item.Track.Artists) > 0 {
			known[id] = item.Track
		}
	}
	return c.resolve(ctx, refs, known)
}

func (c *Client) ImportLikes(ctx context.Context) ([]Track, error) {
	refs, err := c.Likes(ctx)
	if err != nil {
		return nil, err
	}
	return c.resolve(ctx, refs, make(map[string]catalogTrack))
}

// Lookup asks the current catalog about specific track IDs, independently of
// playlist visibility. Availability is a snapshot, not a region diagnosis.
func (c *Client) Lookup(ctx context.Context, ids []string) ([]Track, error) {
	refs := make([]Like, len(ids))
	for i, id := range ids {
		if id == "" || strings.Trim(id, "0123456789") != "" {
			return nil, fmt.Errorf("неверный ID в позиции %d", i+1)
		}
		refs[i].ID = id
	}
	return c.resolve(ctx, refs, make(map[string]catalogTrack))
}

func (c *Client) resolve(ctx context.Context, refs []Like, known map[string]catalogTrack) ([]Track, error) {
	return c.resolveProgress(ctx, refs, known, nil)
}

func (c *Client) resolveProgress(ctx context.Context, refs []Like, known map[string]catalogTrack, progress func(int, int)) ([]Track, error) {
	var ids []string
	for _, ref := range refs {
		if _, ok := known[ref.ID]; !ok {
			ids = append(ids, ref.ID)
			known[ref.ID] = catalogTrack{}
		}
	}
	for start := 0; start < len(ids); start += 100 {
		var batch []catalogTrack
		form := url.Values{"track-ids": ids[start:min(start+100, len(ids))]}
		if err := c.request(ctx, "/tracks", form, &batch); err != nil {
			return nil, fmt.Errorf("загрузка сведений о треках: %w", err)
		}
		for _, t := range batch {
			known[t.ID.String()] = t
		}
		if progress != nil {
			progress(min(start+100, len(ids)), len(ids))
		}
	}
	rows := make([]Track, len(refs))
	for i, ref := range refs {
		t := known[ref.ID]
		var artists []string
		for _, a := range t.Artists {
			if a.Name != "" {
				artists = append(artists, a.Name)
			}
		}
		row := Track{ID: ref.ID, Order: len(refs) - i, AddedAt: ref.Timestamp,
			Title: t.Title, Artist: strings.Join(artists, ", "), Available: t.Available,
			DurationMS: t.DurationMS, CoverURI: t.CoverURI, URL: "https://music.yandex.ru/track/" + ref.ID,
			CatalogError: t.Error, Missing: t.Title == "" || len(artists) == 0}
		if len(t.Albums) > 0 {
			row.Album = t.Albums[0].Title
			if row.CoverURI == "" {
				row.CoverURI = t.Albums[0].CoverURI
			}
		}
		if t.Version != "" && !strings.Contains(strings.ToLower(t.Title), strings.ToLower("("+t.Version+")")) {
			row.Title += " (" + t.Version + ")"
		}
		rows[i] = row
	}
	return rows, nil
}
