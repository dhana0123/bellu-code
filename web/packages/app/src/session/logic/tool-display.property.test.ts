import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { blockHeader, canonicalToolName, formatTodoMarker, inlineToolLabel, isDenied, patchFileHeader, primitiveInputSummary } from "./tool-display";
const RUNS = { numRuns: 100 };
const fmt = (p: string | undefined) => p ?? "";
const word = fc.string({ unit: fc.constantFrom(..."abcdef/._-é漢 "), minLength: 1, maxLength: 12 }).filter((s) => s.trim() !== "");
const prim = fc.oneof(word, fc.integer({ min: -5, max: 500 }), fc.boolean());
const input = fc.dictionary(fc.constantFrom("filePath", "path", "pattern", "url", "query", "offset", "limit", "description", "agent", "x", "y"), prim, { maxKeys: 6 });
const meta = fc.record({ count: fc.integer({ min: 0, max: 50 }), matches: fc.integer({ min: 0, max: 50 }), provider: fc.constantFrom("opencode", "exa", undefined) }, { requiredKeys: [] });
const tools = ["shell", "bash", "task", "subagent", "apply_patch", "patch", "read", "glob", "grep", "write", "edit", "webfetch", "websearch", "todowrite", "question", "skill", "mcp_thing", "custom"];
const tool = fc.constantFrom(...tools);

describe("tool-display properties", () => {
  it("Property 19: Inline label is deterministic per tool", () => {
    // Feature: timeline-opencode-layout, Property 19: Inline label is deterministic per tool
    // Validates: Requirements 12.15, 12.16, 12.17, 12.18, 12.19
    fc.assert(
      fc.property(tool, input, meta, (t, i, m) => {
        const a = inlineToolLabel(t, i, m, fmt);
        expect(inlineToolLabel(t, { ...i }, { ...m }, fmt)).toEqual(a);
        const alias: Record<string, string> = { bash: "shell", task: "subagent", apply_patch: "patch" };
        if (alias[t]) expect(inlineToolLabel(alias[t], i, m, fmt)).toEqual(a);
        expect(canonicalToolName(alias[t] ?? t)).toBe(canonicalToolName(t));
      }),
      RUNS,
    );
    fc.assert(
      fc.property(fc.constantFrom("glob", "grep"), input, fc.integer({ min: 0, max: 99 }), (t, i, n) => {
        const label = inlineToolLabel(t, i, { count: n, matches: n }, fmt).label;
        expect(label.endsWith(n === 1 ? " (1 match)" : ` (${n} matches)`)).toBe(true);
      }),
      RUNS,
    );
    fc.assert(
      fc.property(fc.constantFrom("mcp_thing", "custom", "zzz"), input, (t, i) => {
        const s = primitiveInputSummary(i);
        const label = inlineToolLabel(t, i, {}, fmt).label;
        expect(label).toBe(s ? `${t} ${s.replace(/\s+/g, " ")}` : t);
        if (Object.keys(i).length === 0) expect(label).toBe(t);
      }),
      RUNS,
    );
  });

  it("Property 20: Denied tools are not failures", () => {
    // Feature: timeline-opencode-layout, Property 20: Denied tools are not failures
    // Validates: Requirements 12.22, 12.23
    const markers = ["QuestionRejectedError", "rejected permission", "specified a rule", "user dismissed"];
    const noise = fc.string({ maxLength: 30 });
    fc.assert(
      fc.property(noise, noise, fc.constantFrom(...markers), (a, b, mk) => {
        expect(isDenied(a + mk + b)).toBe(true);
        expect(isDenied(a + b)).toBe(markers.some((m) => (a + b).includes(m)));
        // a Failed_Tool is an error that is not denied
        const failed = (e: string) => !isDenied(e);
        expect(failed(a + mk + b)).toBe(false);
      }),
      RUNS,
    );
    expect(isDenied(undefined)).toBe(false);
  });

  it("Property 21: Block headers", () => {
    // Feature: timeline-opencode-layout, Property 21: Block headers
    // Validates: Requirements 12.24, 12.25, 12.26, 12.32
    fc.assert(
      fc.property(word, fc.string({ maxLength: 8 }), (p, other) => {
        expect(blockHeader("write", { filePath: p }, {}, "completed", fmt)).toBe(`# Wrote ${p}`);
        expect(blockHeader("edit", { filePath: p }, {}, "completed", fmt)).toBe(`← Edit ${p}`);
        expect(patchFileHeader("add", p)).toBe(`# Created ${p}`);
        expect(patchFileHeader("delete", p)).toBe(`# Deleted ${p}`);
        const t = other === "add" || other === "delete" ? "update" : other;
        expect(patchFileHeader(t, p)).toBe(`← Patched ${p}`);
      }),
      RUNS,
    );
    const marks: Record<string, string> = { completed: "[✓]", in_progress: "[•]", cancelled: "[-]" };
    fc.assert(
      fc.property(fc.oneof(fc.constantFrom("completed", "in_progress", "cancelled", "pending"), fc.string({ maxLength: 8 })), (s) => {
        const m = formatTodoMarker(s);
        expect(m).toBe(marks[s] ?? "[ ]");
        expect(formatTodoMarker(s)).toBe(m);
      }),
      RUNS,
    );
  });

  it("fixed OpenCode labels", () => {
    expect(inlineToolLabel("read", { filePath: "a.ts", offset: 5, limit: 10 }, {}, fmt).label).toBe("Read a.ts:5-14");
    expect(inlineToolLabel("glob", { pattern: "*.ts" }, { count: 3 }, fmt).label).toBe('Glob "*.ts" (3 matches)');
    expect(inlineToolLabel("websearch", { query: "q" }, { provider: "exa" }, fmt).label).toBe('Web Search via Exa "q"');
    expect(inlineToolLabel("task", { agent: "explore", description: "Find" }, { model: "m1", cost: 0.5 }, fmt).label).toBe("Explore Subagent — Find · m1 · $0.50");
  });
});
