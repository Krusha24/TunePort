package main

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"regexp"
	"sync/atomic"
	"time"

	"tuneport/internal/storage"
)

// Only fixed-size thumbnails on Yandex's artwork CDN are accepted, including
// for collections imported from arbitrary JSON files.
var artworkPath = regexp.MustCompile(`^/covers/(get-[\w-]+/[\w-]+/[\w-][\w.-]*)$`)

type coverServer struct {
	db     *storage.Cache
	client *http.Client
	slots  chan struct{}
	writes atomic.Uint64
}

func newCoverServer(db *storage.Cache) *coverServer {
	return &coverServer{
		db: db, slots: make(chan struct{}, 6),
		client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

func (s *coverServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m := artworkPath.FindStringSubmatch(r.URL.Path)
	if r.Method != "GET" || m == nil || len(r.URL.Path) > 512 {
		http.NotFound(w, r)
		return
	}
	key := "cover:img:" + m[1]
	epoch := s.db.CoverEpoch()
	data, _ := s.db.Get(key)
	if len(data) == 0 {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		case <-r.Context().Done():
			return
		}
		if data, _ = s.db.Get(key); len(data) == 0 {
			data = s.fetch(r, m[1])
			if len(data) == 0 {
				http.NotFound(w, r)
				return
			}
			_ = s.db.StoreCover(epoch, key, data, time.Now().Add(7*24*time.Hour))
			if s.writes.Add(1)%128 == 1 {
				_ = s.db.TrimCovers()
			}
		}
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Write(data)
}

func (s *coverServer) fetch(r *http.Request, path string) []byte {
	req, err := http.NewRequestWithContext(r.Context(), "GET", "https://avatars.yandex.net/"+path+"/100x100", nil)
	if err != nil {
		return nil
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	const limit = 96 << 10
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) > limit {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width > 100 || cfg.Height > 100 {
		return nil
	}
	return b
}
