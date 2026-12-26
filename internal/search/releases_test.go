package search

import "testing"

func TestReleasePriorities(t *testing.T) {
	s := Source{Title: "Song", Artist: "Band", Album: "Collection", DurationMS: 120000}
	for _, tc := range []struct {
		name, album        string
		confirmed          bool
		delta              int
		dateA, dateB, want string
	}{
		{"album before code", "Single", true, 10, "2025", "2020", "a"},
		{"code before duration", "Collection", true, 0, "2020", "2025", "b"},
		{"duration before date", "Collection", false, 0, "2025", "2020", "a"},
		{"earliest day", "Collection", false, 10, "2012-06-19", "2012-06-16", "b"},
		{"known earlier year", "Collection", false, 10, "2024-01", "2023", "b"},
		{"overlapping precision", "Collection", false, 10, "2020-07-15", "2020", ""},
		{"missing date", "Collection", false, 10, "", "2020", ""},
		{"invalid date", "Collection", false, 10, "2023-02-29", "2024", ""},
		{"same date", "Collection", false, 10, "2020", "2020", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := track("a", "Song"), track("b", "Song")
			a.Album.ReleaseDate, b.Album.ReleaseDate = tc.dateA, tc.dateB
			b.Album.Name = tc.album
			a.DurationMS += tc.delta
			b.DurationMS += 10
			a.ExternalIDs.ISRC, b.ExternalIDs.ISRC = "USABC2000001", "USABC2000002"
			for _, pair := range [][]Candidate{{{Track: a}, {Track: b}}, {{Track: b}, {Track: a}}} {
				r := Result{Source: s, Candidates: pair}
				if tc.confirmed {
					r.Hints = []Hint{{ISRC: b.ExternalIDs.ISRC}}
				}
				r.Rescore()
				if tc.want == "" {
					if r.Status != "review" {
						t.Fatal(r)
					}
				} else if r.Status != "auto" || r.Candidates[0].Track.ID != tc.want {
					t.Fatal(r)
				}
			}
		})
	}
}

func TestReleaseAmbiguityAndVersions(t *testing.T) {
	a, b, c := track("a", "Song"), track("b", "Song"), track("c", "Song")
	a.Album.ReleaseDate, b.Album.ReleaseDate, c.Album.ReleaseDate = "2025", "2022", "2022"
	r := Result{Source: Source{Title: "Song", Artist: "Band", Album: "Collection", DurationMS: 120000}, Candidates: []Candidate{{Track: a}, {Track: b}, {Track: c}}}
	r.Rescore()
	if r.Status != "review" {
		t.Fatal("third contender lost", r)
	}
	for _, tag := range []string{"Live", "Remix", "Slowed", "Acoustic", "Instrumental"} {
		c.Name = "Song - " + tag
		c.Album.ReleaseDate = "2010"
		c.ExternalIDs.ISRC = "USABC2000003"
		r.Hints = []Hint{{ISRC: c.ExternalIDs.ISRC}}
		r.Candidates = []Candidate{{Track: c}, {Track: a}, {Track: b}}
		r.Rescore()
		if r.Status != "auto" || r.Candidates[0].Track.ID != "b" {
			t.Fatal(tag, r)
		}
	}
}
