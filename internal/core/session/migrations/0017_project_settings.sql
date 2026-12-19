-- Project settings: an optional colour, the last time a session started in
-- the project, and a close marker. A closed project keeps its sessions.
ALTER TABLE project ADD COLUMN color       TEXT    NOT NULL DEFAULT '';
ALTER TABLE project ADD COLUMN last_used   INTEGER NOT NULL DEFAULT 0;
ALTER TABLE project ADD COLUMN time_closed INTEGER;
CREATE INDEX project_open_recent ON project(time_closed, last_used DESC);
