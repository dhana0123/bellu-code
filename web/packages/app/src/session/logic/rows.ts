import type { Message, Part } from "@bellucode/client";
import { describePart } from "../parts";
import type { Category, Placement, TimelineDetail } from "./timeline-settings";

export type Row =
  | { kind: "text"; part: Part }
  | { kind: "thought"; part: Part }
  | { kind: "tool"; part: Part }
  /** A run of two or more consecutive `grouped` parts; may hold tool, reasoning, notice and compaction parts. */
  | { kind: "group"; parts: Part[] }
  | { kind: "attachment"; part: Part }
  | { kind: "notice"; part: Part }
  | { kind: "compaction" | "finish"; part: Part };

/** Live state the builder needs to force parts visible (Req 10.11). */
export interface RowContext {
  /** Call ids of tool parts with an open permission request or open question. */
  openCallIds: ReadonlySet<string>;
}

const EMPTY_CONTEXT: RowContext = { openCallIds: new Set() };

const SHELL_TOOLS = new Set(["shell", "execute", "bash"]);
const EDIT_TOOLS = new Set(["edit", "write", "patch", "apply_patch"]);
const SUBAGENT_TOOLS = new Set(["subagent", "task"]);

const rec = (v: unknown): Record<string, unknown> => (v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

function toolName(part: Part): string {
  const view = describePart(part);
  return view.kind === "tool" ? view.tool : "";
}

/** `hidden-finish` marks a `finish` part with reason `tool_calls`; it has no Placement setting and is never shown. */
export type RowCategory = Category | "hidden-finish";

/**
 * Category of a part, or undefined for parts no Placement controls (Req 10.5–10.7).
 * `next` holds the parts that follow `part` in the turn; a text part followed by a
 * tool part of the same message is commentary.
 */
export function categoryOf(part: Part, next: readonly Part[]): RowCategory | undefined {
  switch (part.type) {
    case "reasoning":
      return "thinking";
    case "compaction":
    case "notice":
      return "notices";
    case "tool": {
      const name = toolName(part);
      if (SHELL_TOOLS.has(name)) return "shell";
      if (EDIT_TOOLS.has(name)) return "edit";
      if (SUBAGENT_TOOLS.has(name)) return "subagents";
      return "tools";
    }
    case "text":
      return next.some((p) => p.type === "tool" && p.message_id === part.message_id) ? "commentary" : undefined;
    case "finish":
      return rec(part.data).reason === "tool_calls" ? "hidden-finish" : undefined;
    default:
      return undefined;
  }
}

function callId(part: Part): string {
  if (part.call_id) return part.call_id;
  const id = rec(part.data).call_id;
  return typeof id === "string" ? id : "";
}

/**
 * Whether a part must show as its own row whatever its Placement (Req 10.6, 10.7,
 * 10.11, 10.13). Parts with no category are always forced; callers that do not
 * have the following parts should pass them through `toRows` instead.
 */
export function forcedVisible(part: Part, ctx: RowContext, next: readonly Part[] = []): boolean {
  const category = categoryOf(part, next);
  if (category === undefined) return true;
  if (category === "hidden-finish") return false;
  const data = rec(part.data);
  switch (part.type) {
    case "tool": {
      const view = describePart(part);
      const status = view.kind === "tool" ? view.status : "";
      if (status === "error" || status === "awaiting_permission") return true;
      const id = callId(part);
      return id !== "" && ctx.openCallIds.has(id);
    }
    case "notice":
      return data.level === "error";
    case "compaction":
      return data.status !== "completed";
    default:
      return false;
  }
}

function ownRow(part: Part): Row | undefined {
  switch (part.type) {
    case "text":
      return { kind: "text", part };
    case "reasoning":
      return { kind: "thought", part };
    case "tool":
      return { kind: "tool", part };
    case "attachment":
      return { kind: "attachment", part };
    case "notice":
      return { kind: "notice", part };
    case "compaction":
    case "finish":
      return { kind: part.type, part };
    default:
      // Unknown part types have no row renderer.
      return undefined;
  }
}

/**
 * Rows of one assistant turn (Req 10.8–10.10, 10.15, 10.16). Hidden parts are
 * dropped unless forced visible (forced parts show as separate rows); runs of two
 * or more consecutive `grouped` parts become one group row. Hidden parts do not
 * end a run. Callers pass one turn's parts, so a run never spans turns.
 */
export function toRows(parts: readonly Part[], detail: TimelineDetail, ctx: RowContext = EMPTY_CONTEXT): Row[] {
  const rows: Row[] = [];
  let run: Part[] = [];
  const flush = () => {
    if (run.length === 1) {
      const row = ownRow(run[0]!);
      if (row) rows.push(row);
    } else if (run.length > 1) rows.push({ kind: "group", parts: run });
    run = [];
  };
  parts.forEach((part, i) => {
    const next = parts.slice(i + 1);
    const category = categoryOf(part, next);
    // A tool-call finish is dropped without ending the current run.
    if (category === "hidden-finish") return;
    let placement: Placement = category === undefined ? "separate" : detail[category].placement;
    if (placement === "hidden") {
      if (!forcedVisible(part, ctx, next)) return;
      placement = "separate";
    } else if (placement === "grouped" && forcedVisible(part, ctx, next)) {
      placement = "separate";
    }
    if (placement === "grouped") {
      run.push(part);
      return;
    }
    flush();
    const row = ownRow(part);
    if (row) rows.push(row);
  });
  flush();
  return rows;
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
  detail: TimelineDetail,
  ctx: RowContext = EMPTY_CONTEXT,
): Row[] {
  return toRows(
    messages.flatMap((m) => parts[m.id] ?? []),
    detail,
    ctx,
  );
}


/** Placement of a synthetic user message (notice) (Req 10.12, 10.13). */
export function noticePlacement(message: Message, detail: TimelineDetail): "separate" | "hidden" {
  // Notice metadata (design D5); absent on older messages.
  const notice = message.notice;
  if (notice?.state === "failed" || notice?.state === "error") return "separate";
  const placement = notice?.source === "subagent" ? detail.subagents.placement : detail.notices.placement;
  // Synthetic messages are their own turns, so `grouped` renders as a run of one.
  return placement === "hidden" ? "hidden" : "separate";
}
