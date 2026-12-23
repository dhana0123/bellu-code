// Feature: reasoning-timeline-parity, Property 22: Visibility invariant
// **Validates: Requirements 10.6, 10.7, 10.10, 10.11, 10.13, 10.15**
import type { Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { toRows, type Row } from "./rows";
import { CATEGORIES, DETAILS, PLACEMENTS, type Category, type TimelineDetail } from "./timeline-settings";

// Tool names cover every category of Req 10.5 plus case variants and unknown/MCP names.
const TOOL_NAMES = ["shell", "execute", "bash", "edit", "write", "patch", "apply_patch", "subagent", "task", "read", "grep", "Shell", "mcp__x__y", "whatever", ""];
const TOOL_STATUSES = ["pending", "running", "completed", "error", "awaiting_permission", ""];
const CALL_IDS = ["c1", "c2", "c3"];
const MESSAGES = ["m1", "m2"];

type Spec =
  | { type: "text" | "reasoning" | "attachment" | "finish"; message: string }
  | { type: "tool"; message: string; tool: string; status: string; callId?: string; callIdInData: boolean }
  | { type: "notice"; message: string; level?: string }
  | { type: "compaction"; message: string; status?: string };

const message = fc.constantFrom(...MESSAGES);
const specArb: fc.Arbitrary<Spec> = fc.oneof(
  fc.record({ type: fc.constantFrom("text" as const, "reasoning" as const, "attachment" as const, "finish" as const), message }),
  fc.record(
    {
      type: fc.constant("tool" as const),
      message,
      tool: fc.constantFrom(...TOOL_NAMES),
      status: fc.constantFrom(...TOOL_STATUSES),
      callId: fc.constantFrom(...CALL_IDS),
      callIdInData: fc.boolean(),
    },
    { requiredKeys: ["type", "message", "tool", "status", "callIdInData"] },
  ),
  fc.record({ type: fc.constant("notice" as const), message, level: fc.constantFrom("error", "info", "warning") }, { requiredKeys: ["type", "message"] }),
  fc.record({ type: fc.constant("compaction" as const), message, status: fc.constantFrom("completed", "running", "failed", "") }, { requiredKeys: ["type", "message"] }),
);

const toPart = (s: Spec, i: number): Part => {
  const base = { id: `p${i}`, message_id: s.message, session_id: "s", ordinal: i, time_created: 0, time_updated: 0, type: s.type };
  switch (s.type) {
    case "tool": {
      const data: Record<string, unknown> = { tool: s.tool, status: s.status };
      if (s.callId && s.callIdInData) data.call_id = s.callId;
      return { ...base, data, ...(s.callId && !s.callIdInData ? { call_id: s.callId } : {}) };
    }
    case "notice":
      return { ...base, data: s.level === undefined ? {} : { level: s.level } };
    case "compaction":
      return { ...base, data: s.status === undefined ? {} : { status: s.status } };
    default:
      return { ...base, data: { text: "x" } };
  }
};

const detailArb: fc.Arbitrary<TimelineDetail> = fc
  .tuple(...CATEGORIES.map(() => fc.record({ placement: fc.constantFrom(...PLACEMENTS), details: fc.constantFrom(...DETAILS) })))
  .map((entries) => Object.fromEntries(CATEGORIES.map((c, i) => [c, entries[i]])) as unknown as TimelineDetail);

// Independent oracle built from Req 10.5–10.7, 10.11 and 10.13.
function expectedCategory(specs: readonly Spec[], i: number): Category | undefined {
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

function expectedForced(s: Spec, open: ReadonlySet<string>): boolean {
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

const shownIds = (rows: Row[]) => rows.flatMap((r) => (r.kind === "group" ? r.parts.map((p) => p.id) : [r.part.id]));
const ownRowIds = (rows: Row[]) => new Set(rows.flatMap((r) => (r.kind === "group" ? [] : [r.part.id])));

describe("rows visibility property", () => {
  it("Property 22: Visibility invariant", () => {
    fc.assert(
      fc.property(fc.array(specArb, { maxLength: 14 }), detailArb, fc.subarray(CALL_IDS), (specs, detail, openList) => {
        const open = new Set(openList);
        const parts = specs.map(toPart);
        const rows = toRows(parts, detail, { openCallIds: open });

        const expected = new Set<string>();
        const mustBeOwnRow: string[] = [];
        specs.forEach((s, i) => {
          const category = expectedCategory(specs, i);
          const forced = category === undefined || expectedForced(s, open);
          if (forced) mustBeOwnRow.push(parts[i]!.id);
          if (forced || detail[category!].placement !== "hidden") expected.add(parts[i]!.id);
        });

        const shown = shownIds(rows);
        expect(new Set(shown)).toEqual(expected);
        expect(shown).toHaveLength(expected.size); // each shown part appears once
        const own = ownRowIds(rows);
        for (const id of mustBeOwnRow) expect(own.has(id)).toBe(true);
      }),
      { numRuns: 300 },
    );
  });
});
