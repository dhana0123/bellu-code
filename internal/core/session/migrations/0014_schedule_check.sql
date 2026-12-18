-- Conditions of schedules: "if" checks every slot and fires when it passes;
-- "until" polls and fires once when it passes. check_state carries the
-- state of a code check or the last output of a shell check; approved lists
-- the tool permission keys the check may use unattended.
ALTER TABLE schedule ADD COLUMN if_json TEXT;
ALTER TABLE schedule ADD COLUMN until_json TEXT;
ALTER TABLE schedule ADD COLUMN check_state TEXT;
ALTER TABLE schedule ADD COLUMN check_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE schedule ADD COLUMN last_output TEXT NOT NULL DEFAULT '';
ALTER TABLE schedule ADD COLUMN approved_json TEXT;
