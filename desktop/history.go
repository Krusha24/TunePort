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
	items, err := a.history()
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
	if err = writeFile(a.historyPath(), items); err != nil {
		return op, err
	}
	err = c.SaveNew(ctx, ids, func(fresh []string, existing int) error {
		op.Added = append(op.Added, fresh...)
		op.Existing += existing
		items[0] = op
		if err := writeFile(a.historyPath(), items); err != nil {
			return err
		}
		runtime.EventsEmit(a.ctx, "progress", len(op.Added)+op.Existing, 0, "Сохраняем в Spotify")
		return nil
	})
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
	items, err := a.history()
	if err != nil {
		return err
	}
	for i := range items {
		t := &items[i]
		if t.When != when {
			continue
		}
		for len(t.Added) > 0 {
			n := min(40, len(t.Added))
			if err := c.RemoveBatch(ctx, t.Added[:n]); err != nil {
				return err
			}
			t.Added = t.Added[n:]
			t.Removed += n
			if err = writeFile(a.historyPath(), items); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("Нет такого переноса для подключённого аккаунта")
}
