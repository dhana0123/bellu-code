-- Files the agent made for the user to look at (a page, a chart, a report).
-- The file bytes live on disk under the data folder; files_json lists them.
CREATE TABLE artifact (
  id            TEXT PRIMARY KEY,
  session_id    TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  title         TEXT NOT NULL,
  entry         TEXT NOT NULL,
  files_json    TEXT NOT NULL,
  version       INTEGER NOT NULL,
  time_created  INTEGER NOT NULL,
  time_updated  INTEGER NOT NULL
);
CREATE INDEX artifact_session ON artifact(session_id, time_created);
