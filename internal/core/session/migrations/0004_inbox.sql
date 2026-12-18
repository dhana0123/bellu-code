-- Prompts and compaction requests waiting for a turn. Steer items join the
-- running turn at its next step boundary; queue items start a turn of their
-- own. Synthetic messages are written by the runtime, not typed by the user.
ALTER TABLE message ADD COLUMN synthetic INTEGER NOT NULL DEFAULT 0;

CREATE TABLE session_inbox (
  id           TEXT PRIMARY KEY,
  session_id   TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  seq          INTEGER NOT NULL,
  kind         TEXT NOT NULL CHECK (kind IN ('prompt','compact')),
  delivery     TEXT NOT NULL DEFAULT 'steer' CHECK (delivery IN ('steer','queue')),
  text         TEXT,
  agent        TEXT,
  status       TEXT NOT NULL CHECK (status IN ('pending','delivered','cancelled')),
  message_id   TEXT,
  time_created INTEGER NOT NULL,
  time_updated INTEGER NOT NULL,
  UNIQUE (session_id, seq)
);
CREATE INDEX session_inbox_pending ON session_inbox(session_id, status, seq);
