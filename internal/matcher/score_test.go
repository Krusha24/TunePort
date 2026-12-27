package matcher

import "testing"

func TestStandaloneAlbumEdition(t *testing.T) {
	s := Recording{"Track", "Band", "Track", 120000}
	for _, album := range []string{"INSTRUMENTAL", "Instrumentals", "Караоке", "Live", "Sped Up"} {
		c := s
		c.Album = album
		if got := Compare(s, c); got.Status == "auto" || got.EditionPenalty == 0 {
			t.Error(album, got)
		}
	}
	s.Title = "Live"
	if got := Compare(s, s); got.Status != "auto" {
		t.Error(got)
	}
}

func TestSoundtrackCreditNeedsEvidence(t *testing.T) {
	s := Recording{"Track (из фильма «Весна»)", "Band", "Collection", 120000}
	c := Recording{"Track", "Band", "Collection", 120004}
	if got := Compare(s, c); got.Status != "auto" {
		t.Error(got)
	}
	for _, change := range []Recording{
		{"Track", "Band", "Other", 120004},
		{"Track", "Band", "Collection", 0},
		{"Track - Live", "Band", "Collection", 120004},
		{"Track (из фильма «Зима»)", "Band", "Collection", 120004},
	} {
		if got := Compare(s, change); got.Status == "auto" {
			t.Error(change, got)
		}
	}
}

func TestAliasInLineup(t *testing.T) {
	s := Recording{"Track", "Band, Пошлая Молли", "Collection", 120000}
	c := Recording{"Track", "Band, Poshlaya Molly", "Collection", 120007}
	if got := Compare(s, c); got.Status != "auto" || !got.Alias {
		t.Error(got)
	}
	c.DurationMS = 0
	if got := Compare(s, c); got.Status == "auto" {
		t.Error(got)
	}
	c.DurationMS = s.DurationMS
	c.Artist = "Someone, Poshlaya Molly"
	if got := Compare(s, c); got.Status == "auto" {
		t.Error(got)
	}
}

