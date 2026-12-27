package search

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"tuneport/internal/matcher"
	"tuneport/internal/spotify"
)

const listenURL = "https://labs.api.listenbrainz.org/spotify-id-from-metadata/json"

type listenQuery struct {
	Artist string `json:"artist_name"`
	Album  string `json:"release_name"`
	Title  string `json:"track_name"`
}

func (q listenQuery) key() string {
	b, _ := json.Marshal(q)
	return fmt.Sprintf("%s#%x", listenURL, sha256.Sum256(b))
}

func (c *Catalogs) listenBatch(ctx context.Context, batch []listenQuery) (map[listenQuery][]string, error) {
	body, err := json.Marshal(batch)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, listenURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "TunePort/0.5.2 (Windows; track metadata)")
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ListenBrainz: HTTP %d", resp.StatusCode)
	}
	var rows []struct {
		listenQuery
		IDs json.RawMessage `json:"spotify_track_ids"`
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	invalid := errors.New("ListenBrainz вернул неполный или некорректный ответ")
	if json.Unmarshal(b, &rows) != nil || len(rows) != len(batch) {
		return nil, invalid
	}
	// The metadata in the reply is echoed input, not Spotify metadata.
	// Match that echo explicitly instead of assuming a response order.
	needs := map[listenQuery]bool{}
	for _, q := range batch {
		needs[q] = true
	}
	out := map[listenQuery][]string{}
	for _, r := range rows {
		var ids []string
		if !needs[r.listenQuery] || json.Unmarshal(r.IDs, &ids) != nil || ids == nil {
			return nil, invalid
		}
		delete(needs, r.listenQuery)
		out[r.listenQuery] = ids
	}
	return out, nil
}

// ListenBrainz returns unverified links only. Retain each input position,
// including duplicates and misses, and never infer an automatic selection.
func (c *Catalogs) ListenBrainz(ctx context.Context, src []Source, progress func(int, int)) ([]Result, error) {
	queries := make([]listenQuery, len(src))
	found := map[listenQuery][]string{}
	var pending []listenQuery
	for i, s := range src {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q := listenQuery{clean(s.Artist), clean(s.Album), clean(s.Title)}
		queries[i] = q
		if q.Artist == "" || q.Title == "" {
			continue
		}
		if _, ok := found[q]; ok {
			continue
		}
		b, err := c.db.GetContext(ctx, q.key())
		if err != nil {
			return nil, err
		}
		var ids []string
		if b == nil || json.Unmarshal(b, &ids) != nil {
			pending = append(pending, q)
		}
		found[q] = ids
	}
	total := len(found)
	var next time.Time
	for len(pending) > 0 {
		if progress != nil {
			progress(total-len(pending), total)
		}
		if wait := time.Until(next); wait > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		batch := pending[:min(len(pending), 25)]
		next = time.Now().Add(1100 * time.Millisecond)
		result, err := c.listenBatch(ctx, batch)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, fmt.Errorf("Поиск без входа остановлен: %w. Повторите поиск — готовые ответы сохранены на 24 часа", err)
		}
		for q, ids := range result {
			b, _ := json.Marshal(ids)
			if err := c.db.SetContext(ctx, q.key(), b, time.Now().Add(24*time.Hour)); err != nil {
				return nil, err
			}
			found[q] = ids
		}
		pending = pending[len(batch):]
	}
	rows := make([]Result, len(src))
	for i, q := range queries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := Result{Source: src[i], Status: "none", Note: "Нет ссылок в ListenBrainz. Можно вставить ссылку вручную."}
		seen := map[string]bool{}
		for _, id := range found[q] {
			if id == "" || seen[id] || TrackID("https://open.spotify.com/track/"+id) != id {
				continue
			}
			seen[id] = true
			r.Status = "review"
			r.Note = "ListenBrainz · Проверьте запись в Spotify перед выбором"
			r.Candidates = append(r.Candidates, Candidate{Track: spotify.Track{ID: id}, Origin: "ListenBrainz", Rating: matcher.Result{Status: "review", Reasons: []string{r.Note}}})
		}
		rows[i] = r
	}
	return rows, ctx.Err()
}
