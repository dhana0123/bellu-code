-- Basic-source vulnerability lookup cache and per-asset lookup gaps.
-- Cache rows are keyed by source and are never deleted when the source changes.
CREATE TABLE vuln_lookup_cache (
  ecosystem  TEXT NOT NULL,
  name       TEXT NOT NULL,
  version    TEXT NOT NULL,
  source     TEXT NOT NULL CHECK (source IN ('basic','hosted','self_hosted')),
  fetched_at INTEGER NOT NULL,
  advisories TEXT NOT NULL,
  PRIMARY KEY (ecosystem, name, version, source)
);
CREATE TABLE vuln_gap (
  asset_id    TEXT NOT NULL,
  purl        TEXT NOT NULL,
  ecosystem   TEXT NOT NULL,
  name        TEXT NOT NULL,
  version     TEXT NOT NULL,
  cause       TEXT NOT NULL,
  source      TEXT NOT NULL,
  observed_at INTEGER NOT NULL,
  PRIMARY KEY (asset_id, purl)
);
