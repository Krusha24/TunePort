package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"tuneport/internal/portable"
	"tuneport/internal/search"
)

type Transfer struct {
	When              string
	Added             []string
	Existing, Removed int
	Superseded        int
	Pending           []string `json:",omitempty"`
	Removing          bool     `json:",omitempty"`
	Unverified        []string `json:",omitempty"`
}

var errPending = errors.New("Откройте «История → Spotify» и сверьте незавершённый перенос.")

// History is newest first. Also migrate old journals where the same ID could
// belong to multiple operations. Persist this before undoing the newer one.
func protectNewer(items []Transfer) {
	seen := map[string]bool{}
	for i := range items {
		t := &items[i]
		keep := t.Added[:0]
		for _, id := range t.Added {
			if seen[id] {
				t.Superseded++
				continue
			}
			seen[id] = true
			keep = append(keep, id)
		}
		t.Added = keep
		for _, id := range t.Pending {
			seen[id] = true
		}
		for _, id := range t.Unverified {
			seen[id] = true
		}
	}
}

func (a *App) writableHistory() ([]Transfer, error) {
	items, err := a.history()
	if err != nil {
		return nil, err
	}
	for _, t := range items {
		if len(t.Pending) > 0 {
			return nil, errPending
		}
	}
	return items, nil
}

func (a *App) historyPath() string { return filepath.Join(a.dir, "history-"+a.account+".json") }

func (a *App) history() ([]Transfer, error) {
	var items []Transfer
	b, err := os.ReadFile(a.historyPath())
	if errors.Is(err, os.ErrNotExist) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(b, &items)
	protectNewer(items)
	return items, err
}

func (a *App) History() ([]Transfer, error) {
	a.work.Lock()
	defer a.work.Unlock()
	return a.history()
}

func (a *App) Transfer(choices []string) (Transfer, error) {
	var op Transfer
	ctx, end, err := a.begin()
	if err != nil {
		return op, err
	}
	defer end()
	if a.offline || len(choices) != len(a.rows) {
		return op, errors.New("Обновите результаты поиска")
	}
	var ids []string
	decisions := map[string]search.Decision{}
	data, err := a.db.Decisions(a.account)
	if err != nil {
		return op, err
	}
	if data != nil {
		if err = json.Unmarshal(data, &decisions); err != nil {
			return op, err
		}
	}
	for i, id := range choices {
		if id == "" {
			continue
		}
		r := a.rows[i]
		valid := false
		for _, c := range r.Candidates {
			if c.Track.ID == id && c.Origin != "pasted" && portable.Usable(c.Track) {
				valid = true
				break
			}
		}
		if !valid || r.Pending {
			return op, errors.New("Выбран неизвестный трек")
		}
		ids = append(ids, id)
		if r.Source.ID != "" && (r.Status != "auto" || r.Candidates[0].Track.ID != id) {
			d := decisions[r.Source.ID]
			d.Accepted = id
			delete(d.Rejected, id)
			decisions[r.Source.ID] = d
		}
	}
	if len(ids) == 0 {
		return op, errors.New("Выберите хотя бы одну запись")
	}
	c, err := a.client(ctx, 1, false)
	if err != nil {
		return op, err
	}
	items, err := a.writableHistory()
	if err != nil {
		return op, err
	}
	b, err := json.Marshal(decisions)
	if err != nil {
		return op, err
	}
	if err = a.db.SaveDecisions(a.account, b); err != nil {
		return op, err
	}
	op.When = time.Now().Format(time.RFC3339Nano)
	items = append([]Transfer{op}, items...)
	err = c.SaveNew(ctx, ids, func(fresh []string) error {
		items[0].Pending = fresh
		protectNewer(items)
		return writeFile(a.historyPath(), items)
	}, func(fresh []string, existing int) error {
		op.Added = append(op.Added, fresh...)
		op.Existing += existing
		items[0] = op
		if err := writeFile(a.historyPath(), items); err != nil {
			return err
		}
		runtime.EventsEmit(a.ctx, "progress", len(op.Added)+op.Existing, 0, "Сохраняем в Spotify")
		return nil
	})
	if err != nil {
		if disk, readErr := a.history(); readErr != nil || len(disk) > 0 && len(disk[0].Pending) > 0 {
			return op, errPending
		}
	}
	return op, err
}

func (a *App) Undo(when string) error {
	ctx, end, err := a.begin()
	if err != nil {
		return err
	}
	defer end()
	c, err := a.client(ctx, 1, false)
	if err != nil {
		return err
	}
	items, err := a.writableHistory()
	if err != nil {
		return err
	}
	for i := range items {
		t := &items[i]
		if t.When != when {
			continue
		}
		for len(t.Added) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			n := min(40, len(t.Added))
			t.Pending, t.Removing = t.Added[:n], true
			t.Added = t.Added[n:]
			if err := writeFile(a.historyPath(), items); err != nil {
				return err
			}
			if err := c.RemoveBatch(ctx, t.Pending); err != nil {
				return errPending
			}
			t.Pending, t.Removing = nil, false
			t.Removed += n
			if err = writeFile(a.historyPath(), items); err != nil {
				return errPending
			}
		}
		return nil
	}
	return errors.New("Нет такого переноса для подключённого аккаунта")
}

// A GET proves current membership, not who added a track. Never give Undo
// ownership of an ambiguous like or automatically repeat an uncertain DELETE.
func (a *App) Reconcile(when string) ([]Transfer, error) {
	ctx, end, err := a.begin()
	if err != nil {
		return nil, err
	}
	defer end()
	c, err := a.client(ctx, 1, false)
	if err != nil {
		return nil, err
	}
	items, err := a.history()
	if err != nil {
		return nil, err
	}
	for i := range items {
		t := &items[i]
		if t.When != when || len(t.Pending) == 0 {
			continue
		}
		found, err := c.ContainsBatch(ctx, t.Pending)
		if err != nil {
			return nil, err
		}
		for j, present := range found {
			if present {
				t.Unverified = append(t.Unverified, t.Pending[j])
			} else if t.Removing {
				t.Removed++
			}
		}
		t.Pending, t.Removing = nil, false
		if err := writeFile(a.historyPath(), items); err != nil {
			return nil, err
		}
		break
	}
	return items, nil
}
