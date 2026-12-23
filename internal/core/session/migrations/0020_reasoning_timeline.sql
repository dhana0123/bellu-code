-- Reasoning effort per user message and inbox item (off|low|medium|high,
-- NULL: none), notice metadata (JSON session.Notice) of synthetic user
-- messages, and part secrets (JSON session.PartSecret, never published).
ALTER TABLE message ADD COLUMN reasoning_effort TEXT;
ALTER TABLE message ADD COLUMN notice TEXT;
ALTER TABLE session_inbox ADD COLUMN reasoning_effort TEXT;
ALTER TABLE session_inbox ADD COLUMN notice TEXT;

-- Rebuild part to allow the 'notice' type and add the secret column.
-- No table references part, so the rebuild keeps foreign keys intact.
CREATE TABLE part_new (
  id            TEXT NOT NULL UNIQUE,
  message_id    TEXT NOT NULL REFERENCES message(id) ON DELETE CASCADE,
  session_id    TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  ordinal       INTEGER NOT NULL,
  type          TEXT NOT NULL CHECK (type IN ('text','reasoning','tool','attachment','compaction','finish','notice')),
  call_id       TEXT,
  data          TEXT NOT NULL,
  time_created  INTEGER NOT NULL,
  time_updated  INTEGER NOT NULL,
  secret        TEXT,
  PRIMARY KEY (message_id, ordinal)
);
INSERT INTO part_new (id, message_id, session_id, ordinal, type, call_id, data, time_created, time_updated)
  SELECT id, message_id, session_id, ordinal, type, call_id, data, time_created, time_updated FROM part;
DROP TABLE part;
ALTER TABLE part_new RENAME TO part;
CREATE INDEX part_session ON part(session_id, message_id, ordinal);
