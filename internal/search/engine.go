// Package search finds and evaluates candidates. No library mutations.
package search

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"tuneport/internal/matcher"
	"tuneport/internal/spotify"
)

type Catalog interface {
	Search(context.Context, string) ([]spotify.Track, error)
	Album(context.Context, spotify.Album) ([]spotify.Track, error)
	Track(context.Context, string) (spotify.Track, error)
}
type Web interface {
	Find(context.Context, string) ([]string, error)
}

type Source struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	DurationMS int    `json:"durationMs"`
	Order      int    `json:"order"`
}

func (s Source) Recording() matcher.Recording {
	return matcher.Recording{Title: s.Title, Artist: s.Artist, Album: s.Album, DurationMS: s.DurationMS}
}
func (s Source) albumKey() string {
	if clean(s.Album) == "" {
		return ""
	}
	return strings.ToLower(lead(s.Artist) + "\n" + clean(s.Album))
}

type Candidate struct {
	Track  spotify.Track  `json:"track"`
	Origin string         `json:"origin"`
	Rating matcher.Result `json:"rating"`
}
type Result struct {
	ChartsChecked bool        `json:"chartsChecked,omitempty"`
	Pending       bool        `json:"pending,omitempty"`
	Unavailable   []Candidate `json:"unavailable,omitempty"`
	Links         []string    `json:"links,omitempty"`
	Hints         []Hint      `json:"hints,omitempty"`
	Warnings      []string    `json:"warnings,omitempty"`
	Source        Source      `json:"source"`
	Status        string      `json:"status"`
	Candidates    []Candidate `json:"candidates"`
	Google        string      `json:"google"`
	Note          string      `json:"note,omitempty"`
}

type Engine struct {
	OnTrack   func(index int, refining bool)
	Decisions map[string]Decision
	Mode      string
	Stats     Stats
	index     map[string][]spotify.Track
	indexed   map[string]bool
	stage     int
	prior     Result
	Catalogs  *Catalogs
	catalog   Catalog
	web       Web
	manual    bool
	remaining map[string]int
	seeds     map[string]spotify.Album
	albums    map[string][]spotify.Track
	WebError  error
}

func New(c Catalog, web Web, manual bool, rows []Source) *Engine {
	e := &Engine{catalog: c, web: web, manual: manual, remaining: map[string]int{}, seeds: map[string]spotify.Album{}, albums: map[string][]spotify.Track{}}
	for _, s := range rows {
		e.remaining[s.albumKey()]++
	}
	return e
}

