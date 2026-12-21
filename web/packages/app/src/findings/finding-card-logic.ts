// Pure view-model logic for the plain-language Finding_Card (Requirements 12.4, 13).
import { detailsView } from "./details";
import type { Finding } from "./model";

export const DESCRIPTION_MAX = 200;
export const RISK_REASON_MAX = 140;
export const NO_FIX_TEXT = "No fix available yet";
export const BASIC_RISK_REASON = "The basic source gives no severity score.";

export type VulnSource = "basic" | "hosted" | "self_hosted";

const SOURCE_LABELS: Record<VulnSource, string> = {
  basic: "Basic · OSV",
  hosted: "Full · Hosted",
  self_hosted: "Full · Self-hosted",
};

type Segment = number | string;

function parse(version: string): { release: Segment[]; pre: string[] | undefined } | undefined {
  const m = /^\s*v?(\d+(?:\.\d+)*)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?\s*$/.exec(version);
  if (!m) return undefined;
  return { release: m[1].split(".").map(Number), pre: m[2]?.split(".") };
}

function comparePre(a: string[], b: string[]): number {
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    if (a[i] === undefined) return -1;
    if (b[i] === undefined) return 1;
    const an = /^\d+$/.test(a[i]);
    const bn = /^\d+$/.test(b[i]);
    if (an && bn) {
      const d = Number(a[i]) - Number(b[i]);
      if (d !== 0) return d < 0 ? -1 : 1;
    } else if (an !== bn) {
      return an ? -1 : 1; // numeric identifiers sort before alphanumeric
    } else if (a[i] !== b[i]) {
      return a[i] < b[i] ? -1 : 1;
    }
  }
  return 0;
}

/**
 * Tolerant version comparison, negative/0/positive like a sort comparator.
 * Dotted numeric release segments compare numerically (missing segments count as 0).
 * A pre-release ("1.2.0-rc.1") sorts before its release ("1.2.0"), as in semver; build
 * metadata and a leading "v" are ignored. If either side is not parseable, falls back to
 * plain string comparison.
 */
export function compareVersions(a: string, b: string): number {
  const pa = parse(a);
  const pb = parse(b);
  if (!pa || !pb) return a === b ? 0 : a < b ? -1 : 1;
  for (let i = 0; i < Math.max(pa.release.length, pb.release.length); i++) {
    const d = ((pa.release[i] as number) ?? 0) - ((pb.release[i] as number) ?? 0);
    if (d !== 0) return d < 0 ? -1 : 1;
  }
  if (pa.pre && pb.pre) return comparePre(pa.pre, pb.pre);
  if (pa.pre) return -1;
  if (pb.pre) return 1;
  return 0;
}

/** Smallest listed version strictly greater than `installed`, or undefined when none. */
export function lowestFixed(installed: string, fixed: readonly string[]): string | undefined {
  let best: string | undefined;
  for (const v of fixed) {
    if (typeof v !== "string" || v.trim() === "") continue;
    if (compareVersions(v, installed) <= 0) continue;
    if (best === undefined || compareVersions(v, best) < 0) best = v;
  }
  return best;
}

export function truncate(text: string, max: number): string {
  const t = text.replace(/\s+/g, " ").trim();
  const chars = Array.from(t);
  return chars.length <= max ? t : `${chars.slice(0, max - 1).join("").trimEnd()}…`;
}

/** Label for the finding's own vuln_source; undefined when missing or unknown. */
export function sourceLabel(vulnSource: unknown): string | undefined {
  return typeof vulnSource === "string" && Object.hasOwn(SOURCE_LABELS, vulnSource)
    ? SOURCE_LABELS[vulnSource as VulnSource]
    : undefined;
}

export type CardDetails = { cves: string[]; cvss?: string; cvssVector?: string; epss?: string };

export type FindingCardView = {
  description: string;
  risk: { rating: string; reason: string };
  fix: { version: string | undefined; text: string; canFix: boolean };
  sourceLabel: string | undefined;
  basic: boolean;
  details: CardDetails;
  hasDetails: boolean;
};

function record(v: unknown): Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
}

function present(v: unknown): string | undefined {
  if (typeof v === "number" && Number.isFinite(v)) return String(v);
  return typeof v === "string" && v.trim() !== "" ? v.trim() : undefined;
}

function fixedList(d: Record<string, unknown>): string[] {
  const out: string[] = [];
  for (const v of [...(Array.isArray(d.fixed_versions) ? d.fixed_versions : []), d.fixed_version]) {
    if (typeof v === "string" && v.trim() !== "") out.push(v.trim());
  }
  return out;
}

const RATINGS: Record<string, string> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
  info: "Info",
};

/** `details` is the finding's free-form details object (not part of the Finding type). */
export function findingCardView(finding: Finding, details?: unknown): FindingCardView {
  const d = record(details);
  const label = sourceLabel(d.vuln_source);
  const basic = d.vuln_source === "basic";
  const installed = present(d.installed_version) ?? "";
  const version = lowestFixed(installed, fixedList(d));

  const risk = basic
    ? { rating: "Unrated", reason: BASIC_RISK_REASON }
    : {
        rating: RATINGS[finding.severity] ?? "Unrated",
        reason: truncate(present(d.risk_reason) ?? finding.title, RISK_REASON_MAX),
      };

  const view = detailsView(details);
  const shown: CardDetails = { cves: view.cves };
  if (!basic) {
    shown.cvss = present(d.cvss);
    shown.cvssVector = present(d.cvss_vector);
    shown.epss = present(d.epss);
  }
  const clean = Object.fromEntries(Object.entries(shown).filter(([, v]) => v !== undefined)) as CardDetails;
  clean.cves = shown.cves;

  return {
    description: truncate(finding.description || finding.title, DESCRIPTION_MAX),
    risk,
    fix: version
      ? { version, text: `Upgrade to ${version}`, canFix: true }
      : { version: undefined, text: NO_FIX_TEXT, canFix: false },
    sourceLabel: label,
    basic,
    details: clean,
    hasDetails: clean.cves.length > 0 || Object.keys(clean).length > 1,
  };
}
