package storage

import (
	"strings"
	"testing"
	"time"
)

func TestISRCIndexScopeAndExpiry(t *testing.T) {
	c, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, row := range []struct {
		key string
		ttl time.Duration
	}{
		{"spotify:a:/tracks/1", time.Hour}, {"spotify:a:/tracks/2", -time.Hour}, {"spotify:b:/tracks/3", time.Hour}, {"spotify:a:/search?q=x", time.Hour},
	} {
		if err := c.Set(row.key, []byte(`{"external_ids":{"isrc":"zzabc2600001"}}`), time.Now().Add(row.ttl)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := c.TracksByISRC("a", "ZZABC2600001")
	if err != nil || len(got) != 1 {
		t.Fatal(len(got), err)
	}
	var a, b, d int
	var plan string
	if err = c.db.QueryRow("EXPLAIN QUERY PLAN "+trackLookup, "spotify:a:/tracks/*", "ZZABC2600001").Scan(&a, &b, &d, &plan); err != nil || !strings.Contains(plan, "cache_isrc") {
		t.Fatal(plan, err)
	}
	if err = c.ClearCatalog(); err != nil {
		t.Fatal(err)
	}
	if rows, err := c.TracksByISRC("a", "ZZABC2600001"); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestClearCoversDuringDownload(t *testing.T) {
	c, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := c.CoverEpoch()
	add := func(epoch uint64, key string) {
		if err := c.StoreCover(epoch, key, []byte("data"), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	add(start, "cover:uri:1")
	if n, size, err := c.CoverSize(); err != nil || n != 1 || size != 4 {
		t.Fatal(n, size, err)
	}
	if err := c.ClearCovers(); err != nil {
		t.Fatal(err)
	}
	add(start, "cover:img:1")
	add(c.CoverEpoch(), "cover:img:2")
	if n, _, err := c.CoverSize(); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
