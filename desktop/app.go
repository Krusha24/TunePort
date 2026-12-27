package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"tuneport/internal/portable"
	"tuneport/internal/search"
	"tuneport/internal/spotify"
	"tuneport/internal/storage"
	"tuneport/internal/yandex"
)

type App struct {
	english           atomic.Bool
	imported          []json.RawMessage
	collectionID      string
	pickSequence      int
	ctx               context.Context
	dir               string
	active            string
	db                *storage.Cache
	work              sync.Mutex
	auth              sync.Mutex
	mu                sync.Mutex
	cancel            context.CancelFunc
	session           context.CancelFunc
	expired           bool
	http              *http.Client
	clientID, account string
	rows              []search.Result
	offline           bool
}

func (a *App) SetLanguage(language string) {
	a.english.Store(language == "en")
}

func (a *App) text(ru, en string) string {
	if a.english.Load() {
		return en
	}
	return ru
}

type Settings struct {
	SessionOnly            bool
	KeepDuplicates         bool
	ClientID, Mode         string
	Budget                 int
	Catalogs, Manual, Wait bool
}

func (a *App) Settings() Settings {
	s := Settings{ClientID: os.Getenv("SPOTIFY_CLIENT_ID"), Mode: "balanced", Budget: 100}
	if b, err := os.ReadFile(filepath.Join(a.dir, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func writeFile(path string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeBytes(path, b)
}

func writeBytes(path string, b []byte) error {
	return writeBytesContext(context.Background(), path, b)
}

func writeBytesContext(ctx context.Context, path string, b []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tuneport-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

var clientIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
var errClientID = errors.New("Проверьте Client ID Spotify: нужны 32 символа, цифры и буквы A–F.")

func validateSettings(s Settings) error {
	if s.ClientID != "" && !clientIDPattern.MatchString(s.ClientID) {
		return errClientID
	}
	if s.Budget < 2 || s.Budget > 20000 {
		return errors.New("Бюджет: от 2 до 20 000 запросов")
	}
	if s.Mode != "balanced" && s.Mode != "full" && s.Mode != "economy" {
		return errors.New("Неизвестный режим")
	}
	return nil
}

func (a *App) SaveSettings(s Settings) error {
	if err := validateSettings(s); err != nil {
		return err
	}
	return writeFile(filepath.Join(a.dir, "settings.json"), s)
}

func (a *App) begin() (context.Context, func(), error) {
	if !a.work.TryLock() {
		return nil, nil, errors.New("Дождитесь завершения текущей операции")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.mu.Lock()
	a.cancel = cancel
	a.mu.Unlock()
	return ctx, func() {
		cancel()
		if a.expired {
			rows := a.rows
			a.endSession()
			a.rows, a.offline = rows, true
			runtime.EventsEmit(a.ctx, "spotify-expired")
		}
		a.mu.Lock()
		a.cancel = nil
		a.mu.Unlock()
		a.work.Unlock()
	}, nil
}

func (a *App) Cancel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
}

type LibraryTrack struct {
	search.Source
	CoverURI  string `json:"coverUri,omitempty"`
	Available *bool  `json:"available,omitempty"`
}

// CoverURIs fills gaps in older exports without re-importing the collection.
func (a *App) CoverURIs(ids []string) (map[string]string, error) {
	if len(ids) > 40 {
		return nil, errors.New("Слишком много обложек за один запрос")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
	defer cancel()
	covers := make(map[string]string, len(ids))
	epoch := a.db.CoverEpoch()
	var missing []string
	for _, id := range ids {
		if len(id) > 20 {
			return nil, errors.New("Неверный ID трека")
		}
		if b, _ := a.db.Get("cover:uri:" + id); len(b) != 0 {
			covers[id] = string(b)
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return covers, nil
	}
	rows, err := yandex.NewClient("").Lookup(ctx, missing)
	if err != nil {
		if len(covers) > 0 {
			return covers, nil
		}
		return nil, err
	}
	for _, row := range rows {
		covers[row.ID] = row.CoverURI
		if row.CoverURI != "" {
			_ = a.db.StoreCover(epoch, "cover:uri:"+row.ID, []byte(row.CoverURI), time.Now().Add(24*time.Hour))
		}
	}
	return covers, nil
}

func (a *App) ImportArchive(password string, keepRepeats bool) (*Collection, error) {
	ctx, end, err := a.begin()
	if err != nil {
		return nil, err
	}
	defer end()
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: a.text("Открыть архив Яндекс ID", "Open Yandex ID archive"), Filters: []runtime.FileFilter{{DisplayName: a.text("Архив Яндекс ID", "Yandex ID archive"), Pattern: "*.7z;*.zip"}}})
	if err != nil || path == "" {
		return nil, err
	}
	tracks, err := yandex.NewClient("").ImportArchive(ctx, path, password, keepRepeats, func(done, total int) {
		runtime.EventsEmit(a.ctx, "archive-progress", done, total)
	})
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(tracks)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return a.finishImport(ctx, b)
}

func (a *App) Import(link string) (*Collection, error) {
	ctx, end, err := a.begin()
	if err != nil {
		return nil, err
	}
	defer end()
	var b []byte
	if link == "" {
		path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: a.text("Открыть коллекцию", "Open collection"), Filters: []runtime.FileFilter{{DisplayName: a.text("Экспорт TunePort", "TunePort export"), Pattern: "*.json"}}})
		if path == "" || err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, errors.New("Не удалось открыть файл коллекции")
		}
		defer f.Close()
		b, err = decodeCollection(ctx, f)
		if err != nil {
			return nil, err
		}
	} else {
		tracks, err := yandex.NewClient("").Playlist(ctx, link)
		if err != nil {
			return nil, err
		}
		b, err = json.Marshal(tracks)
		if err != nil {
			return nil, err
		}
	}
	return a.finishImport(ctx, b)
}

func (a *App) finishImport(ctx context.Context, b []byte) (*Collection, error) {
	collection, err := a.commitCollection(ctx, b, false)
	if err != nil {
		return nil, err
	}
	a.active = ""
	a.rows = nil
	return collection, nil
}

func (a *App) client(ctx context.Context, budget int, wait bool) (*spotify.Client, error) {
	if a.http == nil {
		return nil, errors.New("Сначала подключите Spotify")
	}
	var pause func(*spotify.Limit)
	if wait {
		pause = func(l *spotify.Limit) {
			runtime.EventsEmit(a.ctx, "spotify-wait", l.Until.Add(time.Second).UnixMilli(), l.Quota)
		}
	}
	c, err := spotify.ConnectWithPause(ctx, a.http, a.db, a.clientID, budget, pause)
	if err != nil {
		return nil, err
	}
	if c.CacheScope() != a.account {
		return nil, errors.New("Аккаунт изменился. Подключите Spotify заново")
	}
	return c, nil
}

type SearchState struct {
	JobID                 string
	Choices, Marks        []string
	Rows                  []search.Result
	Complete, Calls, Hits int
	Notice                string
	Paused                bool
	BudgetReached         bool
	RetryAt               string
}

type searchProgress struct {
	Index, Auto, Review, Missing, Calls, Hits, Seconds int
	Refining                                           bool
	Restored, Pending                                  int
}

func (p searchProgress) estimate(total int, elapsed time.Duration) int {
	n := p.done() - p.Restored
	if n < 5 || elapsed < 3*time.Second || p.done() >= total {
		return 0
	}
	return max(1, int(elapsed.Seconds()*float64(total-p.done())/float64(n)))
}

func (p *searchProgress) count(r search.Result) {
	if r.Pending || r.Status == "" {
		return
	}
	switch {
	case r.Status == "auto":
		p.Auto++
	case len(r.Candidates) > 0:
		p.Review++
	default:
		p.Missing++
	}
}

func (p searchProgress) done() int { return p.Auto + p.Review + p.Missing }

type savedRow struct {
	Index  int
	Result search.Result
}

func restore(path string, src []search.Source, rows []search.Result) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(nil, portable.MaxLine+2)
	for scan.Scan() {
		var item savedRow
		if json.Unmarshal(scan.Bytes(), &item) != nil || item.Index < 0 || item.Index >= len(src) || item.Result.Source != src[item.Index] {
			continue
		}
		rows[item.Index] = item.Result
	}
	return scan.Err()
}

