import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { parseAnsi, stripAnsi } from "./ansi";

const ESC = "\x1b";
const plain = fc.string({ unit: fc.constantFrom(..."abcXYZ 019_-.,:;\n\t[]()é漢"), maxLength: 15 });
const sgr = fc.array(fc.integer({ min: 0, max: 110 }), { maxLength: 4 }).map((p) => `${ESC}[${p.join(";")}m`);
const csi = fc.tuple(fc.stringMatching(/^[0-9;?]{0,5}$/), fc.constantFrom("A", "H", "J", "K", "m", "h", "l")).map(([p, f]) => `${ESC}[${p}${f}`);
const osc = fc.tuple(plain.map((s) => s.replace(/[\x1b\x07]/g, "")), fc.constantFrom("\x07", `${ESC}\\`)).map(([b, t]) => `${ESC}]0;${b}${t}`);
const two = fc.constantFrom("c", "7", "8", "M").map((c) => `${ESC}${c}`);
const seq = fc.oneof(sgr, csi, osc, two);

describe("ansi properties", () => {
  it("Property 3: ANSI stripping preserves visible text", () => {
    // Feature: chat-timeline-parity, Property 3: ANSI stripping preserves visible text
    // Validates: Requirements 5.1, 5.2, 5.3
    fc.assert(
      fc.property(fc.array(fc.tuple(plain, seq), { maxLength: 8 }), plain, (pairs, tail) => {
        const input = pairs.map(([t, s]) => t + s).join("") + tail;
        const visible = pairs.map(([t]) => t).join("") + tail;
        expect(stripAnsi(input)).toBe(visible);
        expect(parseAnsi(input).map((r) => r.text).join("")).toBe(stripAnsi(input));
        expect(stripAnsi(input)).not.toContain(ESC);
      }),
      { numRuns: 200 },
    );
  });
});
