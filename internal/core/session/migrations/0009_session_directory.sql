-- The working folder of a session switched to a git worktree. NULL means the
-- project folder.
ALTER TABLE session ADD COLUMN directory TEXT;
