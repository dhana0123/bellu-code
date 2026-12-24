// Feature: timeline-opencode-layout, Properties 5-10: row builder layout
import type { Message, Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { EXPLORATION_TOOLS, forcedVisible, rowKey, rowParts, toRows, turnRows, turnsOf, type Row } from "./rows";
import { GROUPING, VERBOSITY, type Grouping, type Verbosity } from "./timeline-settings";

const TOOL_NAMES = ["read", "glob", "grep", "webfetch", "websearch", "list", "seek", "shell", "bash", "edit", "write", "subagent", "mcp__x__y", "question", "Read"];
const TOOL_STATUSES = ["pending", "running", "completed", "error", "awaiting_permission"];
const CALL_IDS = ["c1", "c2", "c3"];

type Spec =
  | { type: "text" | "reasoning" | "attachment"; message: string }
  | { type: "finish"; message: string; reason: string }
  | { type: "tool"; message: string; tool: string; status: string; callId?: string }
  | { type: "notice"; message: string; level: string }
  | { type: "compaction"; message: string; status: string }
  | { type: "unknown"; message: string };

const message = fc.constantFrom("m1", "m2", "m3");
export const specArb: fc.Arbitrary<Spec> = fc.oneof(
  fc.record({ type: fc.constantFrom("text" as const, "reasoning" as const, "attachment" as const), message }),
  fc.record({ type: fc.constant("finish" as const), message, reason: fc.constantFrom("tool_calls", "stop", "length") }),
  fc.record(
    { type: fc.constant("tool" as const), message, tool: fc.constantFrom(...TOOL_NAMES), status: fc.constantFrom(...TOOL_STATUSES), callId: fc.constantFrom(...CALL_IDS) },
    { requiredKeys: ["type", "message", "tool", "status"] },
  ),
  fc.record({ type: fc.constant("notice" as const), message, level: fc.constantFrom("error", "info") }),
  fc.record({ type: fc.constant("compaction" as const), message, status: fc.constantFrom("completed", "running") }),
  fc.record({ type: fc.constant("unknown" as const), message }),
);
const specsArb = fc.array(specArb, { maxLength: 18 });
const settingsArb = fc.record({ grouping: fc.constantFrom<Grouping>(...GROUPING), verbosity: fc.constantFrom<Verbosity>(...VERBOSITY) });
const openArb = fc.subarray(CALL_IDS).map((l) => ({ openCallIds: new Set(l) as ReadonlySet<string> }));

const toPart = (s: Spec, i: number): Part => {
  const base = { id: `p${i}`, message_id: s.message, session_id: "s", ordinal: i, time_created: 0, time_updated: 0, type: s.type };
  switch (s.type) {
    case "tool":
      return { ...base, data: { tool: s.tool, status: s.status }, ...(s.callId ? { call_id: s.callId } : {}) };
    case "finish":
      return { ...base, data: { reason: s.reason } };
    case "notice":
      return { ...base, data: { level: s.level } };
    case "compaction":
      return { ...base, data: { status: s.status } };
    default:
      return { ...base, data: { text: "x" } };
  }
};

const toolOf = (p: Part) => (p.type === "tool" ? String((p.data as { tool: string }).tool).toLowerCase() : "");
const isHidden = (p: Part) => p.type === "finish" && (p.data as { reason: string }).reason === "tool_calls";
const isShown = (p: Part) => p.type !== "unknown" && !isHidden(p);
const isExploration = (p: Part) => EXPLORATION_TOOLS.has(toolOf(p));
const isStandalone = (p: Part) => ["text", "attachment", "compaction", "finish"].includes(p.type) || toolOf(p) === "question";
const isActivityItem = (p: Part) => !isStandalone(p);

/** Parts of a row in order, descending into activity children (pinned parts counted once). */
const flat = (rows: Row[]): string[] =>
  rows.flatMap((r) => (r.kind === "activity" ? flat(r.children) : r.kind === "exploration" ? r.parts.map((p) => p.id) : [r.part.id]));
const build = (specs: Spec[]) => specs.map(toPart);
const run = { numRuns: 300 };

describe("rows layout properties", () => {
  it("Property 5: every part appears exactly once, in order", () => {
    // **Validates: Requirements 4.4, 4.6**
    fc.assert(
      fc.property(specsArb, settingsArb, openArb, (specs, opts, ctx) => {
        const parts = build(specs);
        const rows = toRows(parts, opts, ctx);
        const shown = parts.filter(isShown).map((p) => p.id);
        expect(flat(rows)).toEqual(shown);
        expect(rows.flatMap((r) => rowParts(r).map((p) => p.id))).toEqual(shown);
        const keys = rows.map(rowKey);
        expect(new Set(keys).size).toBe(keys.length);
        rows.forEach((r) => expect(rowKey(r)).toBe(rowParts(r)[0]!.id));
      }),
      run,
    );
  });

  it("Property 5: a turn spanning messages builds over all its parts", () => {
    // **Validates: Requirements 4.5**
    const msgArb = fc.record({ role: fc.constantFrom("user", "assistant", "assistant"), turn: fc.constantFrom("t1", "t2"), parts: fc.array(specArb, { maxLength: 5 }) });
    fc.assert(
      fc.property(fc.array(msgArb, { maxLength: 6 }), settingsArb, (msgs, opts) => {
        let ordinal = 0;
        const messages: Message[] = msgs.map((m, i) => ({ id: `m${i}`, role: m.role, seq: i, session_id: "s", time_created: 0, turn_id: m.turn }));
        const byMessage: Record<string, Part[]> = {};
        msgs.forEach((m, i) => {
          byMessage[`m${i}`] = m.parts.map((s) => toPart({ ...s, message: `m${i}` }, ordinal++));
        });
        for (const turn of turnsOf(messages)) {
          if (turn.kind !== "assistant") continue;
          const parts = turn.messages.flatMap((m) => byMessage[m.id]!);
          expect(flat(turnRows(turn.messages, byMessage, opts))).toEqual(flat(toRows(parts, opts)));
          expect(flat(turnRows(turn.messages, byMessage, opts))).toEqual(parts.filter(isShown).map((p) => p.id));
        }
      }),
      { numRuns: 150 },
    );
  });

  it("Property 6: standalone parts are never grouped", () => {
    // **Validates: Requirements 4.1, 4.2, 4.3, 9.4**
    fc.assert(
      fc.property(specsArb, settingsArb, openArb, (specs, opts, ctx) => {
        const parts = build(specs);
        const rows = toRows(parts, opts, ctx);
        for (const p of parts.filter((x) => isShown(x) && isStandalone(x))) {
          const row = rows.find((r) => rowParts(r).some((q) => q.id === p.id))!;
          expect(row.kind).toBe(p.type === "tool" ? "tool" : p.type);
          expect(rowParts(row)).toEqual([p]);
        }
        // Dropping Hidden_Finish parts leaves the rows unchanged.
        expect(toRows(parts.filter((p) => !isHidden(p)), opts, ctx)).toEqual(rows);
        // No group spans a standalone part: its parts are adjacent among shown parts.
        const shown = parts.filter(isShown).map((p) => p.id);
        const groups = (rs: Row[]): Row[] => rs.flatMap((r) => (r.kind === "activity" ? [r, ...groups(r.children)] : r.kind === "exploration" ? [r] : []));
        for (const g of groups(rows)) {
          const ids = rowParts(g).map((p) => p.id);
          const start = shown.indexOf(ids[0]!);
          expect(shown.slice(start, start + ids.length)).toEqual(ids);
          expect(rowParts(g).some(isStandalone)).toBe(false);
        }
      }),
      run,
    );
  });

  it("Property 7: exploration groups hold only adjacent exploration tools", () => {
    // **Validates: Requirements 5.1, 5.2, 5.3, 5.4**
    fc.assert(
      fc.property(specsArb, fc.constantFrom<Verbosity>(...VERBOSITY), openArb, (specs, verbosity, ctx) => {
        const parts = build(specs);
        const shown = parts.filter(isShown);
        const exploreRows = (rs: Row[]): Row[] => rs.flatMap((r) => (r.kind === "activity" ? exploreRows(r.children) : r.kind === "exploration" ? [r] : []));
        const auto = exploreRows(toRows(parts, { grouping: "auto", verbosity }, ctx));
        for (const r of auto) {
          const ids = rowParts(r).map((p) => p.id);
          expect(rowParts(r).every(isExploration)).toBe(true);
          const start = shown.findIndex((p) => p.id === ids[0]);
          expect(shown.slice(start, start + ids.length).map((p) => p.id)).toEqual(ids);
        }
        // Maximal: the neighbours of each group are not exploration tools.
        for (const r of auto) {
          const ids = rowParts(r).map((p) => p.id);
          const start = shown.findIndex((p) => p.id === ids[0]);
          const before = shown[start - 1];
          const after = shown[start + ids.length];
          if (before) expect(isExploration(before)).toBe(false);
          if (after) expect(isExploration(after)).toBe(false);
        }
        expect(auto.flatMap(rowParts).map((p) => p.id)).toEqual(shown.filter(isExploration).map((p) => p.id));
        const none = toRows(parts, { grouping: "none", verbosity }, ctx);
        expect(exploreRows(none)).toEqual([]);
        const leafTools = (rs: Row[]): Row[] => rs.flatMap((r) => (r.kind === "activity" ? leafTools(r.children) : r.kind === "tool" ? [r] : []));
        expect(leafTools(none).filter((r) => isExploration((r as { part: Part }).part))).toHaveLength(shown.filter(isExploration).length);
      }),
      run,
    );
  });

  it("Property 8: low wraps every non-text run", () => {
    // **Validates: Requirements 6.1, 6.2, 6.3**
    fc.assert(
      fc.property(specsArb, fc.constantFrom<Grouping>(...GROUPING), openArb, (specs, grouping, ctx) => {
        const parts = build(specs);
        const shown = parts.filter(isShown);
        const rows = toRows(parts, { grouping, verbosity: "low" }, ctx);
        // Expected maximal runs of activity items.
        const runs: string[][] = [];
        let current: string[] | undefined;
        for (const p of shown) {
          if (isActivityItem(p)) (current ??= (runs.push([]), runs[runs.length - 1]!)).push(p.id);
          else current = undefined;
        }
        expect(rows.filter((r) => r.kind === "activity").map((r) => rowParts(r).map((p) => p.id))).toEqual(runs);
        for (const r of rows) {
          expect(["thought", "notice"]).not.toContain(r.kind);
          if (r.kind === "tool") expect(isStandalone(r.part)).toBe(true);
          expect(r.kind).not.toBe("exploration");
          if (r.kind === "activity") {
            expect(flat(r.children)).toEqual(r.parts.map((p) => p.id));
            if (grouping === "none") expect(r.children.some((c) => c.kind === "exploration")).toBe(false);
            else
              for (const c of r.children) if (c.kind === "tool") expect(isExploration(c.part)).toBe(false);
          }
        }
      }),
      run,
    );
  });

  it("Property 9: medium and high keep thoughts and other tools as own rows", () => {
    // **Validates: Requirements 7.1, 7.2, 7.3, 7.4**
    fc.assert(
      fc.property(specsArb, settingsArb, openArb, (specs, { grouping }, ctx) => {
        for (const verbosity of ["medium", "high"] as const) {
          const parts = build(specs);
          const rows = toRows(parts, { grouping, verbosity }, ctx);
          expect(rows.some((r) => r.kind === "activity")).toBe(false);
          const leaf = (kind: string) => rows.filter((r) => r.kind === kind).map((r) => (r as { part: Part }).part.id);
          expect(leaf("thought")).toEqual(parts.filter((p) => p.type === "reasoning").map((p) => p.id));
          const plainTools = parts.filter((p) => p.type === "tool" && (!isExploration(p) || grouping === "none")).map((p) => p.id);
          expect(leaf("tool")).toEqual(plainTools);
          expect(leaf("notice")).toEqual(parts.filter((p) => p.type === "notice").map((p) => p.id));
        }
      }),
      run,
    );
  });

  it("Property 10: forced parts are pinned", () => {
    // **Validates: Requirements 9.1**
    fc.assert(
      fc.property(specsArb, settingsArb, openArb, (specs, opts, ctx) => {
        const check = (rs: Row[]) => {
          for (const r of rs) {
            if (r.kind !== "exploration" && r.kind !== "activity") continue;
            expect(r.pinned.map((p) => p.id)).toEqual(r.parts.filter((p) => forcedVisible(p, ctx)).map((p) => p.id));
            if (r.kind === "activity") check(r.children);
          }
        };
        check(toRows(build(specs), opts, ctx));
      }),
      run,
    );
  });
});
