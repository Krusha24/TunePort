package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Mutable library data must never use the catalog response cache.
func (c *Client) library(ctx context.Context, method string, ids []string) ([]bool, error) {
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
	if err := wait(ctx, time.Until(c.next)); err != nil {
		return nil, err
	}
	c.next = time.Now().Add(300 * time.Millisecond)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, requestError(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return nil, &Limit{Until: retryAt(res.Header.Get("Retry-After"))}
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
