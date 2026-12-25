import type { Message, Part } from "@bellucode/client";
import { describePart } from "../parts";
import type { Grouping, Verbosity } from "./timeline-settings";

type LeafKind = "text" | "thought" | "tool" | "attachment" | "notice" | "compaction" | "finish";

export type Row =
  | { kind: LeafKind; part: Part }
  /** Adjacent exploration tools; a run of one is still a group. */
  | { kind: "exploration"; parts: Part[]; pinned: Part[] }
  /** Low verbosity: one row wrapping a run of tools, thoughts and notices. */
  | { kind: "activity"; children: Row[]; parts: Part[]; pinned: Part[] };

export interface RowOptions {
  grouping: Grouping;
  verbosity: Verbosity;
}

/** Live state the builder needs to force parts visible. */
export interface RowContext {
  /** Call ids of tool parts with an open permission request or open question. */
  openCallIds: ReadonlySet<string>;
  /** Ids of parts that must stay rows of their own (calls still preparing), never folded into a group. */
  ownRowIds?: ReadonlySet<string>;
}

const EMPTY_CONTEXT: RowContext = { openCallIds: new Set() };

export const EXPLORATION_TOOLS: ReadonlySet<string> = new Set(["read", "glob", "grep", "webfetch", "websearch", "list", "seek"]);

const rec = (v: unknown): Record<string, unknown> => (v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

function toolName(part: Part): string {
  const view = describePart(part);
  return view.kind === "tool" ? view.tool.toLowerCase() : "";
}

function callId(part: Part): string {
  if (part.call_id) return part.call_id;
  const id = rec(part.data).call_id;
  return typeof id === "string" ? id : "";
}

/** A finish part with reason `tool_calls`; never shown and does not end a group. */
function isHiddenFinish(part: Part): boolean {
  return part.type === "finish" && rec(part.data).reason === "tool_calls";
}

/** Whether a part must stay visible whatever the grouping (failed, awaiting permission, open question, error notice, unfinished compaction). */
export function forcedVisible(part: Part, ctx: RowContext): boolean {
  switch (part.type) {
    case "tool": {
      const view = describePart(part);
      const status = view.kind === "tool" ? view.status : "";
      if (status === "error" || status === "awaiting_permission") return true;
      const id = callId(part);
      return id !== "" && ctx.openCallIds.has(id);
    }
    case "notice":
      return rec(part.data).level === "error";
    case "compaction":
      return rec(part.data).status !== "completed";
    default:
      return false;
  }
}

type GroupKind = "activity" | "exploration";

type Node = { type: "entry"; part: Part } | { type: "group"; kind: GroupKind; children: Node[] };

const KNOWN = new Set(["text", "reasoning", "tool", "attachment", "notice", "compaction", "finish"]);

function isStandalone(part: Part, ctx: RowContext): boolean {
  if (ctx.ownRowIds?.has(part.id)) return true;
  if (part.type === "tool") return toolName(part) === "question";
  return part.type === "text" || part.type === "attachment" || part.type === "compaction" || part.type === "finish";
}

/** The nesting path of group kinds a part belongs to. */
function partPath(part: Part, opts: RowOptions, ctx: RowContext): GroupKind[] {
  if (isStandalone(part, ctx)) return [];
  const activity: GroupKind[] = opts.verbosity === "low" ? ["activity"] : [];
  if (part.type === "tool" && opts.grouping === "auto" && EXPLORATION_TOOLS.has(toolName(part))) return [...activity, "exploration"];
  return activity;
}

/** Adjacent entries sharing a path prefix merge into one group; an empty path is a leaf. */
function groupEntries(parts: readonly Part[], path: (part: Part) => GroupKind[]): Node[] {
  const result: Node[] = [];
  const add = (nodes: Node[], part: Part, p: GroupKind[], depth: number) => {
    const kind = p[depth];
    if (kind === undefined) {
      nodes.push({ type: "entry", part });
      return;
    }
    const previous = nodes[nodes.length - 1];
    if (previous?.type === "group" && previous.kind === kind) {
      add(previous.children, part, p, depth + 1);
      return;
    }
    const children: Node[] = [];
    add(children, part, p, depth + 1);
    nodes.push({ type: "group", kind, children });
  };
  for (const part of parts) add(result, part, path(part), 0);
  return result;
}

function leafRow(part: Part): Row {
  switch (part.type) {
    case "reasoning":
      return { kind: "thought", part };
    case "text":
    case "tool":
    case "attachment":
    case "notice":
    case "compaction":
    case "finish":
      return { kind: part.type, part };
    default:
      // Filtered out before grouping.
      return { kind: "text", part };
  }
}

function nodeParts(node: Node): Part[] {
  return node.type === "entry" ? [node.part] : node.children.flatMap(nodeParts);
}

function toRow(node: Node, ctx: RowContext): Row {
  if (node.type === "entry") return leafRow(node.part);
  const parts = nodeParts(node);
  const pinned = parts.filter((p) => forcedVisible(p, ctx));
  if (node.kind === "exploration") return { kind: "exploration", parts, pinned };
  return { kind: "activity", children: node.children.map((c) => toRow(c, ctx)), parts, pinned };
}

/**
 * Rows of one assistant turn. Hidden finishes and unknown part types are dropped
 * without ending a group. Forced parts stay inside their group and are pinned.
 */
export function toRows(parts: readonly Part[], opts: RowOptions, ctx: RowContext = EMPTY_CONTEXT): Row[] {
  const shown = parts.filter((p) => KNOWN.has(p.type) && !isHiddenFinish(p));
  return groupEntries(shown, (p) => partPath(p, opts, ctx)).map((n) => toRow(n, ctx));
}

/** Every part of a row, in order (pinned parts are not repeated). */
export function rowParts(row: Row): Part[] {
  if (row.kind === "exploration" || row.kind === "activity") return row.parts;
  return [row.part];
}

/** Key of a row: the id of its first part. */
export function rowKey(row: Row): string {
  return rowParts(row)[0]?.id ?? "";
}

/** A user message on its own, or the consecutive assistant messages of one turn. */
export type Turn = { kind: "user"; message: Message } | { kind: "assistant"; messages: Message[] };

/** Group messages (in order) into turns: consecutive assistant messages sharing a `turn_id` form one turn. */
export function turnsOf(messages: readonly Message[]): Turn[] {
  const turns: Turn[] = [];
  for (const message of messages) {
    if (message.role === "user") {
      turns.push({ kind: "user", message });
      continue;
    }
    const last = turns[turns.length - 1];
    if (last?.kind === "assistant" && message.turn_id && last.messages[0]?.turn_id === message.turn_id) {
      last.messages.push(message);
    } else {
      turns.push({ kind: "assistant", messages: [message] });
    }
  }
  return turns;
}

/** Rows for one assistant turn: parts of all its messages are joined in order first, so a group can span messages. */
export function turnRows(
  messages: readonly Message[],
  parts: Readonly<Record<string, readonly Part[]>>,
  opts: RowOptions,
  ctx: RowContext = EMPTY_CONTEXT,
): Row[] {
  return toRows(
    messages.flatMap((m) => parts[m.id] ?? []),
    opts,
    ctx,
  );
}
