-- A reader's good/bad rating of an assistant message: at most one per
-- message, removed with the message or its session.
CREATE TABLE message_feedback (
  message_id   TEXT PRIMARY KEY REFERENCES message(id) ON DELETE CASCADE,
  session_id   TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  value        TEXT NOT NULL CHECK (value IN ('good','bad')),
  time_updated INTEGER NOT NULL
);
CREATE INDEX message_feedback_session ON message_feedback(session_id);
