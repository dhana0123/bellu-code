// Feature: reasoning-timeline-parity, Property 23: Order and grouping invariant
// **Validates: Requirements 10.8, 10.9, 10.16**
import type { Message, Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { toRows, turnRows, turnsOf, type Row } from "./rows";
import { DETAILS, PLACEMENTS, type Category, type Placement, type TimelineDetail } from "./timeline-settings";

const TOOL_NAMES = ["shell", "execute", "bash", "edit", "write", "patch", "apply_patch", "subagent", "task", "read", "grep", "mcp__x__y", ""];
const TOOL_STATUSES = ["pending", "running", "completed", "error", "awaiting_permission"];
const CALL_IDS = ["c1", "c2", "c3"];
const MESSAGES = ["m1", "m2", "m3"];

type Spec =
  | { type: "text" | "reasoning" | "attachment" | "finish"; message: string }
  | { type: "tool"; message: string; tool: string; status: string; callId?: string }
  | { type: "notice"; message: string; level?: string }
  | { type: "compaction"; message: string; status?: string };

const message = fc.constantFrom(...MESSAGES);
const specArb: fc.Arbitrary<Spec> = fc.oneof(
  fc.record({ type: fc.constantFrom("text" as const, "reasoning" as const, "attachment" as const, "finish" as const), message }),
  fc.record(
    { type: fc.constant("tool" as const), message, tool: fc.constantFrom(...TOOL_NAMES), status: fc.constantFrom(...TOOL_STATUSES), callId: fc.constantFrom(...CALL_IDS) },
    { requiredKeys: ["type", "message", "tool", "status"] },
  ),
  fc.record({ type: fc.constant("notice" as const), message, level: fc.constantFrom("error", "info") }, { requiredKeys: ["type", "message"] }),
  fc.record({ type: fc.constant("compaction" as const), message, status: fc.constantFrom("completed", "running") }, { requiredKeys: ["type", "message"] }),
);

const toPart = (s: Spec, i: number): Part => {
  const base = { id: `p${i}`, message_id: s.message, session_id: "s", ordinal: i, time_created: 0, time_updated: 0, type: s.type };
  switch (s.type) {
    case "tool":
      return { ...base, data: { tool: s.tool, status: s.status }, ...(s.callId ? { call_id: s.callId } : {}) };
    case "notice":
      return { ...base, data: s.level === undefined ? {} : { level: s.level } };
    case "compaction":
      return { ...base, data: s.status === undefined ? {} : { status: s.status } };
    default:
      return { ...base, data: { text: "x" } };
  }
};

// Built field by field so the result is a TimelineDetail without a cast.
const placement = fc.constantFrom(...PLACEMENTS);
const withDetails = fc.record({ placement, details: fc.constantFrom(...DETAILS) });
const placementOnly = fc.record({ placement });
const detailArb: fc.Arbitrary<TimelineDetail> = fc.record({
  shell: withDetails,
  edit: withDetails,
  thinking: withDetails,
  subagents: placementOnly,
  notices: placementOnly,
  tools: placementOnly,
  commentary: placementOnly,
});

// Independent oracle for each part's effective placement (Req 10.5–10.11, 10.13).
function category(specs: readonly Spec[], i: number): Category | undefined {
  const s = specs[i]!;
  switch (s.type) {
    case "reasoning":
      return "thinking";
    case "notice":
    case "compaction":
      return "notices";
    case "tool":
      if (["shell", "execute", "bash"].includes(s.tool)) return "shell";
      if (["edit", "write", "patch", "apply_patch"].includes(s.tool)) return "edit";
      if (["subagent", "task"].includes(s.tool)) return "subagents";
      return "tools";
    case "text":
      return specs.slice(i + 1).some((n) => n.type === "tool" && n.message === s.message) ? "commentary" : undefined;
    default:
      return undefined;
  }
}
function forced(s: Spec, open: ReadonlySet<string>): boolean {
  switch (s.type) {
    case "tool":
      return s.status === "error" || s.status === "awaiting_permission" || (s.callId !== undefined && open.has(s.callId));
    case "notice":
      return s.level === "error";
    case "compaction":
      return s.status !== "completed";
    default:
      return false;
  }
}
function effective(specs: readonly Spec[], detail: TimelineDetail, open: ReadonlySet<string>): Placement[] {
  return specs.map((s, i) => {
    const c = category(specs, i);
    if (c === undefined || forced(s, open)) return "separate";
    return detail[c].placement;
  });
}

const flatIds = (rows: Row[]) => rows.flatMap((r) => (r.kind === "group" ? r.parts.map((p) => p.id) : [r.part.id]));

/** Checks Property 23 for the rows of one turn whose input parts are `parts`. */
function checkInvariant(parts: Part[], placements: readonly Placement[], rows: Row[]) {
  const placementOf = new Map(parts.map((p, i) => [p.id, placements[i]!]));
  const shown = parts.filter((_, i) => placements[i] !== "hidden").map((p) => p.id);
  // Order (Req 10.16): flattened rows equal the shown parts in input order.
  expect(flatIds(rows)).toEqual(shown);
  const position = new Map(shown.map((id, i) => [id, i]));
  const isGroupedSingle = (r: Row) => r.kind !== "group" && placementOf.get(r.part.id) === "grouped";
  rows.forEach((row, i) => {
    if (row.kind === "group") {
      // Req 10.9: two or more consecutive shown parts, all grouped.
      expect(row.parts.length).toBeGreaterThanOrEqual(2);
      row.parts.forEach((p, j) => {
        expect(placementOf.get(p.id)).toBe("grouped");
        if (j > 0) expect(position.get(p.id)).toBe(position.get(row.parts[j - 1]!.id)! + 1);
      });
    }
    // Req 10.8: separate and forced parts never sit inside a group (covered above);
    // Req 10.9: runs are maximal, so a grouped part never borders another grouped row.
    const prev = rows[i - 1];
    if (prev) {
      const prevGrouped = prev.kind === "group" || isGroupedSingle(prev);
      const curGrouped = row.kind === "group" || isGroupedSingle(row);
      expect(prevGrouped && curGrouped).toBe(false);
    }
  });
}

describe("rows order property", () => {
  it("Property 23: Order and grouping invariant", () => {
    fc.assert(
      fc.property(fc.array(specArb, { maxLength: 16 }), detailArb, fc.subarray(CALL_IDS), (specs, detail, openList) => {
        const open = new Set(openList);
        const parts = specs.map(toPart);
        checkInvariant(parts, effective(specs, detail, open), toRows(parts, detail, { openCallIds: open }));
      }),
      { numRuns: 300 },
    );
  });

  it("Property 23: groups never span turns", () => {
    // Each message is a user message or an assistant message tagged with a turn id.
    const msgArb = fc.record({ role: fc.constantFrom("user", "assistant", "assistant"), turn: fc.constantFrom("t1", "t2"), parts: fc.array(specArb, { maxLength: 5 }) });
    fc.assert(
      fc.property(fc.array(msgArb, { maxLength: 6 }), detailArb, (msgs, detail) => {
        let ordinal = 0;
        const messages: Message[] = msgs.map((m, i) => ({ id: `m${i}`, role: m.role, seq: i, session_id: "s", time_created: 0, turn_id: m.turn }));
        const byMessage: Record<string, Part[]> = {};
        msgs.forEach((m, i) => {
          byMessage[`m${i}`] = m.parts.map((s) => toPart({ ...s, message: `m${i}` }, ordinal++));
        });
        for (const turn of turnsOf(messages)) {
          if (turn.kind !== "assistant") continue;
          const specs = turn.messages.flatMap((m) => msgs[Number(m.id.slice(1))]!.parts.map((s) => ({ ...s, message: m.id })));
          const parts = turn.messages.flatMap((m) => byMessage[m.id]!);
          const rows = turnRows(turn.messages, byMessage, detail);
          checkInvariant(parts, effective(specs, detail, new Set()), rows);
          const own = new Set(parts.map((p) => p.id));
          for (const id of flatIds(rows)) expect(own.has(id)).toBe(true);
        }
      }),
      { numRuns: 200 },
    );
  });
});
