// Package matcher compares recordings independently of the catalog provider.
package matcher

import (
	"math"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type Recording struct {
	Title, Artist, Album string
	DurationMS           int
}

type Result struct {
	// Ranking hint only. Never overrides an edition conflict or a manual choice.
	CollaborationRemix          bool `json:"CollaborationRemix,omitempty"`
	Alias                       bool `json:"Alias,omitempty"`
	Score, Title, Artist, Album float64
	EditionPenalty              float64
	DurationDeltaMS             int
	Status                      string
	Reasons                     []string
}

const (
	AutoThreshold       = 0.87
	ReviewThreshold     = 0.55
	DurationToleranceMS = 5000
)

func normalize(text string) string {
	var out strings.Builder
	space := false
	for _, r := range strings.ToLower(norm.NFC.String(text)) {
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space {
				out.WriteByte(' ')
			}
			out.WriteRune(r)
			space = false
		} else {
			space = out.Len() > 0
		}
	}
	return out.String()
}

type set map[string]bool

func bigrams(text string) set {
	letters := []rune(strings.ReplaceAll(text, " ", ""))
	if len(letters) == 1 {
		return set{text: true}
	}
	out := set{}
	for i := 1; i < len(letters); i++ {
		out[string(letters[i-1:i+1])] = true
	}
	return out
}

func words(text string) set {
	out := set{}
	for _, word := range strings.Fields(text) {
		out[word] = true
	}
	return out
}

func overlap(a, b set) float64 {
	n := 0
	for k := range a {
		if b[k] {
			n++
		}
	}
	return float64(n)
}

// similarity expects normalized inputs. Dice handles spelling differences,
// while Jaccard also handles titles whose words have been reordered.
func similarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	x, y := bigrams(a), bigrams(b)
	dice := 2 * overlap(x, y) / float64(len(x)+len(y))
	x, y = words(a), words(b)
	shared := overlap(x, y)
	return max(dice, shared/(float64(len(x)+len(y))-shared))
}

var artistSeparator = regexp.MustCompile(`(?i)[,&]|\b(?:feat|ft)\b\.?`)
var featuredArtist = regexp.MustCompile(`(?i)\b(?:feat|ft)\.?\s+([^)\]}]+)`)

// Some catalogs put guests in the title instead of the artist list.
// Keep the lead first and avoid counting a repeated credit twice.
func creditedArtists(r Recording) string {
	artists := r.Artist
	for _, m := range featuredArtist.FindAllStringSubmatch(r.Title, -1) {
		for _, guest := range artistSeparator.Split(m[1], -1) {
			name := normalize(guest)
			if name == "" {
				continue
			}
			listed := false
			for _, artist := range artistSeparator.Split(artists, -1) {
				if normalize(artist) == name {
					listed = true
					break
				}
			}
			if !listed {
				artists += " feat. " + guest
			}
		}
	}
	return artists
}

var latin = strings.NewReplacer(
	"а", "a", "б", "b", "в", "v", "г", "g", "д", "d", "е", "e", "ё", "e", "ж", "zh", "з", "z",
	"и", "i", "й", "y", "к", "k", "л", "l", "м", "m", "н", "n", "о", "o", "п", "p", "р", "r",
	"с", "s", "т", "t", "у", "u", "ф", "f", "х", "kh", "ц", "ts", "ч", "ch", "ш", "sh",
	"щ", "shch", "ъ", "", "ы", "y", "ь", "", "э", "e", "ю", "yu", "я", "ya",
)

func LatinArtist(name string) string { return latin.Replace(strings.ToLower(name)) }

func artistPair(a, b string) float64 {
	a, b = normalize(a), normalize(b)
	s := similarity(a, b)
	// Use exact transliteration only. Avoid fuzzy matching across alphabets.
	if s < 1 && a != "" && b != "" && LatinArtist(a) == LatinArtist(b) && LatinArtist(a) != "" {
		return 0.96
	}
	return s
}