func rank(source Source, tracks []Candidate, hints []Hint) string {
	if len(tracks) == 0 {
		return "none"
	}
	sort.SliceStable(tracks, func(i, j int) bool {
		a, b := tracks[i].Rating, tracks[j].Rating
		if (a.Status == "auto") != (b.Status == "auto") {
			return a.Status == "auto"
		}
		if a.CollaborationRemix != b.CollaborationRemix {
			return a.CollaborationRemix
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Album != b.Album {
			return a.Album > b.Album
		}
		return a.DurationDeltaMS < b.DurationDeltaMS
	})
	best := tracks[0].Rating
	if best.Status == "auto" {
		remaining := preferRelease(source, tracks, hints)
		// A release preference can move a lower-scoring candidate up.
		// Recheck unrelated contenders against the actual winner.
		best = tracks[0].Rating
		for _, other := range tracks[1:] {
			if other.Rating.Status != "auto" {
				break
			}
			if tied, eligible := remaining[other.Track.ID]; eligible {
				if !tied {
					continue
				}
			} else if best.Score-other.Rating.Score >= 0.03 {
				continue
			}
			a, b := tracks[0].Track, other.Track
			code := isrc(a.ExternalIDs.ISRC)
			if code != "" && code == isrc(b.ExternalIDs.ISRC) && a.DurationMS > 0 && b.DurationMS > 0 &&
				max(a.DurationMS, b.DurationMS)-min(a.DurationMS, b.DurationMS) <= 1000 &&
				matcher.Compare(a.Recording(), b.Recording()).Status == "auto" {
				continue
			}
			return "review"
		}
	}
	return best.Status
}

func (r *Result) rank() {
	for _, blocked := range r.Unavailable {
		code := isrc(blocked.Track.ExternalIDs.ISRC)
		d := blocked.Track.DurationMS
		if code == "" || d <= 0 {
			continue
		}
		for i := range r.Candidates {
			c := &r.Candidates[i]
			other := c.Track.DurationMS
			if c.Rating.Status == "auto" && other > 0 && max(d, other)-min(d, other) > matcher.DurationToleranceMS && isrc(c.Track.ExternalIDs.ISRC) == code {
				c.Rating.Status = "review"
				c.Rating.Reasons = append(c.Rating.Reasons, "Издания с одним ISRC отличаются больше чем на 5 с")
			}
		}
	}
	r.Status = rank(r.Source, r.Candidates, r.Hints)
}

func (e *Engine) Find(ctx context.Context, s Source) (Result, error) {
	source := s.Recording()
	out := Result{Source: s, Status: "none", Google: GoogleLink(source)}
	if clean(s.Title) == "" || clean(s.Artist) == "" {
		out.Note = "Нет названия или артиста"
		return out, nil
	}
	seen := map[string]bool{}
	decision := e.Decisions[s.ID]
	if e.stage == 2 {
		out = e.prior
		out.Candidates = append([]Candidate(nil), out.Candidates...)
		out.Unavailable = append([]Candidate(nil), out.Unavailable...)
		out.Pending = false
		out.Note = ""
		for _, c := range out.Candidates {
			seen[c.Track.ID] = true
		}
		for _, c := range out.Unavailable {
			seen[c.Track.ID] = true
		}
	}
	add := func(items []spotify.Track, origin string) {
		e.indexTracks(items)
		for _, t := range items {
			if t.ID == "" || seen[t.ID] || decision.Rejected[t.ID] {
				continue
			}
			seen[t.ID] = true
			c := Candidate{t, origin, matcher.Compare(source, t.Recording())}
			if (t.Playable != nil && !*t.Playable) || (t.Restrictions != nil && t.Restrictions.Reason != "") {
				if origin == "web" || origin == "manual" || c.Rating.Status == "auto" {
					out.Unavailable = append(out.Unavailable, c)
				}
				continue
			}
			out.Candidates = append(out.Candidates, c)
		}
		out.rank()
	}
	key := s.albumKey()
	if e.stage != 2 {
		e.remaining[key]--
	}
	if e.stage != 2 && decision.Accepted != "" {
		e.Stats.Decisions++
		var t spotify.Track
		var err error
		for _, item := range e.index[titleKey(s.Title)] {
			if item.ID == decision.Accepted {
				t = item
				break
			}
		}
		if t.ID == "" {
			t, err = e.catalog.Track(ctx, decision.Accepted)
		}
		if err != nil && !errors.Is(err, spotify.ErrNotFound) {
			return out, err
		}
		if err == nil {
			add([]spotify.Track{t}, "manual")
			if len(out.Candidates) > 0 {
				out.Note = "Сохранённый выбор"
				if e.manual || out.Status != "auto" || t.Playable == nil || t.ID != decision.Accepted {
					out.Status = "review"
				}
				return out, nil
			}
		}
	}
	if e.index != nil {
		bucket := e.index[titleKey(s.Title)]
		for _, t := range bucket {
			if seen[t.ID] || decision.Rejected[t.ID] || t.Playable == nil || !*t.Playable || t.Restrictions != nil && t.Restrictions.Reason != "" {
				continue
			}
			r := matcher.Compare(source, t.Recording())
			if r.Status == "auto" && r.Title == 1 && r.Artist >= 0.95 &&
				(clean(s.Album) != "" && strings.EqualFold(clean(s.Album), clean(t.Album.Name)) || clean(s.Album) == "" && s.DurationMS > 0 && t.DurationMS > 0 && r.DurationDeltaMS <= 1000) {
				// Exact album is a cache-hit condition, not a reason to hide contenders.
				add(bucket, "index")
				break
			}
		}
	}
	if seed, ok := e.seeds[key]; ok && e.stage != 2 && out.Status != "auto" {
		items, loaded := e.albums[seed.ID]
		if !loaded {
			var err error
			e.Stats.Albums++
			items, err = e.catalog.Album(ctx, seed)
			if err != nil && !errors.Is(err, spotify.ErrNotFound) {
				return out, err
			}
			e.albums[seed.ID] = items
		}
		add(items, "album")
	}
	queries := SpotifyQueries(source)
	for i, q := range queries {
		if out.Status == "auto" {
			break
		}
		if e.stage == 1 && i > 0 {
			break
		}
		if e.stage == 2 {
			if i == 0 {
				continue
			}
			if e.Mode != "full" && !worthRetry(s, out, i) {
				e.Stats.Skipped++
				continue
			}
		}
		if i == 0 {
			e.Stats.Primary++
		} else {
			e.Stats.Retries++
		}
		tracks, err := e.catalog.Search(ctx, q)
		if err != nil {
			return out, err
		}
		add(tracks, "spotify")
	}
	if e.stage == 1 && out.Status != "auto" && e.Mode != "economy" {
		out.Pending = true
		return out, nil
	}
	if e.stage != 1 && out.Status != "auto" && e.Catalogs != nil {
		out.Hints, out.Warnings = e.Catalogs.Lookup(ctx, source)
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		// A corroborated recording may already be in the shortlist.
		out.rank()
		used := map[string]bool{}
		for _, q := range queries {
			used[strings.ToLower(q)] = true
		}
		for _, c := range out.Candidates {
			used["isrc:"+strings.ToLower(isrc(c.Track.ExternalIDs.ISRC))] = true
		}
		attempts := 0
		for _, h := range out.Hints {
			if attempts == 0 && out.Status == "auto" {
				break
			}
			q := SpotifyQueries(h.Recording)[0]
			if h.ISRC != "" {
				q = "isrc:" + h.ISRC
			} else {
				q = strings.ToLower(q)
				if used[q] && clean(h.Recording.Album) != "" {
					q = fmt.Sprintf(`track:"%s" album:"%s" artist:"%s"`, clean(h.Recording.Title), clean(h.Recording.Album), clean(h.Recording.Artist))
				}
			}
			key := strings.ToLower(q)
			if used[key] {
				continue
			}
			used[key] = true
			items, err := e.catalog.Search(ctx, q)
			if err != nil {
				return out, err
			}
			if h.ISRC != "" {
				verified := []spotify.Track{}
				for _, t := range items {
					if isrc(t.ExternalIDs.ISRC) == h.ISRC {
						verified = append(verified, t)
					}
				}
				items = verified
			}
			add(items, h.Provider+" → Spotify")
			attempts++
			if attempts >= 2 {
				break
			}
		}
	}
	if e.stage != 1 && out.Status != "auto" && e.web != nil && e.WebError == nil {
		lookups := 0
		for _, q := range GoogleQueries(source) {
			ids, err := e.web.Find(ctx, q)
			if err != nil {
				if ctx.Err() != nil {
					return out, ctx.Err()
				}
				e.WebError = err
				break
			}
			for _, id := range ids {
				if seen[id] {
					continue
				}
				t, err := e.catalog.Track(ctx, id)
				if err != nil && !errors.Is(err, spotify.ErrNotFound) {
					return out, err
				}
				if err == nil {
					add([]spotify.Track{t}, "web")
				}
				seen[id] = true
				lookups++
				if lookups == 3 {
					break
				}
			}
			if out.Status == "auto" || lookups >= 3 {
				break
			}
		}
	}
	if e.stage != 1 && out.Status != "auto" {
		tried := map[string]bool{}
		for _, blocked := range out.Unavailable {
			t := blocked.Track
			code := isrc(t.ExternalIDs.ISRC)
			if code == "" || tried[code] || t.Restrictions == nil || t.Restrictions.Reason != "market" {
				continue
			}
			tried[code] = true
			editions, err := Editions(ctx, e.catalog, t)
			if err != nil {
				return out, err
			}
			for _, edition := range editions {
				alt := edition.Track
				if seen[alt.ID] {
					continue
				}
				add([]spotify.Track{alt}, edition.Origin)
			}
			if len(tried) >= 2 {
				break
			}
		}
	}
	if out.Status == "auto" {
		if out.Candidates[0].Origin == "index" {
			e.Stats.IndexHits++
		}
		if out.Candidates[0].Origin == "album" {
			e.Stats.AlbumHits++
		}
		t := out.Candidates[0].Track
		if key != "" && e.remaining[key] >= 2 && t.Album.ID != "" && strings.EqualFold(clean(s.Album), clean(t.Album.Name)) {
			e.seeds[key] = t.Album
		}
		if e.manual {
			out.Status = "review"
			out.Note = "Ручное подтверждение"
		}
	} else if len(out.Candidates) > 0 && out.Candidates[0].Rating.Status == "auto" {
		out.Note = "Несколько близких совпадений"
	}
	if len(out.Candidates) > 5 {
		out.Candidates = out.Candidates[:5]
	}
	return out, nil
}

func (r Result) Summary() string {
	return fmt.Sprintf("%s · %s — %s", r.Status, r.Source.Artist, r.Source.Title)
}

// Rescore only the saved shortlist. This measures ranking, not discovery.
func (r *Result) Rescore() {
	for i := range r.Candidates {
		c := &r.Candidates[i]
		c.Rating = matcher.Compare(r.Source.Recording(), c.Track.Recording())
	}
	r.rank()
	r.Note = ""
	if r.Status == "review" && r.Candidates[0].Rating.Status == "auto" {
		r.Note = "Несколько близких совпадений"
	}
}
