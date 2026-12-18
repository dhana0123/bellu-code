-- Background subagent children whose result is still owed to the parent.
-- A row is removed when the result is delivered or the parent stops the
-- child; deleting either session removes it. After a restart the rows say
-- which children to resume and report back.
CREATE TABLE background_child (
  session_id   TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
  parent_id    TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  agent        TEXT NOT NULL,
  time_created INTEGER NOT NULL
);
CREATE INDEX background_child_parent ON background_child(parent_id);
