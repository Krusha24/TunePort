package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const latestRelease = "https://api.github.com/repos/Krusha24/TunePort/releases/latest"

type UpdateResult struct {
	Status  string
	Version string
}

// Only accept stable, three-part versions that fit Windows file version fields.
func releaseNumbers(version string) []uint64 {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return nil
	}
	numbers := make([]uint64, 3)
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 16)
		if err != nil || strconv.FormatUint(n, 10) != part {
			return nil
		}
		numbers[i] = n
	}
	return numbers
}

func (a *App) CheckForUpdates(current string) UpdateResult {
	return checkRelease(a.ctx, current, http.DefaultTransport)
}

func checkRelease(ctx context.Context, current string, transport http.RoundTripper) UpdateResult {
	failed := UpdateResult{Status: "failed"}
	base, candidate, isRC := strings.Cut(current, "-rc.")
	installed := releaseNumbers(base)
	if installed == nil {
		return failed
	}
	if isRC {
		n, err := strconv.ParseUint(candidate, 10, 16)
		if err != nil || n == 0 || n == 65535 || strconv.FormatUint(n, 10) != candidate {
			return failed
		}
	}
	// This request is independent of Spotify authentication and transfer jobs.
	client := http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestRelease, nil)
	if err != nil {
		return failed
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "TunePort")
	resp, err := client.Do(req)
	if err != nil {
		return failed
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return UpdateResult{Status: "unavailable"}
	case http.StatusTooManyRequests:
		return UpdateResult{Status: "limited"}
	case http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" {
			return UpdateResult{Status: "limited"}
		}
		return failed
	case http.StatusOK:
	default:
		return failed
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	const maxSize = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil || len(body) > maxSize || json.Unmarshal(body, &release) != nil {
		return failed
	}
	if release.Draft || release.Prerelease {
		return UpdateResult{Status: "unavailable"}
	}
	version, ok := strings.CutPrefix(release.Tag, "v")
	latest := releaseNumbers(version)
	if !ok || latest == nil {
		return failed
	}
	if cmp := slices.Compare(latest, installed); cmp > 0 || (cmp == 0 && isRC) {
		return UpdateResult{Status: "available", Version: version}
	}
	return UpdateResult{Status: "current"}
}
