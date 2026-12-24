import type { Part } from "@bellucode/client";
import { describePart } from "../parts";

/** One part of an Activity_Row with the state needed to count it. */
export interface ActivityItem {
  part: Part;
  /** The part will not receive more updates (its message is complete). */
  closed: boolean;
  /** The part is still being streamed. */
  streaming: boolean;
}

/** The part of a `Row` of kind `activity` that the summary needs. */
export interface ActivityRowLike {
  parts: readonly Part[];
  pinned: readonly Part[];
}

const SHELL_TOOLS = new Set(["shell", "execute", "bash"]);
const EDIT_TOOLS = new Set(["edit", "write", "patch", "apply_patch"]);

const rec = (v: unknown): Record<string, unknown> => (v && typeof v === "object" ? (v as Record<string, unknown>) : {});

function toolOf(part: Part): { name: string; status: string } {
  const v = describePart(part);
  return v.kind === "tool" ? { name: v.tool, status: v.status } : { name: "", status: "" };
}

/** A reasoning part is finished once it has `time_end` or its message is complete. */
function reasoningDone(item: ActivityItem): boolean {
  return typeof rec(item.part.data).time_end === "number" || item.closed;
}

function readableThought(part: Part): boolean {
  const d = rec(part.data);
  if (d.redacted === true) return false;
  const v = describePart(part);
  return v.kind === "reasoning" && v.text !== "";
}

function isActive(item: ActivityItem): boolean {
  if (item.part.type === "reasoning") return !reasoningDone(item);
  if (item.part.type === "tool") {
    const s = toolOf(item.part).status;
    return s === "running" || s === "pending";
  }
  return false;
}

/** Status for a running item, independent of its details so it does not flicker as they arrive. */
export function busyLabel(part: Part): string {
  if (part.type === "reasoning") return "Thinking…";
  const { name, status } = toolOf(part);
  const noun = SHELL_TOOLS.has(name) ? "command" : name;
  return `${status === "pending" ? "Preparing" : "Running"} ${noun}…`;
}

/**
 * Low verbosity's activity label, e.g. "3 commands, 1 edit, 2 thoughts, 4 reads".
 * Counts finished work only; running items are reported through `active`.
 */
export function activitySummary(items: readonly ActivityItem[]): { label: string; active: boolean } {
  const counts = { command: 0, edit: 0, thought: 0, read: 0, tool: 0, notice: 0 };
  for (const item of items) {
    if (item.part.type === "reasoning") {
      if (reasoningDone(item) && readableThought(item.part)) counts.thought++;
      continue;
    }
    if (item.part.type === "notice") {
      counts.notice++;
      continue;
    }
    if (item.part.type !== "tool" || isActive(item)) continue;
    const { name } = toolOf(item.part);
    if (SHELL_TOOLS.has(name)) counts.command++;
    else if (EDIT_TOOLS.has(name)) counts.edit++;
    else if (name === "read") counts.read++;
    else counts.tool++;
  }
  const label = Object.entries(counts)
    .filter(([, n]) => n > 0)
    .map(([name, n]) => `${n} ${name}${n === 1 ? "" : "s"}`)
    .join(", ");
  const current = items.find(isActive);
  return { label: label || (current ? busyLabel(current.part) : ""), active: current !== undefined };
}

/**
 * Summary of an Activity_Row. While `streaming` is false every part counts as closed.
 * Pinned parts awaiting permission are left out of the counts.
 */
export function summarizeActivity(row: ActivityRowLike, streaming: boolean): { label: string; active: boolean } {
  const blocked = new Set(row.pinned.filter((p) => p.type === "tool" && toolOf(p).status === "awaiting_permission"));
  const items = row.parts.filter((p) => !blocked.has(p)).map((part) => ({ part, closed: !streaming, streaming }));
  return activitySummary(items);
}
