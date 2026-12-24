import type { Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { toRows, type Row } from "./rows";
import { GROUPING, VERBOSITY } from "./timeline-settings";

// Feature: adaptive-model-layer, Property 26: Tool-call finish rows are hidden and do not split groups
// **Validates: Requirements 4.3, 9.6**

type Spec = { type: "tool" | "reasoning" | "text" | "notice" | "finish"; reason: string };

const mk = (s: Spec, i: number): Part => {
  const data =
    s.type === "tool" ? { tool: "read", status: "completed" }
    : s.type === "finish" ? { reason: s.reason }
    : s.type === "reasoning" ? { text: "thinking" }
    : s.type === "text" ? { text: "hello" }
    : { text: "notice" };
  return { id: `p${i}`, message_id: "m", session_id: "s", ordinal: i, time_created: 0, time_updated: 0, type: s.type, data };
};

const spec = fc.record({
  type: fc.constantFrom("tool", "reasoning", "text", "notice", "finish"),
  reason: fc.constantFrom("tool_calls", "tool_calls", "stop", "length", "error"),
}) as fc.Arbitrary<Spec>;

const isToolCallsFinish = (p: Part) => p.type === "finish" && (p.data as { reason?: string })?.reason === "tool_calls";
const partsOf = (r: Row): Part[] => (r.kind === "activity" ? [...r.parts, ...r.children.flatMap(partsOf)] : "parts" in r ? r.parts : [r.part]);
const count = (rows: Row[]): number => rows.reduce((n, r) => n + (r.kind === "finish" ? 1 : r.kind === "activity" ? count(r.children) : 0), 0);
const opts = fc.record({ grouping: fc.constantFrom(...GROUPING), verbosity: fc.constantFrom(...VERBOSITY) });

describe("Property 26: tool_calls finish hiding", () => {
  test("hidden, group-neutral, and other finishes still render", () => {
    fc.assert(
      fc.property(fc.array(spec, { maxLength: 25 }), opts, (specs, o) => {
        const parts = specs.map(mk);
        const rows = toRows(parts, o);
        // (a)
        for (const r of rows) for (const p of partsOf(r)) expect(isToolCallsFinish(p)).toBe(false);
        // (b)
        expect(rows).toEqual(toRows(parts.filter((p) => !isToolCallsFinish(p)), o));
        // (c)
        const expected = parts.filter((p) => p.type === "finish" && !isToolCallsFinish(p)).length;
        expect(count(rows)).toBe(expected);
      }),
      { numRuns: 200 },
    );
  });
});
