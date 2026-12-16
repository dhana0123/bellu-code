CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL);

CREATE TABLE project (
  id            TEXT PRIMARY KEY,
  root          TEXT NOT NULL UNIQUE,
  name          TEXT NOT NULL,
  time_created  INTEGER NOT NULL
);

CREATE TABLE session (
  id            TEXT PRIMARY KEY,
  project_id    TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  parent_id     TEXT REFERENCES session(id) ON DELETE CASCADE,
  forked_from   TEXT,
  title         TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 256),
  agent         TEXT NOT NULL,
  provider_id   TEXT,
  model_id      TEXT,
  revert        TEXT,
  tokens_input  INTEGER NOT NULL DEFAULT 0,
  tokens_output INTEGER NOT NULL DEFAULT 0,
  cost          REAL    NOT NULL DEFAULT 0,
  time_created  INTEGER NOT NULL,
  time_updated  INTEGER NOT NULL
);
CREATE INDEX session_project_updated ON session(project_id, time_updated DESC, id DESC);

CREATE TABLE message (
  id             TEXT PRIMARY KEY,
  session_id     TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  seq            INTEGER NOT NULL,
  role           TEXT NOT NULL CHECK (role IN ('user','assistant')),
  turn_id        TEXT,
  agent          TEXT,
  provider_id    TEXT,
  model_id       TEXT,
  outcome        TEXT CHECK (outcome IN ('completed','aborted','failed')),
  error          TEXT,
  tokens_input   INTEGER,
  tokens_output  INTEGER,
  finish_reason  TEXT,
  time_created   INTEGER NOT NULL,
  time_completed INTEGER,
  UNIQUE (session_id, seq)
);

CREATE TABLE part (
  id            TEXT NOT NULL UNIQUE,
  message_id    TEXT NOT NULL REFERENCES message(id) ON DELETE CASCADE,
  session_id    TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  ordinal       INTEGER NOT NULL,
  type          TEXT NOT NULL CHECK (type IN ('text','reasoning','tool','attachment','compaction','finish')),
  call_id       TEXT,
  data          TEXT NOT NULL,
  time_created  INTEGER NOT NULL,
  time_updated  INTEGER NOT NULL,
  PRIMARY KEY (message_id, ordinal)
);
CREATE INDEX part_session ON part(session_id, message_id, ordinal);
