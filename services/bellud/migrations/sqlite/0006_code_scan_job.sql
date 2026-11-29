-- Add the 'code' scan kind and the code scan job stats (cost, reviewed,
-- unverified, Foxguard version). SQLite cannot alter a CHECK, so the table is rebuilt.
CREATE TABLE scan_job_new (
  id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('sbom','vulnerability','misconfiguration','secret','posture','data_classification','ai_inventory','code')),
  target_type TEXT NOT NULL, target_id TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('queued','running','succeeded','failed','cancelled','skipped_unchanged')),
  reason TEXT, queued_at TEXT NOT NULL, started_at TEXT, ended_at TEXT,
  created_count INTEGER NOT NULL DEFAULT 0, updated_count INTEGER NOT NULL DEFAULT 0, resolved_count INTEGER NOT NULL DEFAULT 0,
  content_digest TEXT, scanner_versions TEXT NOT NULL DEFAULT '{}', rule_pack_versions TEXT NOT NULL DEFAULT '{}',
  duration_ms INTEGER,
  cost_usd REAL NOT NULL DEFAULT 0, reviewed_count INTEGER NOT NULL DEFAULT 0, unverified_count INTEGER NOT NULL DEFAULT 0,
  foxguard_version TEXT
);
INSERT INTO scan_job_new (id, workspace_id, kind, target_type, target_id, status, reason, queued_at, started_at, ended_at,
  created_count, updated_count, resolved_count, content_digest, scanner_versions, rule_pack_versions, duration_ms)
  SELECT id, workspace_id, kind, target_type, target_id, status, reason, queued_at, started_at, ended_at,
  created_count, updated_count, resolved_count, content_digest, scanner_versions, rule_pack_versions, duration_ms FROM scan_job;
DROP TABLE scan_job;
ALTER TABLE scan_job_new RENAME TO scan_job;
CREATE INDEX scan_job_queue_idx  ON scan_job (workspace_id, status, queued_at);
CREATE INDEX scan_job_target_idx ON scan_job (workspace_id, target_type, target_id, kind, status, ended_at DESC);