func openCheckpoint(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && info.Size() > 0 {
		var last [1]byte
		if _, err = f.ReadAt(last[:], info.Size()-1); err == nil && last[0] != '\n' {
			_, err = f.WriteString("\n")
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (a *App) Search(src []search.Source, s Settings, resume string) (SearchState, error) {
	var state SearchState
	if len(src) == 0 {
		return state, errors.New("Выберите треки для поиска")
	}
	ctx, end, err := a.begin()
	if err != nil {
		return state, err
	}
	defer end()
	// Resumed searches may use older matching options than the user's defaults.
	if err = validateSettings(s); err != nil {
		return state, err
	}
	c, err := a.client(ctx, s.Budget, s.Wait)
	if err != nil {
		return state, err
	}
	e := search.New(c, nil, s.Manual, src)
	e.Mode = s.Mode
	if s.Catalogs {
		e.Catalogs = search.NewCatalogs(a.db)
	}
	data, err := a.db.DecisionsContext(ctx, a.account)
	if err != nil {
		return state, err
	}
	if data != nil {
		if err = json.Unmarshal(data, &e.Decisions); err != nil {
			return state, err
		}
	}
	id, err := a.searchID(src, s, resume)
	if err != nil {
		return state, err
	}
	var decisions edits
	if resume != "" {
		if err := a.readLocal(id, ".edits", &decisions); err != nil && !errors.Is(err, os.ErrNotExist) {
			return state, err
		}
	} else if err := writeFile(a.localPath(id, ".edits"), edits{Duplicates: s.KeepDuplicates}); err != nil {
		return state, err
	}
	state.JobID = id
	path := a.localPath(id, ".jsonl")
	rows := make([]search.Result, len(src))
	if err = restore(path, src, rows); err != nil {
		return state, err
	}
	f, err := openCheckpoint(path)
	if err != nil {
		return state, err
	}
	defer f.Close()
	var line bytes.Buffer
	enc := json.NewEncoder(&line)
	enc.SetEscapeHTML(false)
	var progress searchProgress
	for _, r := range rows {
		progress.count(r)
		if r.Pending {
			progress.Pending++
		}
	}
	progress.Restored = progress.done()
	started, priorWait := time.Now(), c.Waited
	entry := LocalEntry{ID: id, Kind: "job", Title: src[0].Title, Total: len(src), Complete: progress.Restored}
	if err := a.record(entry, localData{Source: src, Account: a.account, Mode: s.Mode, Manual: s.Manual, Catalogs: s.Catalogs}); err != nil {
		return state, err
	}
	var last time.Time
	// Coalesce fast cache hits, but still publish the latest track if it
	// blocks on a network request. Drain the timer before returning results.
	var delayed *time.Timer
	sent := make(chan struct{})
	flush := func() {
		if delayed != nil && !delayed.Stop() {
			<-sent
		}
		delayed = nil
	}
	defer flush()
	var previous search.Result
	e.OnTrack = func(i int, refining bool) {
		previous = rows[i]
		flush()
		delay := 100*time.Millisecond - time.Since(last)
		sameStage := refining == progress.Refining
		progress.Index, progress.Refining = i, refining
		progress.Calls, progress.Hits = c.Calls, c.Hits
		progress.Seconds = progress.estimate(len(src), time.Since(started)-(c.Waited-priorWait))
		snapshot := progress
		emit := func() {
			runtime.EventsEmit(a.ctx, "search-progress", snapshot)
			last = time.Now()
		}
		if delay > 0 && sameStage {
			delayed = time.AfterFunc(delay, func() {
				emit()
				sent <- struct{}{}
			})
		} else {
			emit()
		}
	}
	beforeWait := func() {
		flush()
		progress.Calls, progress.Hits = c.Calls, c.Hits
		runtime.EventsEmit(a.ctx, "search-progress", progress)
	}
	c.OnShortWait = func(until time.Time) {
		beforeWait()
		runtime.EventsEmit(a.ctx, "spotify-wait", until.UnixMilli(), false)
	}
	if notify := c.OnPause; notify != nil {
		c.OnPause = func(l *spotify.Limit) {
			beforeWait()
			notify(l)
		}
	}
	err = e.Batch(ctx, src, rows, func(i int, r search.Result) (saveErr error) {
		defer func() {
			if saveErr != nil {
				rows[i] = previous
			}
		}()
		line.Reset()
		if err := enc.Encode(savedRow{i, r}); err != nil {
			return err
		}
		if line.Len()-1 > portable.MaxLine {
			return errors.New("Размер одной записи превышает 4 МиБ")
		}
		if _, err := f.Write(line.Bytes()); err != nil {
			return err
		}
		progress.count(r)
		if r.Pending {
			progress.Pending++
		} else if progress.Refining {
			progress.Pending--
		}
		return nil
	})
	state.Complete = progress.done()
	entry.When, entry.Complete = time.Now().UTC().Format(time.RFC3339Nano), state.Complete
	if saveErr := writeFile(a.localPath(id, ".meta"), entry); saveErr != nil {
		return state, saveErr
	}
	if err != nil {
		state.Notice = err.Error()
		if errors.Is(err, context.Canceled) {
			state.Paused = true
			state.Notice = "Поиск приостановлен"
		}
		if errors.Is(err, spotify.ErrBudget) {
			state.BudgetReached = true
			state.Notice = "Достигнут лимит запросов на запуск в TunePort. Продолжите поиск с новым лимитом."
		}
		var limit *spotify.Limit
		if errors.As(err, &limit) {
			state.RetryAt = limit.Until.Format(time.RFC3339Nano)
			state.Notice = "Spotify временно ограничил запросы. Прогресс сохранён."
			if state.BudgetReached {
				state.Notice = "Лимит запуска исчерпан. Продолжите поиск после снятия ограничения Spotify."
			}
		}
	}
	state.Rows = search.SortedResults(rows)
	view := SavedReview{Rows: state.Rows}
	view.applyChoices(id, decisions)
	state.Marks, state.Choices = view.Marks, view.Choices
	state.Calls, state.Hits = c.Calls, c.Hits
	a.rows = state.Rows
	a.active = id
	a.offline = false
	return state, nil
}

func (a *App) searchID(src []search.Source, s Settings, resume string) (string, error) {
	if resume != "" {
		if a.resumeID(src, s, "") != resume {
			return "", errors.New("Обновите результаты поиска")
		}
		return resume, nil
	}
	var nonce [32]byte
	rand.Read(nonce[:])
	return fmt.Sprintf("job-%x", nonce), nil
}

func (a *App) Export(src []search.Source) (string, error) {
	a.work.Lock()
	defer a.work.Unlock()
	var selected []yandex.Track
	for _, s := range src {
		if s.Order < 1 || s.Order > len(a.imported) {
			return "", errors.New("Коллекция изменилась")
		}
		var t yandex.Track
		if err := json.Unmarshal(a.imported[s.Order-1], &t); err != nil {
			return "", errors.New("Не удалось прочитать трек из коллекции")
		}
		cleanTrack(&t)
		selected = append(selected, t)
	}
	data, err := encodeCollection(selected)
	if err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: a.text("Экспорт коллекции", "Export collection"), DefaultFilename: "TunePort.json"})
	if path == "" || err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		return "", errors.New("Ожидается расширение .json")
	}
	return path, writeBytes(path, data)
}

func (a *App) OpenTrack(id string) {
	link := "https://open.spotify.com/track/" + id
	if id != "" && search.TrackID(link) == id {
		runtime.BrowserOpenURL(a.ctx, link)
	}
}
