-- Workspace snapshots of each assistant step and the files it changed.
ALTER TABLE message ADD COLUMN snapshot_start TEXT;
ALTER TABLE message ADD COLUMN snapshot_end   TEXT;
ALTER TABLE message ADD COLUMN changed_files  TEXT; -- JSON array of relative paths
