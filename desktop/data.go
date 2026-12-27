package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type DataUsage struct {
	CollectionBytes                  int64
	Covers, CoverBytes               int64
	Cached, CacheBytes, HistoryBytes int64
	Entries, Decisions               int
	Unindexed                        int
	SearchAfter                      string
}

func (a *App) DataUsage(clientID string) (DataUsage, error) {
	a.work.Lock()
	defer a.work.Unlock()
	var usage DataUsage
	if a.collectionID != "" {
		for _, path := range []string{a.collectionPath(), a.selectionPath()} {
			if f, err := os.Stat(path); err == nil {
				usage.CollectionBytes += f.Size()
			}
		}
	}
	var err error
	usage.Cached, usage.CacheBytes, err = a.db.CatalogSize()
	if err != nil {
		return usage, err
	}
	usage.Covers, usage.CoverBytes, err = a.db.CoverSize()
	if err != nil {
		return usage, err
	}
	entries, size, err := a.historyFiles()
	if err != nil {
		return usage, err
	}
	usage.Entries = len(entries)
	usage.HistoryBytes = size
	for id := range entries {
		var entry LocalEntry
		if a.readLocal(id, ".meta", &entry) != nil || entry.ID != id {
			usage.Unindexed++
		}
	}
	if a.account != "" {
		raw, err := a.db.Decisions(a.account)
		if err != nil {
			return usage, err
		}
		var decisions map[string]json.RawMessage
		if len(raw) != 0 {
			if err := json.Unmarshal(raw, &decisions); err != nil {
				return usage, err
			}
		}
		usage.Decisions = len(decisions)
	}
	usage.SearchAfter, err = a.searchAfter(clientID)
	return usage, err
}

// Count all owned files, even when the last write never reached the index.
// Spotify rollback journals have a separate name and are never included.
func (a *App) historyFiles() (map[string]bool, int64, error) {
	files, err := os.ReadDir(a.dir)
	if err != nil {
		return nil, 0, err
	}
	ids := map[string]bool{}
	var size int64
	for _, file := range files {
		suffix := filepath.Ext(file.Name())
		id := strings.TrimSuffix(file.Name(), suffix)
		if !file.Type().IsRegular() || !slices.Contains(localSuffixes, suffix) || !localID.MatchString(id) {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return nil, 0, err
		}
		ids[id] = true
		size += info.Size()
	}
	return ids, size, nil
}

func (a *App) searchAfter(clientID string) (string, error) {
	if clientID == "" || a.db == nil {
		return "", nil
	}
	var latest time.Time
	for _, prefix := range []string{"quota:", "rate:"} {
		raw, err := a.db.Get(prefix + clientID + ":search")
		if err != nil {
			return "", err
		}
		var until time.Time
		if until.UnmarshalText(raw) == nil && until.After(latest) {
			latest = until
		}
	}
	if latest.After(time.Now()) {
		return latest.Format(time.RFC3339Nano), nil
	}
	return "", nil
}

func (a *App) ClearData(kind string) error {
	a.work.Lock()
	defer a.work.Unlock()
	switch kind {
	case "collection":
		return a.clearCollection()
	case "covers":
		return a.db.ClearCovers()
	case "cache":
		return a.db.ClearCatalog()
	case "decisions":
		if a.account == "" {
			return errors.New("Сначала подключите Spotify")
		}
		return a.db.ClearDecisions(a.account)
	case "history":
		entries, _, err := a.historyFiles()
		if err != nil {
			return err
		}
		for id := range entries {
			if err := a.deleteLocal(id); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("Неизвестный тип данных")
}
