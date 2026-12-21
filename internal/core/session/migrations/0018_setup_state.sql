-- First-run setup choices. One global row shared by every project and client.
-- Step completion is derived on read; only the user's choices are stored.
CREATE TABLE setup_state (
  id            INTEGER PRIMARY KEY CHECK (id = 1),
  intel_skipped INTEGER NOT NULL DEFAULT 0,
  finished_at   INTEGER,
  dismissed_at  INTEGER
);
INSERT INTO setup_state (id) VALUES (1);
