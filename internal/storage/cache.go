// Package storage stores temporary catalog responses, never OAuth tokens.
package storage

import (
	"context"
	"database/sql"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Cache struct {
	db         *sql.DB
	coverMu    sync.Mutex
	coverEpoch uint64
}

const trackKeys = `key GLOB 'spotify:*:/tracks/*'`
const trackCode = `CASE WHEN json_valid(CAST(value AS TEXT)) THEN upper(json_extract(CAST(value AS TEXT),'$.external_ids.isrc')) END`

func Open(path string) (*Cache, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=5000;
	CREATE TABLE IF NOT EXISTS cache (
		key TEXT PRIMARY KEY, value BLOB NOT NULL, expires INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS decisions (
		scope TEXT PRIMARY KEY, data BLOB NOT NULL
	);
	DELETE FROM cache WHERE expires <= unixepoch();
	CREATE INDEX IF NOT EXISTS cache_isrc ON cache (` + trackCode + `,key,expires) WHERE ` + trackKeys + `;`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Cache{db: db}, nil
}

// Only explicit decisions, never catalog responses, survive the cache TTL.
func (c *Cache) Decisions(scope string) ([]byte, error) {
	return c.DecisionsContext(context.Background(), scope)
}

func (c *Cache) DecisionsContext(ctx context.Context, scope string) ([]byte, error) {
	var b []byte
	err := c.db.QueryRowContext(ctx, "SELECT data FROM decisions WHERE scope=?", scope).Scan(&b)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return b, err
}

func (c *Cache) SaveDecisions(scope string, b []byte) error {
	_, err := c.db.Exec("INSERT OR REPLACE INTO decisions(scope,data) VALUES (?,?)", scope, b)
	return err
}

func (c *Cache) Close() error { return c.db.Close() }

// Catalog data shares a table with server-enforced retry deadlines.
const catalogKeys = `(key GLOB 'spotify:*' OR key GLOB 'https://*')`

func (c *Cache) CatalogSize() (count, bytes int64, err error) {
	err = c.db.QueryRow(`SELECT count(*),coalesce(sum(length(value)),0) FROM cache WHERE `+catalogKeys).Scan(&count, &bytes)
	return
}

func (c *Cache) ClearCatalog() error {
	_, err := c.db.Exec(`DELETE FROM cache WHERE ` + catalogKeys)
	return err
}

func (c *Cache) CoverSize() (count, bytes int64, err error) {
	err = c.db.QueryRow(`SELECT count(*),coalesce(sum(length(value)),0) FROM cache WHERE key GLOB 'cover:*'`).Scan(&count, &bytes)
	return
}

func (c *Cache) ClearCovers() error {
	c.coverMu.Lock()
	defer c.coverMu.Unlock()
	c.coverEpoch++
	_, err := c.db.Exec(`DELETE FROM cache WHERE key GLOB 'cover:*'`)
	return err
}

func (c *Cache) CoverEpoch() uint64 {
	c.coverMu.Lock()
	defer c.coverMu.Unlock()
	return c.coverEpoch
}

// A download started before ClearCovers must not repopulate the cache.
func (c *Cache) StoreCover(epoch uint64, key string, data []byte, expires time.Time) error {
	c.coverMu.Lock()
	defer c.coverMu.Unlock()
	if epoch != c.coverEpoch {
		return nil
	}
	return c.Set(key, data, expires)
}

// Trim in batches instead of scanning on every thumbnail write.
func (c *Cache) TrimCovers() error {
	_, err := c.db.Exec(`DELETE FROM cache WHERE rowid IN (
		SELECT rowid FROM (
			SELECT rowid, sum(length(value)) OVER (ORDER BY expires DESC,rowid DESC) AS total
			FROM cache WHERE key GLOB 'cover:img:*'
		) WHERE total > 67108864
	)`)
	return err
}

func (c *Cache) ClearDecisions(scope string) error {
	_, err := c.db.Exec(`DELETE FROM decisions WHERE scope=?`, scope)
	return err
}

func (c *Cache) VisitSearches(ctx context.Context, scope string, visit func([]byte) error) error {
	rows, err := c.db.QueryContext(ctx, `SELECT value FROM cache WHERE key GLOB ? AND expires>unixepoch() ORDER BY expires DESC,key`, "spotify:"+scope+":/search?*")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return err
		}
		if err := visit(b); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Track responses are scoped to one Spotify account and its current cache TTL.
func (c *Cache) TracksByISRC(ctx context.Context, scope, code string) ([][]byte, error) {
	rows, err := c.db.QueryContext(ctx, trackLookup, "spotify:"+scope+":/tracks/*", code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results [][]byte
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		results = append(results, b)
	}
	return results, rows.Err()
}

const trackLookup = `SELECT value FROM cache WHERE ` + trackKeys + ` AND key GLOB ? AND expires>unixepoch()
		AND ` + trackCode + `=? ORDER BY key`

func (c *Cache) Get(key string) ([]byte, error) {
	return c.GetContext(context.Background(), key)
}

func (c *Cache) GetContext(ctx context.Context, key string) ([]byte, error) {
	var data []byte
	err := c.db.QueryRowContext(ctx, "SELECT value FROM cache WHERE key=? AND expires>unixepoch()", key).Scan(&data)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	// SQLite can scan a zero-length BLOB as nil. Only a missing row is a miss.
	if err == nil && data == nil {
		return []byte{}, nil
	}
	return data, err
}

func (c *Cache) Set(key string, data []byte, expires time.Time) error {
	return c.SetContext(context.Background(), key, data, expires)
}

func (c *Cache) SetContext(ctx context.Context, key string, data []byte, expires time.Time) error {
	_, err := c.db.ExecContext(ctx, "INSERT OR REPLACE INTO cache(key,value,expires) VALUES (?,?,?)", key, data, expires.Unix())
	return err
}