func TestArtistCredits(t *testing.T) {
	s := Recording{"Song", "Луна, Свет", "Album", 100000}
	for _, name := range []string{"Луна", "Luna, Someone", "Свет feat. Луна", "Свет, Свет", "Луна, Свет, Someone"} {
		c := s
		c.Artist = name
		if got := Compare(s, c); got.Status == "auto" || len(got.Reasons) == 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestFeaturedArtistInTitle(t *testing.T) {
	s := Recording{"Song (feat. Guest)", "Band", "Album", 100000}
	c := Recording{"Song", "Band, Guest", "Album", 100000}
	if Compare(s, c).Status != "auto" || Compare(c, s).Status != "auto" {
		t.Fatal("same credits in different fields")
	}
	for _, name := range []string{"Band", "Guest, Band", "Band, Other"} {
		c.Artist = name
		if Compare(s, c).Status == "auto" {
			t.Error(name)
		}
	}
}

func TestEditionSuffixes(t *testing.T) {
	for _, tc := range []struct {
		left, right string
		auto        bool
	}{
		{"Song", "Song - Russian ver.", false},
		{"Song (Russian ver.)", "Song - English ver.", false},
		{"Song (Slowed)", "Song - Super Slowed", false},
		{"Song (Ultra Sped Up)", "Song - Sped Up", false},
		{"Song (Из т/с «Весна»)", "Song - Из т/с «Весна»", true},
		{"Song (Из т/с «Весна»)", "Song - Из т/с «Зима»", false},
	} {
		got := Compare(Recording{Title: tc.left, Artist: "Band"}, Recording{Title: tc.right, Artist: "Band"})
		if (got.Status == "auto") != tc.auto {
			t.Errorf("%s vs %s: %+v", tc.left, tc.right, got)
		}
	}
}

func TestEditionDetails(t *testing.T) {
	base := Recording{"Song", "Band", "Collection", 330280}
	live := Recording{"Song - Live At Venue 2020", "Band", "Collection (Live At Venue 2020)", 330283}
	if r := Compare(base, live); r.Status != "review" || r.EditionPenalty != 0 || len(r.Reasons) == 0 {
		t.Fatal(r)
	}
	live.DurationMS += 1000
	if r := Compare(base, live); r.EditionPenalty == 0 {
		t.Fatal(r)
	}
	for _, tag := range []string{"Remix", "Remaster", "Live"} {
		a, b := base, base
		a.Title += " (A " + tag + ")"
		b.Title += " (B " + tag + ")"
		if r := Compare(a, b); r.Status == "auto" {
			t.Fatal(tag, r)
		}
	}
}

func TestCompare(t *testing.T) {
	base := Recording{Title: "Полёт", Artist: "Пример", Album: "Лето", DurationMS: 180000}
	for _, tc := range []struct {
		name      string
		candidate Recording
		status    string
	}{
		{"normalized", Recording{"ПОЛЕТ!", "пример", "Лето", 180100}, "auto"},
		{"without album or duration", Recording{Title: "Полёт", Artist: "Пример"}, "auto"},
		{"five seconds", Recording{"Полёт", "Пример", "Лето", 175000}, "auto"},
		{"different recording", Recording{"Полёт", "Пример", "Лето", 185001}, "review"},
		{"different artist", Recording{"Полёт", "Other", "Лето", 180000}, "review"},
		{"extra live", Recording{"Полёт — Live", "Пример", "Лето", 180000}, "review"},
		{"album only remix", Recording{"Полёт", "Пример", "Лето (Remix)", 180000}, "review"},
		{"remaster", Recording{"Полёт - 2024 Remaster", "Пример", "Лето", 180000}, "review"},
		{"no metadata", Recording{}, "low"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Compare(base, tc.candidate)
			if got.Status != tc.status || (got.Status != "auto" && len(got.Reasons) == 0) {
				t.Fatalf("want %s, got %+v", tc.status, got)
			}
		})
	}
}

func TestEditions(t *testing.T) {
	a := Recording{Title: "Slow Down (Ускоренная версия)", Artist: "A feat. B"}
	b := Recording{Title: "Slow Down - Sped Up", Artist: "A, B"}
	if r := Compare(a, b); r.Status != "auto" || r.Title != 1 || r.EditionPenalty != 0 {
		t.Fatal(r)
	}
	b.Title = "Slow Down"
	if r := Compare(a, b); r.Status == "auto" || r.EditionPenalty != 0.15 {
		t.Fatal(r)
	}
}

func TestExplicitContradictions(t *testing.T) {
	base := Recording{Title: "Северный ветер над заливом в июле", Artist: "Северный ансамбль", Album: "Июль", DurationMS: 180000}
	for _, pair := range [][2]string{
		{" (Explicit)", " (Clean)"}, {" (A Cover)", " (B Cover)"}, {" (Slowed 0.8x)", " (Slowed 0.9x)"},
		{" (Sped Up 110%)", " (Sped Up 125%)"}, {" (Live) (Live at West)", " (Live) (Live at East)"},
		{"", " prod. by Band - Remix"}, {"", " (Radio Edit)"}, {"", " - Extended Mix"}, {" (Part 1)", " (Part 2)"}, {" 1", " 2"},
	} {
		a, b := base, base
		a.Title += pair[0]
		b.Title += pair[1]
		if Compare(a, b).Status == "auto" || Compare(b, a).Status == "auto" || Compare(b, b).Status != "auto" {
			t.Fatal(pair)
		}
	}
	a, b := base, base
	a.Artist += " 1"
	b.Artist += " 2"
	if Compare(a, b).Status == "auto" {
		t.Fatal("different artist numbers")
	}
	a.Artist, b.Artist = "Край", "Краи\u0306"
	if Compare(a, b).Status != "auto" {
		t.Fatal("canonical equivalents")
	}
}

func TestBest(t *testing.T) {
	a := Recording{"Test", "Singer", "Album", 200000}
	if i, r := Best(a, nil); i != -1 || r.Status != "none" {
		t.Fatal(i, r)
	}
	long := a
	long.DurationMS += 60000
	short := a
	short.Album = ""
	if i, r := Best(a, []Recording{long, short, short}); i != 1 || r.Status != "auto" {
		t.Fatal(i, r)
	}
}
