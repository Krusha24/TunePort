package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuneport/internal/search"
	"tuneport/internal/storage"
)

func TestReopenBeforeFirstResult(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "cache.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := App{dir: dir, db: db}
	client := strings.Repeat("a", 32)
	if err := a.SaveSettings(Settings{ClientID: client, Mode: "balanced", Budget: 100}); err != nil {
		t.Fatal(err)
	}
	until := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	if err := db.Set("quota:"+client+":search", []byte(until.Format(time.RFC3339)), until); err != nil {
		t.Fatal(err)
	}
	id := "job-" + strings.Repeat("1", 64)
	src := []search.Source{{Order: 1, Title: "First"}}
	if err := a.record(LocalEntry{ID: id, Kind: "job", Total: 1}, localData{Source: src, Account: "original", Mode: "balanced"}); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"", "other", "original"} {
		a.account = account
		if account != "" {
			a.clientID = client
		}
		view, err := a.OpenLocal(id)
		if err != nil || view.ID != id || len(view.Source) != 1 || len(view.Rows) != 0 || view.SearchAfter != until.Format(time.RFC3339) || view.Resume != (account == "original") {
			t.Fatal(account, view, err)
		}
	}
}

func TestSelectiveCleanup(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "cache.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := App{dir: dir, db: db, account: "first"}
	until := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	for _, key := range []string{"spotify:first:/search?q=test", "https://api.deezer.com/search?q=test"} {
		if err := db.Set(key, []byte("test"), until); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Set("quota:client:search", []byte(until.Format(time.RFC3339)), until); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"first", "second"} {
		if err := db.SaveDecisions(account, []byte(`{"track":{}}`)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.snapshot("review", []search.Result{{Status: "review"}}, 0, false); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(a.historyPath(), []Transfer{{When: "previous"}}); err != nil {
		t.Fatal(err)
	}
	before, err := a.DataUsage("client")
	if err != nil || before.Cached != 2 || before.CacheBytes != 8 || before.HistoryBytes == 0 {
		t.Fatal(before, err)
	}
	if err := a.ClearData("cache"); err != nil {
		t.Fatal(err)
	}
	after, err := a.DataUsage("client")
	if err != nil || after.SearchAfter != until.Format(time.RFC3339) || after.Cached != 0 || after.Decisions != 1 || after.Entries != 1 {
		t.Fatal(after, err)
	}
	if err := a.ClearData("history"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.historyPath()); err != nil {
		t.Fatal(err)
	}
	after, err = a.DataUsage("client")
	if err != nil || after.Entries != 0 || after.Decisions != 1 {
		t.Fatal(after, err)
	}
	if err := a.ClearData("decisions"); err != nil {
		t.Fatal(err)
	}
	if data, err := db.Decisions("first"); err != nil || data != nil {
		t.Fatal(data, err)
	}
	if data, err := db.Decisions("second"); err != nil || data == nil {
		t.Fatal(data, err)
	}
}

func TestHistoryCleanupWithoutIndex(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := App{dir: t.TempDir(), db: db}
	id := "review-" + strings.Repeat("a", 32)
	files := []string{id + ".data", id + ".edits", "job-" + strings.Repeat("b", 64) + ".meta", "history-account.json", id + ".other", "unknown.data"}
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(a.dir, file), []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	u, err := a.DataUsage("")
	if err != nil || u.Entries != 2 || u.Unindexed != 2 || u.HistoryBytes != 3 {
		t.Fatal(u, err)
	}
	if err := a.ClearData("history"); err != nil {
		t.Fatal(err)
	}
	for i, file := range files {
		_, err := os.Stat(filepath.Join(a.dir, file))
		if os.IsNotExist(err) != (i < 3) {
			t.Fatal(file, err)
		}
	}
}
