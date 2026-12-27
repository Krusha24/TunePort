package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"tuneport/internal/spotify"
)

type Stats struct {
	Primary, Retries, Skipped, Albums, IndexHits, AlbumHits, Decisions int
}

func (s Stats) String() string {
	return fmt.Sprintf("Основные: %d · уточнения: %d · пропущено уточнений: %d · загрузки альбомов: %d · найдено через альбомы: %d · индекс: %d · решения: %d", s.Primary, s.Retries, s.Skipped, s.Albums, s.AlbumHits, s.IndexHits, s.Decisions)
}

type Decision struct {
	Accepted string
	Rejected map[string]bool
}

// ImportDecisions merges explicit ID pairs in the labels.json format. An
// override rejects the original ID, not every other release of the song.
func ImportDecisions(data []byte, decisions map[string]Decision) error {
	var labels []struct{ ID, Original, Expected string }
	if err := json.Unmarshal(data, &labels); err != nil {
		return err
	}
	for i, l := range labels {
		for _, id := range []string{l.Original, l.Expected} {
			if id != "" && TrackID("https://open.spotify.com/track/"+id) != id {
				return fmt.Errorf("неверный Spotify ID: строка %d", i+1)
			}
		}
		if l.ID == "" {
			return errors.New("нет ID источника")
		}
		if l.Expected == "" && l.Original == "" {
			continue
		}
		d := decisions[l.ID]
		if d.Rejected == nil {
			d.Rejected = map[string]bool{}
		}
		if l.Original != "" && l.Original != l.Expected {
			d.Rejected[l.Original] = true
			if d.Accepted == l.Original {
				d.Accepted = ""
			}
		}
		if l.Expected != "" {
			d.Accepted = l.Expected
			delete(d.Rejected, l.Expected)
		}
		decisions[l.ID] = d
	}
	return nil
}

func titleKey(title string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

func (e *Engine) indexTracks(items []spotify.Track) {
	if e.index == nil {
		return
	}
	for _, t := range items {
		if t.ID == "" || e.indexed[t.ID] || t.Playable == nil && t.Restrictions == nil {
			continue
		}
		e.indexed[t.ID] = true
		key := titleKey(t.Name)
		e.index[key] = append(e.index[key], t)
	}
}

func worthRetry(s Source, r Result, i int) bool {
	// A filtered query helps separate collaborators and names that Spotify
	// interpreted as title/version tokens. A translated name is a new query.
	if i > 1 {
		for _, c := range r.Candidates {
			if c.Rating.Artist >= 0.95 && c.Rating.Title == 1 {
				return false
			}
		}
		return true
	}
	if len(r.Candidates) == 0 || lead(s.Artist) != strings.TrimSpace(s.Artist) {
		return true
	}
	artist := titleKey(s.Artist)
	for _, c := range r.Candidates {
		if artist != "" && strings.Contains(" "+titleKey(c.Track.Name)+" ", " "+artist+" ") {
			return true
		}
	}
	return false
}

// Batch emits snapshots using original positions, even for duplicate IDs.
// A pending snapshot contains the entire first pass for later refinement.
func (e *Engine) Batch(ctx context.Context, sources []Source, rows []Result, save func(int, Result) error) error {
	if len(rows) != len(sources) {
		return errors.New("неверный размер контрольной точки")
	}
	e.index = map[string][]spotify.Track{}
	e.indexed = map[string]bool{}
	if cache, ok := e.catalog.(interface {
		VisitSearches(context.Context, func([]spotify.Track)) error
	}); ok {
		if err := cache.VisitSearches(ctx, e.indexTracks); err != nil {
			return err
		}
	}
	groups := map[string][]int{}
	var order []int
	for i, s := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := s.albumKey()
		if key != "" {
			groups[key] = append(groups[key], i)
		}
		r := rows[i]
		if r.Status != "" {
			e.remaining[key]--
			for _, c := range r.Candidates {
				e.indexTracks([]spotify.Track{c.Track})
			}
			for _, c := range r.Unavailable {
				e.indexTracks([]spotify.Track{c.Track})
			}
			if key != "" && len(r.Candidates) > 0 && (r.Status == "auto" || r.Note == "Ручное подтверждение") {
				a := r.Candidates[0].Track.Album
				if a.ID != "" && strings.EqualFold(clean(a.Name), clean(s.Album)) {
					e.seeds[key] = a
				}
			}
		}
	}
	for key := range e.seeds {
		// A resumed album with only one untouched track cannot save a
		// request. Its track search may also find other releases.
		if e.remaining[key] < 2 {
			delete(e.seeds, key)
		}
	}
	for i, s := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		g := groups[s.albumKey()]
		if len(g) >= 3 && g[0] == i {
			order = append(order, g...)
		}
	}
	for i, s := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(groups[s.albumKey()]) < 3 {
			order = append(order, i)
		}
	}
	// Reuse exact candidates before any further network calls.
	for stage := 1; stage <= 2; stage++ {
		e.stage = stage
		resolved := make(map[Source]int)
		for _, i := range order {
			if stage == 1 && rows[i].Status != "" || stage == 2 && !rows[i].Pending {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			e.prior = rows[i]
			if e.OnTrack != nil {
				e.OnTrack(i, stage == 2)
			}
			key := sources[i]
			key.Order = 0
			var r Result
			if first, ok := resolved[key]; ok {
				r = rows[first]
				r.Source = sources[i]
				r.Candidates = append([]Candidate(nil), r.Candidates...)
				if stage == 1 {
					e.remaining[key.albumKey()]--
				}
			} else {
				var err error
				r, err = e.Find(ctx, sources[i])
				if err != nil {
					return err
				}
				resolved[key] = i
			}
			rows[i] = r
			if save != nil {
				if err := save(i, r); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// SortedResults preserves input order while omitting untouched positions.
func SortedResults(rows []Result) []Result {
	out := make([]Result, 0, len(rows))
	for _, r := range rows {
		if r.Status != "" {
			out = append(out, r)
		}
	}
	return out
}
