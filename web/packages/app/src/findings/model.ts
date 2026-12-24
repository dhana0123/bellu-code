export const SEVERITIES = ["critical", "high", "medium", "low", "info"] as const;
export type Severity = (typeof SEVERITIES)[number];
export const STATUSES = ["open", "in_progress", "resolved", "ignored", "accepted_risk", "completed"] as const;
export type Status = (typeof STATUSES)[number];

export interface Evidence {
  kind: string;
  ref: string;
  line?: number;
  excerpt?: string;
}

/** Payload of GET /api/experimental/findings items. */
export interface Finding {
  id: string;
  ruleId: string;
  title: string;
  description: string;
  category: string;
  type: string;
  severity: Severity;
  status: Status;
  assetId: string;
  source: string;
  firstSeen: string;
  lastSeen: string;
  occurrences: number;
  riskScore?: number;
  evidence: Evidence[];
}

export interface FindingsPage {
  items: Finding[];
  nextCursor?: string;
  truncated: boolean;
}

