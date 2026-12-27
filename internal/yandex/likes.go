// Package yandex reads collection metadata using the unofficial Music API.
package yandex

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

type Like struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
}

type Client struct {
	token string
	http  *http.Client
}

func NewClient(token string) *Client {
	return &Client{
		token: token,
		http: &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Likes preserves the server's order and returns every reference, even if
// the catalog no longer has metadata for a particular recording.
func (c *Client) Likes(ctx context.Context) ([]Like, error) {
	if c.token == "" {
		return nil, errors.New("требуется авторизация в Яндекс Музыке")
	}
	var status struct {
		Account struct {
			UID json.Number `json:"uid"`
		} `json:"account"`
	}
	if err := c.get(ctx, "/account/status", &status); err != nil {
		return nil, fmt.Errorf("аккаунт: %w", err)
	}
	uid, err := status.Account.UID.Int64()
	if err != nil || uid <= 0 {
		return nil, errors.New("в ответе нет корректного ID аккаунта")
	}
	var result struct {
		Library struct {
			Tracks []struct {
				ID        json.Number `json:"id"`
				Timestamp string      `json:"timestamp"`
			} `json:"tracks"`
		} `json:"library"`
	}
	path := fmt.Sprintf("/users/%d/likes/tracks?if-modified-since-revision=0", uid)
	if err := c.get(ctx, path, &result); err != nil {
		return nil, fmt.Errorf("лайки: %w", err)
	}
	if result.Library.Tracks == nil {
		return nil, errors.New("в ответе нет списка лайков")
	}
	likes := make([]Like, len(result.Library.Tracks))
	for i, track := range result.Library.Tracks {
		if track.ID == "" {
			return nil, fmt.Errorf("нет ID у записи №%d", i+1)
		}
		likes[i] = Like{ID: track.ID.String(), Timestamp: track.Timestamp}
	}
	return likes, nil
}

func (c *Client) get(ctx context.Context, path string, result any) error {
	return c.request(ctx, path, nil, result)
}

func (c *Client) request(ctx context.Context, path string, form url.Values, result any) error {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.music.yandex.net"+path, body)
	if err != nil {
		return err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "OAuth "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("Не удалось связаться с Яндекс Музыкой. Проверьте подключение и повторите попытку")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		return errors.New("Яндекс не разрешил доступ. Проверьте права приложения или доступность плейлиста по ссылке")
	case 404, 410:
		return errors.New("список не найден, удалён или недоступен по ссылке")
	case 429:
		return errors.New("Яндекс ограничил частоту запросов. Повторите позже")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Яндекс Музыка: HTTP %d", resp.StatusCode)
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (32<<20)+1))
	if err != nil || len(data) > 32<<20 || json.Unmarshal(data, &envelope) != nil || len(envelope.Result) == 0 || string(envelope.Result) == "null" {
		return errors.New("Яндекс вернул неполные данные. Повторите попытку позже.")
	}
	return json.Unmarshal(envelope.Result, result)
}
