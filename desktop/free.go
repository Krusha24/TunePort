package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"tuneport/internal/portable"
	"tuneport/internal/search"
)

// ExportFree has no dependency on the Spotify session. A saved results
// file can be converted on a different machine from the one that ran search.
func (a *App) ExportFree(mode string, src []search.Source, choices []string) (string, error) {
	a.work.Lock()
	defer a.work.Unlock()
	var rows []search.Result
	switch mode {
	case "source":
		for _, s := range src {
			rows = append(rows, search.Result{Source: s})
		}
		choices = nil
	case "results":
		rows = a.rows
		if len(choices) != len(rows) {
			return "", errors.New("Обновите результаты поиска")
		}
	case "file":
		name, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: a.text("Открыть результаты поиска", "Open search results"), Filters: []runtime.FileFilter{{DisplayName: a.text("Результаты TunePort", "TunePort results"), Pattern: "*.jsonl"}}})
		if name == "" || err != nil {
			return "", err
		}
		f, err := os.Open(name)
		if err != nil {
			return "", err
		}
		defer f.Close()
		rows, err = portable.ReadResults(f)
		if err != nil {
			return "", err
		}
		choices = nil
	default:
		return "", errors.New("Неизвестный источник экспорта")
	}
	var b bytes.Buffer
	if err := portable.WriteLocalized(&b, rows, choices, a.english.Load()); err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: a.text("Сохранить список для Spotify Free", "Save Spotify Free list"), DefaultFilename: "TunePort-Free.html", Filters: []runtime.FileFilter{{DisplayName: a.text("Страница HTML", "HTML page"), Pattern: "*.html"}}})
	if path == "" || err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ".html") {
		return "", errors.New("Укажите имя с расширением .html")
	}
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		return "", err
	}
	_ = exec.Command("explorer.exe", path).Start()
	return path, nil
}
