package search

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"tuneport/internal/matcher"
	"tuneport/internal/spotify"
	"tuneport/internal/storage"
)

var artistLink = regexp.MustCompile(`href="(?:\.\.|/spotify)/artist/([a-zA-Z0-9]{22})(?:_songs)?\.html">([^<]+)</a>`)
var songLink = regexp.MustCompile(`href="(?:\.\./track/|https://open\.spotify\.com/track/)([a-zA-Z0-9]{22})(?:\.html)?"[^>]*>([^<]+)</a>`)

func chartName(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func chartNames(artist string) []string {
	var names []string
	seen := map[string]bool{}
	for _, name := range []string{artist, lead(artist)} {
		for _, spelling := range []string{name, matcher.LatinArtist(name), matcher.ArtistAlias(name)} {
			key := chartName(spelling)
			if key != "" && !seen[key] {
				seen[key] = true
				names = append(names, key)
			}
		}
	}
	return names
}

// Start with worldwide charts. Only request regional indexes for writing
// systems present in this batch; never send a playlist or a search string.
func chartPages(src []Source) []string {
	pages := []string{"country/global_daily_totals", "artists"}
	regions := []struct {
		script  *unicode.RangeTable
		markets []string
	}{
		{unicode.Cyrillic, []string{"ru", "ua", "kz", "by"}},
		{unicode.Hangul, []string{"kr"}},
		{unicode.Hiragana, []string{"jp"}},
		{unicode.Katakana, []string{"jp"}},
		{unicode.Han, []string{"tw", "jp"}},
		{unicode.Devanagari, []string{"in"}},
		{unicode.Thai, []string{"th"}},
		{unicode.Arabic, []string{"eg", "sa"}},
	}
	seen := map[string]bool{}
	for _, region := range regions {
		for _, s := range src {
			if strings.IndexFunc(s.Artist+" "+s.Title, func(r rune) bool { return unicode.Is(region.script, r) }) < 0 {
				continue
			}
			for _, market := range region.markets {
				if !seen[market] {
					pages = append(pages, "country/"+market+"_daily_totals")
					seen[market] = true
				}
			}
			break
		}
	}
	return pages
}

type charts struct {
	db     *storage.Cache
	client http.Client
	next   time.Time
}

func (c *charts) get(ctx context.Context, path string) (string, error) {
	url := "https://kworb.net/spotify/" + path + ".html"
	b, err := c.db.GetContext(ctx, url)
	if err != nil || b != nil {
		return string(b), err
	}
	if delay := time.Until(c.next); delay > 0 {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(delay):
		}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "TunePort/0.5.3 (public chart metadata)")
	c.next = time.Now().Add(time.Second)
	res, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return "", c.db.SetContext(ctx, url, []byte{}, time.Now().Add(24*time.Hour))
	}
	if res.StatusCode != 200 {
		return "", fmt.Errorf("%s: HTTP %d", path, res.StatusCode)
	}
	b, err = io.ReadAll(io.LimitReader(res.Body, 12<<20))
	if err != nil {
		return "", err
	}
	if !strings.Contains(string(b), "</table>") {
		return "", fmt.Errorf("invalid chart %s", path)
	}
	return string(b), c.db.SetContext(ctx, url, b, time.Now().Add(24*time.Hour))
}

// FillFromCharts keeps source order, duplicates and earlier decisions. Return
// a new slice only on success so cancelling cannot change the active review.
func (catalogs *Catalogs) FillFromCharts(ctx context.Context, input []Result, progress func(int, int)) ([]Result, error) {
	var src []Source
	var positions []int
	for i, r := range input {
		if r.Pending || r.ChartsChecked || len(r.Candidates) != 0 || len(r.Unavailable) != 0 {
			continue
		}
		src = append(src, r.Source)
		positions = append(positions, i)
	}
	found, err := catalogs.ChartSearch(ctx, src, progress)
	if err != nil {
		return nil, err
	}
	rows := append([]Result(nil), input...)
	for j, i := range positions {
		r := &rows[i]
		r.ChartsChecked = true
		r.Note = "В чартах нет вариантов. Можно вставить ссылку вручную."
		if len(found[j].Candidates) > 0 {
			r.Status = "review"
			r.Candidates = found[j].Candidates
			r.Note = found[j].Note
		}
	}
	return rows, nil
}

func (catalogs *Catalogs) ChartSearch(ctx context.Context, src []Source, progress func(int, int)) ([]Result, error) {
	if len(src) == 0 {
		return nil, nil
	}
	client := *catalogs.http
	client.Timeout = 25 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := charts{db: catalogs.db, client: client}
	wanted := map[string]bool{}
	for _, s := range src {
		for _, name := range chartNames(s.Artist) {
			wanted[name] = true
		}
	}
	artists := map[string]string{}
	pages := chartPages(src)
	hasIndex := false
	for i, path := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(i, 0)
		}
		page, err := c.get(ctx, path)
		if err != nil {
			return nil, err
		}
		for _, m := range artistLink.FindAllStringSubmatch(page, -1) {
			hasIndex = true
			name := html.UnescapeString(m[2])
			if wanted[chartName(name)] {
				artists[m[1]] = name
			}
		}
	}
	if !hasIndex {
		// A site-wide failure should be retryable, unlike an absent artist page.
		for _, path := range pages {
			if err := c.db.SetContext(ctx, "https://kworb.net/spotify/"+path+".html", []byte{}, time.Now()); err != nil {
				return nil, err
			}
		}
		return nil, fmt.Errorf("нет доступных индексов Kworb")
	}
	var ids []string
	for id := range artists {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	byArtist := map[string][]spotify.Track{}
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(i, len(ids))
		}
		page, err := c.get(ctx, "artist/"+id)
		if err != nil {
			return nil, err
		}
		if strings.Contains(page, id+"_songs.html") {
			more, err := c.get(ctx, "artist/"+id+"_songs")
			if err != nil {
				return nil, err
			}
			page += "\n" + more
		}
		for _, m := range songLink.FindAllStringSubmatch(page, -1) {
			key := chartName(artists[id])
			byArtist[key] = append(byArtist[key], spotify.Track{ID: m[1], Name: html.UnescapeString(m[2]), Artists: []spotify.Artist{{Name: artists[id]}}})
		}
	}
	rows := make([]Result, len(src))
	for i, s := range src {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var tracks []spotify.Track
		for _, key := range chartNames(s.Artist) {
			tracks = append(tracks, byArtist[key]...)
		}
		rows[i] = ChartMatch(s, tracks)
	}
	return rows, nil
}

// Artist charts include guest appearances; neither album nor duration is
// verified, so never select a recording automatically.
func ChartMatch(s Source, tracks []spotify.Track) Result {
	row := Result{Source: s, Status: "none"}
	seen := map[string]bool{}
	for _, t := range tracks {
		if seen[t.ID] {
			continue
		}
		r := matcher.Compare(s.Recording(), t.Recording())
		if r.Title < 0.95 || r.Artist < 0.95 || r.EditionPenalty > 0 {
			continue
		}
		r.Status = "review"
		row.Status = "review"
		seen[t.ID] = true
		row.Note = "Kworb · Проверьте исполнителей и версию в Spotify"
		row.Candidates = append(row.Candidates, Candidate{Track: t, Rating: r, Origin: "Kworb"})
	}
	sort.SliceStable(row.Candidates, func(i, j int) bool { return row.Candidates[i].Rating.Score > row.Candidates[j].Rating.Score })
	return row
}
