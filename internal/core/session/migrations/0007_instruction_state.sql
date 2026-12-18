-- Instruction state of a session. The baseline is taken at the first step and
-- shown at the start of every request; current holds what the model was last
-- told. Both are JSON arrays of {"key","hash"} in render order. Baseline
-- values are kept by hash so the baseline renders the same after a restart.
CREATE TABLE instruction_blob (
  hash  TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE session_instruction (
  session_id TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
  initial    TEXT NOT NULL,
  current    TEXT NOT NULL
);
-- One row per stored instruction update message: the current state right
-- after it. A committed revert that deletes the message drops the row, and
-- current falls back to the newest surviving row or to the baseline.
CREATE TABLE instruction_update (
  message_id TEXT PRIMARY KEY REFERENCES message(id) ON DELETE CASCADE,
  session_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  current    TEXT NOT NULL
);
CREATE INDEX instruction_update_session ON instruction_update(session_id);
