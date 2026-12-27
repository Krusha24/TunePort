package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"tuneport/internal/search"
	"tuneport/internal/spotify"
)

func TestLocalHistoryRestart(t *testing.T) {
	dir := t.TempDir()
	a := App{dir: dir}
	id := "job-" + strings.Repeat("1", 64)
	src := []search.Source{{Order: 2, Title: "One"}, {Order: 5, Title: "Two"}, {Order: 7, Title: "One"}}
	track := strings.Repeat("a", 22)
	c := search.Candidate{Track: spotify.Track{ID: track}}
	f, err := os.Create(a.localPath(id, ".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	appendRow := func(i int, pending bool) {
		t.Helper()
		if err := enc.Encode(savedRow{i, search.Result{Source: src[i], Pending: pending, Status: "auto", Candidates: []search.Candidate{c}}}); err != nil {
			t.Fatal(err)
		}
	}
	appendRow(2, true)
	appendRow(2, false)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	list, err := a.LocalHistory()
	if err != nil || len(list) != 1 || list[0].Total != 1 || list[0].Kind != "review" {
		t.Fatal(list, err)
	}
	if err := a.record(LocalEntry{ID: id, Kind: "job", Total: 3}, localData{Source: src, Account: "me", Mode: "balanced"}); err != nil {
		t.Fatal(err)
	}
	view, err := a.OpenLocal(id)
	if err != nil || view.Resume || len(view.Rows) != 1 || view.Choices[0] != track {
		t.Fatal(view, err)
	}
	manual := strings.Repeat("b", 22)
	if _, err := a.PasteTrack(0, "spotify:track:"+manual, id); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveReview([]string{manual}, true, nil, id); err != nil {
		t.Fatal(err)
	}
	f, err = os.OpenFile(a.localPath(id, ".jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	enc = json.NewEncoder(f)
	appendRow(0, false)
	appendRow(1, true)
	f.Close()
	restart := App{dir: dir, account: "me"}
	view, err = restart.OpenLocal(id)
	if err != nil || !view.Resume || !view.Duplicates || len(view.Choices) != 3 || view.Choices[0] != track || view.Choices[1] != "" || view.Choices[2] != manual {
		t.Fatal(view, err)
	}
	if restart.resumeID(src, Settings{Mode: "balanced"}, "new") != id {
		t.Fatal("checkpoint lost")
	}
	restart.account = "other"
	if restart.resumeID(src, Settings{Mode: "balanced"}, "new") != "new" {
		t.Fatal("cross-account resume")
	}
	if err := restart.DeleteLocal("../" + id); err == nil {
		t.Fatal("invalid ID")
	}
	if err := restart.DeleteLocal(id); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 0 {
		t.Fatal(files)
	}
}

func TestNewSearchAndExplicitResume(t *testing.T) {
	a := App{dir: t.TempDir(), account: "me"}
	src := []search.Source{{Order: 3}, {Order: 7}}
	s := Settings{Mode: "balanced"}
	id, err := a.searchID(src, s, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = a.record(LocalEntry{ID: id, Kind: "job"}, localData{Account: a.account, Source: src, Mode: s.Mode}); err != nil {
		t.Fatal(err)
	}
	a.active = id
	track := strings.Repeat("a", 22)
	for _, source := range src {
		a.rows = append(a.rows, search.Result{Source: source, Status: "auto", Candidates: []search.Candidate{{Track: spotify.Track{ID: track}}}})
	}
	if err = a.SaveReview([]string{"", ""}, true, []string{"skip", ""}, id); err != nil {
		t.Fatal(err)
	}
	newID, err := a.searchID(src, s, "")
	if err != nil || newID == id || !localID.MatchString(newID) {
		t.Fatal(newID, err)
	}
	if resumed, err := a.searchID(src, s, id); err != nil || resumed != id {
		t.Fatal(resumed, err)
	}
	a.active = newID
	if err = a.SaveReview([]string{track, track}, false, nil, id); err == nil {
		t.Fatal("accepted stale edit")
	}
	if _, err = a.searchID(src, s, id); err == nil {
		t.Fatal("resumed inactive job")
	}
	var e edits
	if err = a.readLocal(id, ".edits", &e); err != nil {
		t.Fatal(err)
	}
	view := SavedReview{Rows: []search.Result{a.rows[1], a.rows[0]}}
	view.applyChoices(id, e)
	if strings.Join(view.Choices, "/") != "/" || strings.Join(view.Marks, "/") != "/skip" {
		t.Fatal(view)
	}
}

func TestCheckpointAfterInterruptedLine(t *testing.T) {
	path := t.TempDir() + "/job.jsonl"
	if err := os.WriteFile(path, []byte(`{"Index":`), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := openCheckpoint(path)
	if err != nil {
		t.Fatal(err)
	}
	src := []search.Source{{Order: 1}}
	if err = json.NewEncoder(f).Encode(savedRow{0, search.Result{Source: src[0], Status: "review"}}); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	rows := make([]search.Result, 1)
	if err = restore(path, src, rows); err != nil || rows[0].Status != "review" {
		t.Fatal(rows, err)
	}
}

func TestOfflineReviewMarks(t *testing.T) {
	a := App{dir: t.TempDir()}
	id := strings.Repeat("x", 22)
	row := search.Result{Status: "review", Candidates: []search.Candidate{{Origin: "ListenBrainz", Track: spotify.Track{ID: id}}}}
	if _, err := a.beginReview([]search.Result{row, row, row, row}); err != nil {
		t.Fatal(err)
	}
	// Identical source tracks can have different decisions.
	choices := []string{"", "", id, id}
	if err := a.SaveReview(choices, true, []string{"skip", "", "last", ""}, a.active); err != nil {
		t.Fatal(err)
	}
	restart := App{dir: a.dir}
	view, err := restart.OpenLocal(a.active)
	if err != nil || strings.Join(view.Marks, "/") != "skip//last/" || !view.Duplicates {
		t.Fatal(view, err)
	}
	if err := writeFile(a.localPath(a.active, ".edits"), edits{Choices: map[int]string{0: "", 2: id}}); err != nil {
		t.Fatal(err)
	}
	view, err = restart.OpenLocal(a.active)
	if err != nil || strings.Join(view.Marks, "/") != "legacy///" || view.Choices[2] != id {
		t.Fatal(view, err)
	}
}

func TestImportedSkipSurvivesEnrichment(t *testing.T) {
	a := App{dir: t.TempDir()}
	view, err := a.beginReview([]search.Result{{Status: "skipped"}, {Status: "review"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.preserveMarks(); err != nil {
		t.Fatal(err)
	}
	for i := range a.rows {
		a.rows[i].Status = "review"
		a.rows[i].Candidates = []search.Candidate{{Origin: "Kworb"}}
	}
	if err = a.record(LocalEntry{ID: view.ID, Kind: "review"}, localData{Rows: a.rows}); err != nil {
		t.Fatal(err)
	}
	restart := App{dir: a.dir}
	got, err := restart.OpenLocal(view.ID)
	if err != nil || strings.Join(got.Marks, "/") != "skip/" {
		t.Fatal(got, err)
	}
}

func TestClipboardSnapshotKeepsDuplicatePolicyAndSkips(t *testing.T) {
	a := App{dir: t.TempDir()}
	id := strings.Repeat("c", 22)
	r := search.Result{Status: "review", Candidates: []search.Candidate{{Track: spotify.Track{ID: id}}}}
	for _, keep := range []bool{false, true} {
		links, draft, err := reviewOutput([]search.Result{r, r, r}, []string{id, "", id}, keep)
		if err != nil {
			t.Fatal(err)
		}
		key, err := a.snapshot("copy", draft, len(links), keep)
		if err != nil {
			t.Fatal(err)
		}
		restart := App{dir: a.dir}
		saved, err := restart.OpenLocal(key)
		if err != nil || !restart.offline || saved.Choices[1] != "" {
			t.Fatal(saved, err)
		}
		restored, _, err := reviewOutput(saved.Rows, saved.Choices, saved.Duplicates)
		if err != nil || len(restored) != len(links) {
			t.Fatal(restored, err)
		}
	}
}
