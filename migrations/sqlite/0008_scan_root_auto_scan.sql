-- Auto_Scan_Toggle per Scan_Root (project-scan-dashboard Req 4.1, 4.2, 4.7):
-- 1 = automatic triggers may scan the root (default for new and existing roots).
ALTER TABLE scan_root ADD COLUMN auto_scan INTEGER NOT NULL DEFAULT 1;
