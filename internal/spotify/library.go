package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Mutable library data must never use the catalog response cache.
func (c *Client) library(ctx context.Context, method string, ids []string) ([]bool, error) {
	return c.libraryRequest(ctx, method, ids, false)
}

func (c *Client) libraryRequest(ctx context.Context, method string, ids []string, refreshed bool) ([]bool, error) {
	if len(ids) == 0 || len(ids) > 40 {
		return nil, errors.New("ожидается от 1 до 40 треков")
	}
	uris := make([]string, len(ids))
	for i, id := range ids {
		if !validID.MatchString(id) {
			return nil, errors.New("неверный ID трека")
		}
		uris[i] = "spotify:track:" + id
	}
	path := "https://api.spotify.com/v1/me/library"
	if method == "GET" {
		path += "/contains"
	}
	req, err := http.NewRequestWithContext(ctx, method, path+"?uris="+url.QueryEscape(strings.Join(uris, ",")), nil)
	if err != nil {
		return nil, err
	}
	if l, err := c.deadline(ctx, "library"); err != nil {
		return nil, err
	} else if l != nil {
		return nil, l
	}
	if err := wait(ctx, time.Until(c.next)); err != nil {
		return nil, err
	}
	c.next = time.Now().Add(300 * time.Millisecond)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, requestError(ctx, err)
	}
	if res.StatusCode == 401 {
		res.Body.Close()
		if err := c.unauthorized(!refreshed); err != nil {
			return nil, err
		}
		if method != "GET" {
			return nil, errors.New("библиотека Spotify: HTTP 401")
		}
		return c.libraryRequest(ctx, method, ids, true)
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		l, err := c.limit("library", res, b)
		if err != nil {
			return nil, err
		}
		return nil, l
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("библиотека Spotify: HTTP %d", res.StatusCode)
	}
	if method != "GET" {
		return nil, nil
	}
	var flags []*bool
	if json.NewDecoder(res.Body).Decode(&flags) != nil || len(flags) != len(ids) {
		return nil, errors.New("неполный ответ о сохранённых треках")
	}
	var found []bool
	for _, v := range flags {
		if v == nil {
			return nil, errors.New("Spotify не подтвердил состояние библиотеки")
		}
		found = append(found, *v)
	}
	return found, nil
}

func (c *Client) ContainsBatch(ctx context.Context, ids []string) ([]bool, error) {
	return c.library(ctx, "GET", ids)
}

// Persist the intent before each PUT. A lost response must not be interpreted
// as evidence that Spotify rejected the batch.
func (c *Client) SaveNew(ctx context.Context, ids []string, prepare func([]string) error, commit func([]string, int) error) error {
	seen := map[string]bool{}
	var unique []string
	for _, id := range ids {
		if !validID.MatchString(id) {
			return errors.New("неверный ID трека")
		}
		if !seen[id] {
			unique = append(unique, id)
			seen[id] = true
		}
	}
	for end := len(unique); end > 0; {
		start := max(0, end-40)
		part := unique[start:end]
		flags, err := c.library(ctx, "GET", part)
		if err != nil {
			return err
		}
		var fresh []string
		for i := len(part) - 1; i >= 0; i-- {
			if !flags[i] {
				fresh = append(fresh, part[i])
			}
		}
		if len(fresh) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := prepare(fresh); err != nil {
				return err
			}
			if _, err = c.library(ctx, "PUT", fresh); err != nil {
				return err
			}
		}
		if err := commit(fresh, len(part)-len(fresh)); err != nil {
			return err
		}
		end = start
	}
	return nil
}

func (c *Client) RemoveBatch(ctx context.Context, ids []string) error {
	_, err := c.library(ctx, "DELETE", ids)
	return err
}
