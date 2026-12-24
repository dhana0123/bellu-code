import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { collapseShellOutput, shellCommandLine, shellOutput, stoppedShell, stripAnsi } from "./shell-display";
const ESC = "\x1b";
const RUNS = { numRuns: 100 };
const unit = fc.constantFrom(..."abcXYZ 019_-.,:;\n\té漢😀");
const text = (max: number) => fc.string({ unit, maxLength: max });
const longText = fc.array(text(150), { minLength: 0, maxLength: 40 }).map((l) => l.join("\n"));
const sgr = fc.array(fc.integer({ min: 0, max: 110 }), { maxLength: 4 }).map((p) => `${ESC}[${p.join(";")}m`);
const csi = fc.tuple(fc.stringMatching(/^[0-9;]{0,4}$/), fc.constantFrom("A", "H", "J", "K")).map(([p, f]) => `${ESC}[${p}${f}`);
const ansiText = fc.array(fc.tuple(text(10), fc.oneof(sgr, csi)), { maxLength: 8 }).chain((pairs) =>
  text(10).map((tail) => ({ input: pairs.map(([t, s]) => t + s).join("") + tail, visible: pairs.map(([t]) => t).join("") + tail })),
);
const lines = (s: string) => s.split("\n").length;
const cps = (s: string) => Array.from(s).length;
const command = fc.string({ unit, minLength: 1, maxLength: 400 }).filter((c) => c.length > 0);
const maxChars = fc.integer({ min: 200, max: 3000 });

describe("shell-display properties", () => {
  it("Property 14: Shell collapse stays within the caps and keeps the command", () => {
    // Feature: timeline-opencode-layout, Property 14: Shell collapse stays within the caps and keeps the command
    // Validates: Requirements 12.6, 12.8
    fc.assert(
      fc.property(command, longText, maxChars, (cmd, out, max) => {
        const r = collapseShellOutput(cmd, out, 10, max);
        expect(r.input.length).toBeGreaterThan(0);
        const total = lines(r.input) + (r.output ? lines(r.output) + 1 : 0);
        expect(total).toBeLessThanOrEqual(10);
        expect(cps(r.input) + (r.output ? cps(r.output) + 1 : 0)).toBeLessThanOrEqual(max);
        if (r.input !== cmd) {
          expect(r.input.endsWith("…")).toBe(true);
          expect(cmd.startsWith(r.input.slice(0, -1))).toBe(true);
        }
        const fits = lines(cmd) <= 2 && !r.overflow;
        if (fits) expect(r.input).toBe(cmd);
        if (!r.overflow) expect(r.output).toBe(out);
      }),
      RUNS,
    );
  });

  it("Property 15: Collapsed output keeps the tail", () => {
    // Feature: timeline-opencode-layout, Property 15: Collapsed output keeps the tail
    // Validates: Requirements 12.7
    fc.assert(
      fc.property(fc.array(text(60), { minLength: 15, maxLength: 60 }), fc.boolean(), maxChars, (ls, withCmd, max) => {
        const out = ls.join("\n");
        const r = collapseShellOutput(withCmd ? "ls -la" : "", out, 10, max);
        expect(r.overflow).toBe(true);
        const m = /^\((\d+) earlier (line|lines)\)/.exec(r.output);
        expect(m).not.toBeNull();
        const n = Number(m![1]);
        expect(n).toBeGreaterThanOrEqual(1);
        expect(m![2]).toBe(n === 1 ? "line" : "lines");
        const tail = r.output.slice(r.output.indexOf(")") + 1).replace(/^\n/, "");
        if (tail) expect(out.endsWith(tail)).toBe(true);
      }),
      RUNS,
    );
  });

  it("Property 16: ANSI is stripped", () => {
    // Feature: timeline-opencode-layout, Property 16: ANSI is stripped
    // Validates: Requirements 12.5, 12.11, 12.12
    fc.assert(
      fc.property(ansiText, fc.constantFrom("running", "completed", "error", "streaming"), fc.boolean(), (a, status, bg) => {
        const s = stripAnsi(a.input);
        expect(s).not.toContain(ESC);
        expect(s).toBe(a.visible);
        expect(stripAnsi(s)).toBe(s);
        const plain = text(30);
        const shown = shellOutput({ status, output: a.input, background: bg, expanded: true });
        expect(shown).not.toContain(ESC);
        if (status === "streaming") expect(shown).toBe("");
        expect(shellOutput({ status, output: a.input, background: true, expanded: false })).toBe("");
        void plain;
      }),
      RUNS,
    );
    fc.assert(
      fc.property(text(40), (t) => {
        const clean = t.replace(/\x1b/g, "");
        expect(stripAnsi(clean)).toBe(clean);
      }),
      RUNS,
    );
  });

  it("Property 17: Command line format", () => {
    // Feature: timeline-opencode-layout, Property 17: Command line format
    // Validates: Requirements 12.1, 12.2, 12.4
    const workdir = fc.oneof(fc.constant(""), fc.constant("."), fc.constant(undefined), fc.string({ unit: fc.constantFrom(..."ab/_-"), minLength: 1, maxLength: 12 }).filter((w) => w !== "."));
    fc.assert(
      fc.property(command, workdir, fc.boolean(), (cmd, wd, running) => {
        const line = shellCommandLine(cmd, wd, running);
        expect(line.startsWith("$ ")).toBe(!running);
        expect(line.endsWith(cmd)).toBe(true);
        expect(line.includes(`cd ${wd} && `)).toBe(!!wd && wd !== ".");
        expect(shellCommandLine("", wd, running)).toBe("");
        expect(shellCommandLine(undefined, wd, running)).toBe("");
      }),
      RUNS,
    );
  });

  it("Property 18: Stopped shell split", () => {
    // Feature: timeline-opencode-layout, Property 18: Stopped shell split
    // Validates: Requirements 12.13, 12.14
    const notice = fc.string({ unit: fc.constantFrom(..."abc ()[]!."), minLength: 1, maxLength: 20 });
    const body = fc.string({ unit: fc.constantFrom(..."abc \n"), maxLength: 30 });
    fc.assert(
      fc.property(body, notice, fc.constantFrom("completed", "running", "streaming", "pending"), (o, n, other) => {
        const error = o + n;
        const trimmed = o.replace(/\n+$/, "");
        expect(stoppedShell("error", error, { interrupted: true, notice: n })).toEqual({ output: trimmed, notice: n });
        expect(stoppedShell(other, error, { interrupted: true, notice: n })).toBeUndefined();
        expect(stoppedShell("error", error, { notice: n })).toBeUndefined();
        expect(stoppedShell("error", error, { interrupted: false, notice: n })).toBeUndefined();
        expect(stoppedShell("error", error, { interrupted: true, notice: n + "#" })).toBeUndefined();
      }),
      RUNS,
    );
  });
});
