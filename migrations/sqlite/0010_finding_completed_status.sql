-- Add the user-set 'completed' finding status. SQLite cannot alter a CHECK, so the
-- finding table is rebuilt with the same columns and indexes. Nothing references finding by foreign key.
CREATE TABLE finding_new (
  id              TEXT PRIMARY KEY,
  workspace_id    TEXT NOT NULL,
  kind            TEXT NOT NULL,
  body            TEXT NOT NULL CHECK (json_valid(body)),
  revisions       TEXT NOT NULL,
  cve_snapshot_id TEXT,
  verdict         TEXT,
  created_at      TEXT NOT NULL,
  category TEXT NOT NULL DEFAULT 'code_and_dependencies',
  rule_id TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '' CHECK (length(title) <= 256),
  description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 8192),
  severity TEXT NOT NULL DEFAULT 'info' CHECK (severity IN ('critical','high','medium','low','info')),
  status TEXT NOT NULL DEFAULT 'open'
    CHECK (status IN ('open','in_progress','resolved','ignored','accepted_risk','completed')),
  asset_id TEXT NOT NULL DEFAULT '',
  evidence_refs TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(evidence_refs)),
  first_seen TEXT NOT NULL DEFAULT '',
  last_seen TEXT NOT NULL DEFAULT '',
  resolved_at TEXT,
  source TEXT NOT NULL DEFAULT '',
  rule_pack_version TEXT NOT NULL DEFAULT '',
  occurrences INTEGER NOT NULL DEFAULT 1,
  risk_score REAL CHECK (risk_score IS NULL OR (risk_score >= 0 AND risk_score <= 100)),
  unmapped_severity INTEGER NOT NULL DEFAULT 0,
  snooze_reason TEXT CHECK (snooze_reason IS NULL OR length(snooze_reason) <= 1024),
  snooze_until TEXT
);
INSERT INTO finding_new (id, workspace_id, kind, body, revisions, cve_snapshot_id, verdict, created_at,
  category, rule_id, title, description, severity, status, asset_id, evidence_refs, first_seen, last_seen,
  resolved_at, source, rule_pack_version, occurrences, risk_score, unmapped_severity, snooze_reason, snooze_until)
  SELECT id, workspace_id, kind, body, revisions, cve_snapshot_id, verdict, created_at,
  category, rule_id, title, description, severity, status, asset_id, evidence_refs, first_seen, last_seen,
  resolved_at, source, rule_pack_version, occurrences, risk_score, unmapped_severity, snooze_reason, snooze_until
  FROM finding;
DROP TABLE finding;
ALTER TABLE finding_new RENAME TO finding;
CREATE INDEX finding_list_idx   ON finding (workspace_id, severity, status, last_seen DESC, id);
CREATE INDEX finding_cat_idx    ON finding (workspace_id, category, status, severity);
CREATE INDEX finding_asset_idx  ON finding (workspace_id, asset_id, source, status);
CREATE INDEX finding_snooze_idx ON finding (workspace_id, snooze_until) WHERE snooze_until IS NOT NULL;
