-- A claim marks a session whose turn is in flight. The owning process
-- renews the heartbeat while the turn runs; a claim whose heartbeat is old
-- belongs to a process that is gone and is resumed at the next start.
-- resumes counts the restarts of the current turn.
CREATE TABLE session_claim (
  session_id TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
  instance   TEXT NOT NULL,
  heartbeat  INTEGER NOT NULL,
  resumes    INTEGER NOT NULL DEFAULT 0
);
