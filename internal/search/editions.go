package search

import (
	"context"
	"tuneport/internal/spotify"
)

type Edition struct {
	Track  spotify.Track
	Origin string
}

// Editions returns playable candidates, not approved matches. The caller
// must compare the metadata against the original recording.
func Editions(ctx context.Context, c Catalog, blocked spotify.Track) ([]Edition, error) {
	code := isrc(blocked.ExternalIDs.ISRC)
	if code == "" || blocked.Restrictions == nil || blocked.Restrictions.Reason != "market" {
		return nil, nil
	}
	var out []Edition
	seen := map[string]bool{blocked.ID: true}
	add := func(items []spotify.Track, origin string) {
		for _, t := range items {
			if t.ID == "" || seen[t.ID] || isrc(t.ExternalIDs.ISRC) != code || t.Playable == nil || !*t.Playable ||
				(t.Restrictions != nil && t.Restrictions.Reason != "") {
				continue
			}
			seen[t.ID] = true
			out = append(out, Edition{t, origin})
		}
	}
	if local, ok := c.(interface {
		CachedEditions(context.Context, string) ([]spotify.Track, error)
	}); ok {
		items, err := local.CachedEditions(ctx, code)
		if err != nil {
			return nil, err
		}
		add(items, "ISRC · кэш")
	}
	if len(out) > 0 {
		return out, nil
	}
	items, err := c.Search(ctx, "isrc:"+code)
	if err != nil {
		return nil, err
	}
	add(items, "ISRC · Spotify")
	return out, nil
}
