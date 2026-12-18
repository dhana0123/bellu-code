-- Inbox items the runtime writes itself (a background subagent's result)
-- become synthetic user messages when delivered.
ALTER TABLE session_inbox ADD COLUMN synthetic INTEGER NOT NULL DEFAULT 0;
