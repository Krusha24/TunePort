package search

import (
	"net/url"
	"regexp"
	"strings"

	"tuneport/internal/matcher"
)

func clean(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, `"`, " ")), " ")
}

func GoogleQueries(t matcher.Recording) []string {
	artist, title := clean(t.Artist), clean(t.Title)
	return []string{artist + " " + title + " spotify", artist + " " + title + " site:open.spotify.com/track", `"` + artist + `" "` + title + `" spotify`}
}

func GoogleLink(t matcher.Recording) string {
	return "https://www.google.com/search?q=" + url.QueryEscape(GoogleQueries(t)[0])
}

var collaborators = regexp.MustCompile(`(?i),|\s+&\s+|\b(?:feat|ft)\b\.?`)

func lead(s string) string { return strings.TrimSpace(collaborators.Split(s, 2)[0]) }

func SpotifyQueries(t matcher.Recording) []string {
	title, artist := clean(t.Title), clean(t.Artist)
	primary := lead(artist)
	queries := []string{title + " " + artist, `track:"` + title + `" artist:"` + primary + `"`}
	alt := matcher.ArtistAlias(primary)
	if alt == "" {
		alt = matcher.LatinArtist(primary)
	}
	if alt != "" && !strings.EqualFold(alt, primary) {
		queries = append(queries, title+" "+alt)
	}
	return queries
}

var pathID = regexp.MustCompile(`^/(?:intl-[a-zA-Z-]+/)?track/([a-zA-Z0-9]{22})/?$`)

func TrackID(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || u.Host != "open.spotify.com" || u.User != nil {
		return ""
	}
	match := pathID.FindStringSubmatch(u.Path)
	if match == nil {
		return ""
	}
	return match[1]
}
