-- Scan_Roots: the project directories bellud scans with bellu-scan (Req 33.10,
-- 33.11, 34). A row survives restarts; removing a root deletes the row but never
-- touches findings (Req 34.8). The last_* columns hold the latest project scan
-- for the Scanners page and the digest of the last successful scan for the
-- skip check (Req 33.6).
CREATE TABLE scan_root (
  workspace_id TEXT NOT NULL,
  path TEXT NOT NULL,                          -- absolute, cleaned directory
  source TEXT NOT NULL DEFAULT 'api' CHECK (source IN ('api','env','user')),
  added_at TEXT NOT NULL,
  last_status TEXT NOT NULL DEFAULT 'never' CHECK (last_status IN ('never','queued','running','succeeded','failed')),
  last_scan_id TEXT,
  last_started_at TEXT,
  last_ended_at TEXT,
  last_error TEXT,                             -- key-scrubbed summary of the last failure
  last_digest TEXT,                            -- content digest of the last SUCCEEDED scan
  last_report TEXT NOT NULL DEFAULT '{}',      -- JSON: tool versions, per-engine status, data source, severity counts
  PRIMARY KEY (workspace_id, path)
) WITHOUT ROWID;
