package search

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"tuneport/internal/spotify"
)

func TestRSSAndSavedLinks(t *testing.T) {
	const id = "1234567890123456789012"
	const link = "https://open.spotify.com/track/" + id
	feed := `<rss><channel><item><link>` + link + `?si=a&amp;b=c</link></item>
	<item><link>https://open.spotify.com/intl-ru/track/` + id + `</link></item>
	<item><link>https://example.org/track/` + id + `</link></item></channel></rss>`
	raw, err := decodeLinks(strings.NewReader(feed), true)
	if err != nil {
		t.Fatal(err)
	}
	s := Source{Title: "Song", Artist: "Band"}
	r, err := Discover(context.Background(), s, SavedLinks{"Band Song spotify": raw})
	if err != nil || len(r.Links) != 1 || r.Links[0] != link || r.Status != "review" || len(r.Candidates) != 0 {
		t.Fatal(r, err)
	}
	if _, err := decodeLinks(strings.NewReader("<html>blocked</html>"), true); err == nil {
		t.Fatal("accepted non-RSS page")
	}
}

func TestMarketRestrictionRemainsVisible(t *testing.T) {
	var tr spotify.Track
	if err := json.Unmarshal([]byte(`{"id":"1234567890123456789012","name":"Song","artists":[{"name":"Band"}],"is_playable":false,"restrictions":{"reason":"market"}}`), &tr); err != nil {
		t.Fatal(err)
	}
	c := &fakeCatalog{webTracks: map[string]spotify.Track{tr.ID: tr}}
	web := SavedLinks{"Band Song spotify": {"https://open.spotify.com/track/" + tr.ID}}
	r, err := New(c, web, false, nil).Find(context.Background(), Source{Title: "Song", Artist: "Band"})
	if err != nil || len(r.Unavailable) != 1 || len(r.Candidates) != 0 || r.Status == "auto" {
		t.Fatal(r, err)
	}
	var b bytes.Buffer
	if err := Report(&b, []Result{r}); err != nil || !strings.Contains(b.String(), "Недоступно в регионе аккаунта") {
		t.Fatal(err)
	}
}
