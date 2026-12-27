package main

import (
	"context"
	"errors"
	"os"
	"testing"

	"tuneport/internal/yandex"
)

func TestCancelledImportPreservesProfile(t *testing.T) {
	a := App{dir: t.TempDir(), active: "review-a"}
	first, err := a.replaceCollection([]byte(`[{"title":"A","artist":"Band"}]`), false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.SaveSelection(first.ID, 1, []int{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	next := []yandex.Track{{Title: "B", Artist: "Band"}}
	if _, err = a.finishImport(ctx, next); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	restart := App{dir: a.dir}
	got, err := restart.LoadCollection()
	if err != nil || got.ID != first.ID || got.Selected == nil || len(got.Selected) != 0 || a.active != "review-a" {
		t.Fatal(got, err)
	}
	if err = os.WriteFile(a.selectionPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = restart.LoadCollection()
	if err != nil || !got.SelectionLost || got.ID != first.ID || got.Selected == nil || len(got.Selected) != 0 {
		t.Fatal("damaged selection must leave library accessible without selecting everything", got, err)
	}
	if _, err = a.finishImport(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	got, err = restart.LoadCollection()
	if err != nil || got.Tracks[0].Title != "B" || got.Selected != nil {
		t.Fatal(got, err)
	}
}
