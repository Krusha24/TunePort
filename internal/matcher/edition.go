package matcher

import (
	"regexp"
	"strings"
)

var (
	albumEdition  = regexp.MustCompile(`^(?:instrumentals?|instrumental version|инструментал|караоке|karaoke|acoustic|acoustic version|sped up|slowed|slowed reverb|nightcore|live|demo|remixes|ремиксы)$`)
	speedModifier = regexp.MustCompile(`\b(?:super|ultra|extra|slightly|very|extreme)\b`)
	groups        = regexp.MustCompile(`[\[({][^\])}]*[\])}]`)
	credits       = regexp.MustCompile(`(?i)\b(?:prod\.?\s*by|feat|ft)\b.*$`)
	noise         = regexp.MustCompile(`(?i)\b(?:(?:original|album)\s+version|explicit|clean|bonus\s+track)\b|из т/с`)
	bare          = regexp.MustCompile(`(?i)\s+(?:spe(?:e)?d\s*up|slowed|nightcore|remix|instrumental|karaoke|acoustic|live|cover|8d|bass\s*boost|reverb)$`)
	versions      = map[string]*regexp.Regexp{
		"language":     regexp.MustCompile(`^(?:russian|english|japanese|korean|spanish|chinese) (?:ver|version)$`),
		"soundtrack":   regexp.MustCompile(`^из (?:сериала|фильма|т с|к ф) .+`),
		"spedup":       regexp.MustCompile(`spe(?:e)?d\s*up|\bsped\b|ускорен|спидап`),
		"slowed":       regexp.MustCompile(`\bslowed\b|\bslow\s*down\b|super\s*slowed|замедл`),
		"reverb":       regexp.MustCompile(`reverb|реверб`),
		"nightcore":    regexp.MustCompile(`nightcore|найткор`),
		"8d":           regexp.MustCompile(`\b8d\b`),
		"bassboost":    regexp.MustCompile(`bass\s*boost`),
		"remix":        regexp.MustCompile(`remix|ремикс`),
		"live":         regexp.MustCompile(`\blive\b|концерт|живой`),
		"cover":        regexp.MustCompile(`\bcover\b|кавер`),
		"instrumental": regexp.MustCompile(`instrumental|инструментал`),
		"karaoke":      regexp.MustCompile(`karaoke|караоке`),
		"acoustic":     regexp.MustCompile(`acoustic|акустик`),
		"demo":         regexp.MustCompile(`\bdemo\b|демо`),
		"remaster":     regexp.MustCompile(`remaster|ремастер`),
		"acapella":     regexp.MustCompile(`a\s*cap+ella|акапелл`),
	}
)

type edition struct {
	title, album string
	tags         set
	details      map[string]string
}

func parse(r Recording) edition {
	e := edition{tags: set{}, details: map[string]string{}}
	e.title = e.base(r.Title)
	e.album = e.base(r.Album)
	if albumEdition.MatchString(e.album) {
		e.annotate(e.album)
	}
	return e
}

func (e edition) annotate(part string) bool {
	found := false
	part = normalize(part)
	for tag, rx := range versions {
		if rx.MatchString(part) {
			e.tags[tag] = true
			if e.details[tag] == "" {
				e.details[tag] = part
			}
			found = true
		}
	}
	return found
}

// Only inspect bracketed groups or suffixes: "Slow Down" can be a song title.
func (e edition) base(text string) string {
	text = groups.ReplaceAllStringFunc(text, func(group string) string {
		if e.annotate(group) || credits.MatchString(group) || noise.MatchString(group) {
			return " "
		}
		return group
	})
	text = strings.TrimSpace(credits.ReplaceAllString(text, ""))
	for {
		if i := strings.LastIndexAny(text, "-–—"); i > 0 && e.annotate(text[i:]) {
			text = strings.TrimSpace(text[:i])
			continue
		}
		if loc := bare.FindStringIndex(text); loc != nil {
			e.annotate(text[loc[0]:])
			text = strings.TrimSpace(text[:loc[0]])
			continue
		}
		break
	}
	return normalize(text)
}

func penalty(source, candidate set) float64 {
	total := 0
	for tag := range candidate {
		if !source[tag] {
			if tag == "remaster" {
				total += 3
			} else {
				total += 20
			}
		}
	}
	for tag := range source {
		if !candidate[tag] {
			if tag == "remaster" {
				total += 3
			} else {
				total += 15
			}
		}
	}
	return float64(min(total, 45)) / 100
}
