package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLockedReportSurvivesFailedReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.html")
	if err := os.WriteFile(path, []byte("old report"), 0600); err != nil {
		t.Fatal(err)
	}
	// Windows allows writing this file but not replacing it while open.
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := writeBytes(path, []byte("new report")); err == nil {
		t.Fatal("expected a sharing violation")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "old report" {
		t.Fatal("original lost", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("temporary report left on disk", err)
	}
}
