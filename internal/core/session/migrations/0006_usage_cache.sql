-- Prompt cache usage. A message records the cache tokens of its response and
-- its cost; the session keeps running totals next to its input and output
-- totals.
ALTER TABLE message ADD COLUMN tokens_cache_read  INTEGER;
ALTER TABLE message ADD COLUMN tokens_cache_write INTEGER;
ALTER TABLE message ADD COLUMN cost REAL;
ALTER TABLE session ADD COLUMN tokens_cache_read  INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session ADD COLUMN tokens_cache_write INTEGER NOT NULL DEFAULT 0;
