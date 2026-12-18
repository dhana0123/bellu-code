-- Saved approvals: one row per project, tool and pattern, written by an
-- allow-always reply. Settings: small app-wide values stored as JSON.
CREATE TABLE permission_rule (
  id           TEXT PRIMARY KEY,
  project_id   TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  tool         TEXT NOT NULL CHECK (length(tool) BETWEEN 1 AND 128),
  pattern      TEXT NOT NULL CHECK (length(pattern) BETWEEN 1 AND 4096),
  time_created INTEGER NOT NULL,
  time_updated INTEGER NOT NULL,
  UNIQUE (project_id, tool, pattern)
);
CREATE INDEX permission_rule_project ON permission_rule(project_id, tool);

CREATE TABLE app_setting (
  key          TEXT PRIMARY KEY,
  value        TEXT NOT NULL,
  time_updated INTEGER NOT NULL
);