func artistSimilarity(a, b string) float64 {
	best := artistPair(a, b)
	if best == 1 {
		return best
	}
	left, right := artistSeparator.Split(a, -1), artistSeparator.Split(b, -1)
	for _, x := range left {
		for _, y := range right {
			best = max(best, artistPair(x, y))
		}
	}
	return best
}

// A reordered list of co-artists is not a change of lead when all names
// match. Do not apply this exception to explicit guest credits.
func sameLineup(a, b string) bool {
	return matchLineup(a, b, false)
}

// SameCredits allows reordered collaborators, but not fuzzy or alias matches.
func SameCredits(a, b string) bool {
	return strings.TrimSpace(a) != "" && (strings.EqualFold(a, b) || sameLineup(a, b))
}

func matchLineup(a, b string, aliases bool) bool {
	key := func(name string) string {
		if aliases {
			if other := ArtistAlias(name); other != "" {
				return min(LatinArtist(normalize(name)), LatinArtist(normalize(other)))
			}
		}
		return LatinArtist(normalize(name))
	}
	left, right := artistSeparator.Split(a, -1), artistSeparator.Split(b, -1)
	if len(left) < 2 || len(left) != len(right) {
		return false
	}
	if (credits.MatchString(a) || credits.MatchString(b)) && key(left[0]) != key(right[0]) {
		return false
	}
	counts := map[string]int{}
	for _, artist := range left {
		name := key(artist)
		if name == "" {
			return false
		}
		counts[name]++
	}
	for _, artist := range right {
		name := key(artist)
		if counts[name] == 0 {
			return false
		}
		counts[name]--
	}
	return true
}

var numberToken = regexp.MustCompile(`^\p{N}+$`)

func conflictingNumbers(a, b string) bool {
	left, right := strings.Fields(a), strings.Fields(b)
	if len(left) != len(right) {
		return false
	}
	for i, word := range left {
		if word != right[i] && numberToken.MatchString(word) && numberToken.MatchString(right[i]) {
			return true
		}
	}
	return false
}

