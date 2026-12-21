package vulnsource

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// CacheEntry is one stored lookup answer. Advisories is a JSON array and is
// "[]" for a package that was checked and found clean. FetchedAt is epoch ms.
type CacheEntry struct {
	Ecosystem  string
	Name       string
	Version    string
	Source     string
	FetchedAt  int64
	Advisories json.RawMessage
}

// GapRow is one persisted lookup gap. ObservedAt is epoch ms.
type GapRow struct {
	AssetID    string
	Purl       string
	Ecosystem  string
	Name       string
	Version    string
	Cause      string
	Source     string
	ObservedAt int64
}

// Cache persists lookup answers and gaps in bellu.db.
type Cache struct{ db *sql.DB }

// NewCache wraps a database opened with session.Open.
func NewCache(db *sql.DB) *Cache { return &Cache{db: db} }

// Get returns the entry for the key and source, or ok=false when none exists.
// It never filters by age; the caller decides freshness.
func (c *Cache) Get(ctx context.Context, ecosystem, name, version, source string) (CacheEntry, bool, error) {
	e := CacheEntry{Ecosystem: ecosystem, Name: name, Version: version, Source: source}
	var adv string
	err := c.db.QueryRowContext(ctx,
		`SELECT fetched_at, advisories FROM vuln_lookup_cache WHERE ecosystem=? AND name=? AND version=? AND source=?`,
		ecosystem, name, version, source).Scan(&e.FetchedAt, &adv)
	if errors.Is(err, sql.ErrNoRows) {
		return CacheEntry{}, false, nil
	}
	if err != nil {
		return CacheEntry{}, false, fmt.Errorf("vulnsource: cache get: %w", err)
	}
	e.Advisories = json.RawMessage(adv)
	return e, true, nil
}

// Upsert stores the entry, replacing any row with the same key and source.
// Nil or empty Advisories is stored as "[]".
func (c *Cache) Upsert(ctx context.Context, e CacheEntry) error {
	adv := string(e.Advisories)
	if adv == "" {
		adv = "[]"
	}
	_, err := c.db.ExecContext(ctx,
		`INSERT INTO vuln_lookup_cache (ecosystem, name, version, source, fetched_at, advisories)
		 VALUES (?,?,?,?,?,?)
		 ON CONFLICT (ecosystem, name, version, source)
		 DO UPDATE SET fetched_at=excluded.fetched_at, advisories=excluded.advisories`,
		e.Ecosystem, e.Name, e.Version, e.Source, e.FetchedAt, adv)
	if err != nil {
		return fmt.Errorf("vulnsource: cache upsert: %w", err)
	}
	return nil
}

// ReplaceGaps atomically replaces all gaps of an asset with gaps (which may be
// empty). The AssetID of each row is set to assetID.
func (c *Cache) ReplaceGaps(ctx context.Context, assetID string, gaps []GapRow) (err error) {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("vulnsource: replace gaps: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, `DELETE FROM vuln_gap WHERE asset_id=?`, assetID); err != nil {
		return fmt.Errorf("vulnsource: replace gaps: %w", err)
	}
	for _, g := range gaps {
		if _, err = tx.ExecContext(ctx,
			`INSERT INTO vuln_gap (asset_id, purl, ecosystem, name, version, cause, source, observed_at)
			 VALUES (?,?,?,?,?,?,?,?)
			 ON CONFLICT (asset_id, purl) DO UPDATE SET ecosystem=excluded.ecosystem, name=excluded.name,
			   version=excluded.version, cause=excluded.cause, source=excluded.source, observed_at=excluded.observed_at`,
			assetID, g.Purl, g.Ecosystem, g.Name, g.Version, g.Cause, g.Source, g.ObservedAt); err != nil {
			return fmt.Errorf("vulnsource: replace gaps: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("vulnsource: replace gaps: %w", err)
	}
	return nil
}

// Gaps lists the stored gaps of an asset ordered by purl.
func (c *Cache) Gaps(ctx context.Context, assetID string) ([]GapRow, error) {
	rows, err := c.db.QueryContext(ctx,
		`SELECT purl, ecosystem, name, version, cause, source, observed_at FROM vuln_gap WHERE asset_id=? ORDER BY purl`, assetID)
	if err != nil {
		return nil, fmt.Errorf("vulnsource: gaps: %w", err)
	}
	defer rows.Close()
	var out []GapRow
	for rows.Next() {
		g := GapRow{AssetID: assetID}
		if err := rows.Scan(&g.Purl, &g.Ecosystem, &g.Name, &g.Version, &g.Cause, &g.Source, &g.ObservedAt); err != nil {
			return nil, fmt.Errorf("vulnsource: gaps: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
