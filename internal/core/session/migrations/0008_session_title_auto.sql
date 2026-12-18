-- title_auto is 1 while a top-level session still has its default title,
-- so the runtime may replace it with a generated one. A rename clears it.
ALTER TABLE session ADD COLUMN title_auto INTEGER NOT NULL DEFAULT 0;
UPDATE session SET title_auto = 1 WHERE parent_id IS NULL AND title LIKE 'New session – %';
