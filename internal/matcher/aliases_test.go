package matcher

import "testing"

func TestAliasesNeedEvidence(t *testing.T) {
	a := Recording{Artist: "Дельфин", Title: "Песня"}
	b := Recording{Artist: "Dolphin", Title: "Песня"}
	if Compare(a, b).Status == "auto" {
		t.Fatal("no evidence")
	}
	a.DurationMS, b.DurationMS = 100000, 100040
	if Compare(a, b).Status != "auto" || Compare(b, a).Status != "auto" {
		t.Fatal("alias not recognized")
	}
	b.Title = "Песня (Live)"
	if Compare(a, b).Status == "auto" {
		t.Fatal("different edition")
	}
	b.Title = a.Title
	b.Artist = "Someone, Dolphin"
	if Compare(a, b).Status == "auto" {
		t.Fatal("shared guest")
	}
}
