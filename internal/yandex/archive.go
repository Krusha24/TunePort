package yandex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"
	"github.com/yeka/zip"
)

const maxLikesSize = 32 << 20

var errArchive = errors.New("Не удалось открыть архив Яндекса. Проверьте пароль и целостность файла")

// Read only music/likes.json. Never extract archive paths to disk.
func readArchive(path, password string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errArchive
	}
	// Yandex ID can name an AES-encrypted ZIP file .7z.
	var magic [4]byte
	if _, err := f.ReadAt(magic[:], 0); err != nil {
		return nil, errArchive
	}
	if string(magic[:]) == "PK\x03\x04" {
		r, err := zip.NewReader(f, info.Size())
		if err != nil {
			return nil, errArchive
		}
		var likes *zip.File
		for _, entry := range r.File {
			if strings.ReplaceAll(entry.Name, `\`, `/`) != "music/likes.json" {
				continue
			}
			if likes != nil || entry.CompressedSize64 > maxLikesSize+1<<20 {
				return nil, errArchive
			}
			likes = entry
		}
		if likes == nil {
			return nil, errNoLikes
		}
		if likes.IsEncrypted() {
			likes.SetPassword(password)
		}
		return readLikesEntry(likes.UncompressedSize64, likes.Open)
	}
	if string(magic[:]) != "7z\xbc\xaf" {
		return nil, errArchive
	}
	r, err := sevenzip.NewReaderWithPassword(f, info.Size(), password)
	if err != nil {
		return nil, errArchive
	}
	var likes *sevenzip.File
	for _, entry := range r.File {
		if strings.ReplaceAll(entry.Name, `\`, `/`) != "music/likes.json" {
			continue
		}
		if likes != nil {
			return nil, errArchive
		}
		likes = entry
	}
	if likes == nil {
		return nil, errNoLikes
	}
	return readLikesEntry(likes.UncompressedSize, likes.Open)
}

var errNoLikes = errors.New("В архиве нет music/likes.json. Запросите в Яндекс ID данные сервиса «Музыка»")

func readLikesEntry(size uint64, open func() (io.ReadCloser, error)) ([]byte, error) {
	if size > maxLikesSize {
		return nil, errors.New("Список отметок превышает 32 МиБ")
	}
	stream, err := open()
	if err != nil {
		return nil, errArchive
	}
	defer stream.Close()
	b, err := io.ReadAll(io.LimitReader(stream, maxLikesSize+1))
	if err != nil || uint64(len(b)) != size || !json.Valid(b) {
		return nil, errArchive
	}
	return b, nil
}

type archiveLike struct {
	ID, Title string
	Timestamp time.Time
}

func archiveLikes(b []byte, keepRepeats bool) ([]archiveLike, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, errors.New("Не удалось прочитать список отметок Яндекса")
	}
	var likes []archiveLike
	for i := 0; dec.More(); i++ {
		var item struct {
			ID                     json.RawMessage
			Title, Type, Timestamp string
		}
		if dec.Decode(&item) != nil {
			return nil, errArchive
		}
		if strings.TrimSpace(item.Type) == "" {
			return nil, fmt.Errorf("Нет типа отметки в записи %d", i+1)
		}
		if item.Type != "own-track" && item.Type != "track" {
			continue
		}
		if len(likes) >= 100000 {
			return nil, errors.New("В архиве больше 100 000 отметок треков")
		}
		var id json.Number
		if json.Unmarshal(item.ID, &id) != nil || len(id) == 0 || len(id) > 20 || strings.Trim(string(id), "0123456789") != "" {
			return nil, fmt.Errorf("Некорректный ID трека в записи %d", i+1)
		}
		stamp, err := time.Parse(time.RFC3339Nano, item.Timestamp)
		if err != nil {
			return nil, fmt.Errorf("Некорректная дата добавления в записи %d", i+1)
		}
		likes = append(likes, archiveLike{string(id), item.Title, stamp})
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim(']') {
		return nil, errArchive
	}
	if len(likes) == 0 {
		return nil, errors.New("В архиве нет понравившихся треков")
	}
	sort.SliceStable(likes, func(i, j int) bool { return likes[i].Timestamp.After(likes[j].Timestamp) })
	if keepRepeats {
		return likes, nil
	}
	seen := map[string]bool{}
	out := likes[:0]
	for _, l := range likes {
		if !seen[l.ID] {
			out = append(out, l)
			seen[l.ID] = true
		}
	}
	return out, nil
}

func (c *Client) ImportArchive(ctx context.Context, path, password string, keepRepeats bool, progress func(int, int)) ([]Track, error) {
	b, err := readArchive(path, password)
	if err != nil {
		return nil, err
	}
	likes, err := archiveLikes(b, keepRepeats)
	if err != nil {
		return nil, err
	}
	refs := make([]Like, len(likes))
	for i, l := range likes {
		refs[i] = Like{ID: l.ID, Timestamp: l.Timestamp.UTC().Format(time.RFC3339Nano)}
	}
	rows, err := c.resolveProgress(ctx, refs, nil, progress)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Order = i + 1
		if rows[i].Title == "" {
			rows[i].Title = likes[i].Title
		}
	}
	return rows, nil
}