func Compare(source, candidate Recording) Result {
	a, b := parse(source), parse(candidate)
	source.Artist, candidate.Artist = creditedArtists(source), creditedArtists(candidate)
	r := Result{
		Title:  similarity(a.title, b.title),
		Artist: artistSimilarity(source.Artist, candidate.Artist),
		Album:  similarity(a.album, b.album),
	}
	r.Alias = aliasMatch(source, candidate)
	exactDuration := source.DurationMS > 0 && candidate.DurationMS > 0 &&
		max(source.DurationMS, candidate.DurationMS)-min(source.DurationMS, candidate.DurationMS) <= 50
	exactMetadata := exactDuration && a.title != "" && a.title == b.title && a.album != "" && a.album == b.album
	if exactMetadata && !sameLineup(source.Artist, candidate.Artist) && matchLineup(source.Artist, candidate.Artist, true) {
		r.Alias = true
	}
	if r.Alias {
		r.Artist = 0.96
	}
	score := 0.55*r.Title + 0.30*r.Artist + 0.15*r.Album
	if a.title != "" && a.title == b.title && r.Artist >= 0.85 {
		score += 0.10
	}
	r.EditionPenalty = penalty(a.tags, b.tags)
	// A film credit can be omitted on the original album. Never equate two
	// different films or drop an actual version such as a live recording.
	if exactMetadata && len(a.tags) == 1 && a.tags["soundtrack"] && len(b.tags) == 0 &&
		normalize(source.Artist) == normalize(candidate.Artist) && normalize(source.Album) == normalize(candidate.Album) {
		r.EditionPenalty = 0
	}
	// Some exports omit the concert suffix on both song and album. Only
	// infer it when the destination names the same event on both.
	if len(a.tags) == 0 && len(b.tags) == 1 && b.tags["live"] &&
		a.title != "" && a.title == b.title && a.album != "" && a.album == b.album &&
		normalize(source.Artist) == normalize(candidate.Artist) && source.DurationMS > 0 && candidate.DurationMS > 0 &&
		max(source.DurationMS, candidate.DurationMS)-min(source.DurationMS, candidate.DurationMS) <= 50 {
		event := b.details["live"]
		if strings.HasPrefix(event, "live at ") && strings.HasSuffix(normalize(candidate.Title), event) && strings.HasSuffix(normalize(candidate.Album), event) {
			r.EditionPenalty = 0
			r.Reasons = append(r.Reasons, "Вероятно, концертная запись: совпали альбом и длительность, но в источнике нет Live")
		}
	}
	for _, tag := range []string{"remix", "remaster", "live", "language", "soundtrack", "cover", "spedup", "slowed", "radio", "extended"} {
		if a.tags[tag] && b.tags[tag] && a.details[tag] != b.details[tag] {
			r.EditionPenalty = max(r.EditionPenalty, 0.15)
		}
	}
	if conflictingNumbers(a.title, b.title) || (!sameLineup(source.Artist, candidate.Artist) && conflictingNumbers(normalize(source.Artist), normalize(candidate.Artist))) {
		r.Reasons = append(r.Reasons, "Различаются номера в названии или имени исполнителя")
	}
	score = min(1.0, score)
	if len(a.tags) > 0 && r.EditionPenalty == 0 {
		score += 0.05
	}
	r.Score = math.Round(max(0.0, min(1.0, score-r.EditionPenalty))*10000) / 10000

	// Treat duration as a veto on automatic selection, not a new search score.
	// Unknown duration on either side is not evidence of a mismatch.
	if source.DurationMS > 0 && candidate.DurationMS > 0 {
		r.DurationDeltaMS = max(source.DurationMS, candidate.DurationMS) - min(source.DurationMS, candidate.DurationMS)
		if r.DurationDeltaMS > DurationToleranceMS {
			r.Reasons = append(r.Reasons, "Разница длительности больше 5 с")
		}
	}
	if r.EditionPenalty > 0 {
		r.Reasons = append(r.Reasons, "Разные версии записи")
		r.CollaborationRemix = !a.tags["remix"] && b.tags["remix"] && len(b.tags) == 1 &&
			len(a.tags) == 0 && a.title != "" && a.title == b.title && a.album != "" && a.album == b.album &&
			source.DurationMS > 0 && candidate.DurationMS > 0 && r.DurationDeltaMS <= 1000 &&
			sameLineup(source.Artist, candidate.Artist)
	}
	if r.Alias {
		closeDuration := source.DurationMS > 0 && candidate.DurationMS > 0 && r.DurationDeltaMS <= 1000
		sameAlbum := a.album != "" && a.album == b.album && a.album != a.title
		if a.title == "" || a.title != b.title || (!closeDuration && !sameAlbum) {
			r.Reasons = append(r.Reasons, "Вариант имени требует подтверждения по названию и альбому или длительности")
		}
	} else if r.Artist < 0.65 {
		r.Reasons = append(r.Reasons, "Проверьте исполнителя")
	} else if (artistSeparator.MatchString(source.Artist) || artistSeparator.MatchString(candidate.Artist)) &&
		!strings.EqualFold(source.Artist, candidate.Artist) && !sameLineup(source.Artist, candidate.Artist) {
		r.Reasons = append(r.Reasons, "Различается состав исполнителей")
	}
	if r.Title < 0.8 {
		r.Reasons = append(r.Reasons, "Проверьте название")
	}
	switch {
	case r.Score >= AutoThreshold && len(r.Reasons) == 0:
		r.Status = "auto"
	case r.Score >= ReviewThreshold:
		r.Status = "review"
	default:
		r.Status = "low"
	}
	if r.Score < AutoThreshold && len(r.Reasons) == 0 {
		r.Reasons = append(r.Reasons, "Низкое сходство метаданных")
	}
	return r
}

// Best prefers an eligible automatic match over a high-scoring wrong version.
// On a tie keep the original search order.
func Best(source Recording, candidates []Recording) (int, Result) {
	index, best := -1, Result{Status: "none"}
	for i, c := range candidates {
		r := Compare(source, c)
		if index < 0 || (best.Status != "auto" && r.Status == "auto") ||
			((best.Status == "auto") == (r.Status == "auto") && r.Score > best.Score) {
			index, best = i, r
		}
	}
	return index, best
}
