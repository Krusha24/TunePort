package search

import (
	"strings"
	"time"

	"tuneport/internal/matcher"
)

// Spotify supplies day, month or year precision. Compare ranges rather than
// assuming an unknown day was the first day of the month.
func releaseRange(date string) (string, string) {
	for _, layout := range []string{"2006-01-02", "2006-01", "2006"} {
		if len(date) != len(layout) {
			continue
		}
		d, err := time.Parse(layout, date)
		if err != nil || d.Year() == 0 {
			break
		}
		end := d
		switch len(date) {
		case 4:
			end = d.AddDate(1, 0, -1)
		case 7:
			end = d.AddDate(0, 1, -1)
		}
		return d.Format(time.DateOnly), end.Format(time.DateOnly)
	}
	return "", ""
}

// Only compare releases already eligible for auto selection. The returned
// map distinguishes unresolved ties (true) from ruled-out editions (false).
// Other contenders still pass through rank's normal ambiguity checks.
func preferRelease(s Source, tracks []Candidate, hints []Hint) map[string]bool {
	if len(tracks) < 2 || s.DurationMS <= 0 {
		return nil
	}
	same := func(a, b string) bool { return clean(a) != "" && strings.EqualFold(clean(a), clean(b)) }
	var pool []int
	for i, c := range tracks {
		t := c.Track
		if c.Rating.Status == "auto" && t.DurationMS > 0 && c.Rating.DurationDeltaMS <= 50 &&
			same(s.Title, t.Name) && matcher.SameCredits(clean(s.Artist), clean(t.Recording().Artist)) && clean(t.Album.Name) != "" {
			pool = append(pool, i)
		}
	}
	if len(pool) < 2 || pool[0] != 0 {
		return nil
	}
	ties := make(map[string]bool, len(pool))
	for _, i := range pool {
		ties[tracks[i].Track.ID] = false
	}
	prefer := func(matches func(Candidate) bool) {
		var next []int
		for _, i := range pool {
			if matches(tracks[i]) {
				next = append(next, i)
			}
		}
		if len(next) > 0 {
			pool = next
		}
	}
	prefer(func(c Candidate) bool { return same(s.Album, c.Track.Album.Name) })
	codes := map[string]bool{}
	for _, h := range hints {
		if code := isrc(h.ISRC); code != "" {
			codes[code] = true
		}
	}
	prefer(func(c Candidate) bool { return codes[isrc(c.Track.ExternalIDs.ISRC)] })
	delta := tracks[pool[0]].Rating.DurationDeltaMS
	for _, i := range pool {
		delta = min(delta, tracks[i].Rating.DurationDeltaMS)
	}
	prefer(func(c Candidate) bool { return c.Rating.DurationDeltaMS == delta })
	if len(pool) > 1 {
		earliestEnd := ""
		for _, i := range pool {
			_, end := releaseRange(tracks[i].Track.Album.ReleaseDate)
			if end != "" && (earliestEnd == "" || end < earliestEnd) {
				earliestEnd = end
			}
		}
		prefer(func(c Candidate) bool {
			start, _ := releaseRange(c.Track.Album.ReleaseDate)
			return start <= earliestEnd
		})
	}
	for _, i := range pool {
		ties[tracks[i].Track.ID] = true
	}
	winner := pool[0]
	chosen := tracks[winner]
	copy(tracks[1:winner+1], tracks[:winner])
	tracks[0] = chosen
	return ties
}
