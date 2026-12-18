-- Prompts sent to a session later: once after a delay or at a time, every
-- interval, or on a cron expression. Times are unix milliseconds.
CREATE TABLE schedule (
  id            TEXT PRIMARY KEY,
  session_id    TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  name          TEXT NOT NULL DEFAULT '',
  when_json     TEXT NOT NULL,
  ends_json     TEXT,
  prompt        TEXT NOT NULL,
  status        TEXT NOT NULL CHECK (status IN ('active','paused','done')),
  next_due      INTEGER,
  ends_at       INTEGER,
  remaining     INTEGER,
  run_count     INTEGER NOT NULL DEFAULT 0,
  last_fired    INTEGER,
  last_outcome  TEXT NOT NULL DEFAULT '',
  last_error    TEXT NOT NULL DEFAULT '',
  time_created  INTEGER NOT NULL,
  time_updated  INTEGER NOT NULL
);
CREATE INDEX schedule_session ON schedule(session_id, time_created);
CREATE INDEX schedule_due ON schedule(status, next_due);
