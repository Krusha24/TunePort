package portable

import (
	"bytes"
	"strings"
	"testing"

	"tuneport/internal/search"
	"tuneport/internal/spotify"
)

func TestDraftLimitsAndPrivacy(t *testing.T) {
	const link = "https://open.spotify.com/track/1234567890123456789012"
	const line = `{"source":{"title":"Song"},"status":"manual","links":["` + link + `?si=private","https://example.org"],"warnings":["private"],"google":"private"}` + "\n"
	rows, err := readResults(strings.NewReader(line), int64(len(line)), 1)
	if err != nil || len(rows) != 1 || len(rows[0].Links) != 1 || rows[0].Links[0] != link || rows[0].Google != "" || len(rows[0].Warnings) != 0 {
		t.Fatal("draft sanitization failed", err)
	}
	for _, limit := range []struct{ bytes, rows int }{{len(line), 2}, {2 * len(line), 1}} {
		got, err := readResults(strings.NewReader(line+line), int64(limit.bytes), limit.rows)
		if err == nil || got != nil {
			t.Fatal("oversized draft returned partial results")
		}
	}
}

func TestDraftLineBoundary(t *testing.T) {
	row := search.Result{Status: "review", Source: search.Source{ID: "1", Title: "a"}}
	first, err := EncodeDraft([]search.Result{row})
	if err != nil {
		t.Fatal(err)
	}
	row.Source.Title += strings.Repeat("&", MaxLine+1-len(first))
	data, err := EncodeDraft([]search.Result{row})
	if err != nil || len(data) != MaxLine+1 {
		t.Fatal(len(data), err)
	}
	for _, end := range []string{"", "\n", "\r\n"} {
		if _, err := ReadResults(strings.NewReader(string(data[:MaxLine]) + end)); err != nil {
			t.Fatal(err)
		}
	}
	row.Source.Title += "a"
	if _, err := EncodeDraft([]search.Result{row}); err == nil {
		t.Fatal("oversized export")
	}
	if _, err := ReadResults(strings.NewReader(string(data[:MaxLine]) + " \n")); err == nil {
		t.Fatal("oversized import")
	}
}

func TestOnlyChosenOrConfidentLinks(t *testing.T) {
	id := strings.Repeat("a", 22)
	other := strings.Repeat("b", 22)
	no := false
	src := search.Source{Title: "<script>alert(1)</script>", Artist: "A & B"}
	r := search.Result{Source: src, Status: "auto", Candidates: []search.Candidate{
		{Track: spotify.Track{ID: id}}, {Track: spotify.Track{ID: other}},
		{Track: spotify.Track{ID: strings.Repeat("x", 22), Playable: &no}},
	}}
	for _, test := range []struct {
		status   string
		selected []string
		want     string
	}{
		{"auto", nil, id}, {"auto", []string{""}, ""}, {"review", nil, ""}, {"review", []string{other}, other},
	} {
		r.Status = test.status
		var html bytes.Buffer
		if err := Write(&html, []search.Result{r}, test.selected); err != nil {
			t.Fatal(err)
		}
		s := html.String()
		if strings.Contains(s, src.Title) || strings.Contains(s, strings.Repeat("x", 22)) {
			t.Fatal("unsafe or unavailable data")
		}
		for _, v := range []string{id, other} {
			if strings.Contains(s, `href="https://open.spotify.com/track/`+v+`"`) != (v == test.want) {
				t.Fatal(test)
			}
		}
	}
}

func TestEnglishReportPreservesRecording(t *testing.T) {
	row := search.Result{Source: search.Source{Artist: "Группа", Title: "Название"}, Candidates: []search.Candidate{
		{Origin: "ListenBrainz", Track: spotify.Track{ID: strings.Repeat("x", 22)}},
	}}
	var out bytes.Buffer
	if err := WriteLocalized(&out, []search.Result{row}, nil, true); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`lang="en"`, "Группа — Название", "ListenBrainz · Link 1", "Copy links", `"Unique links: "`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}
