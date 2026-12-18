import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { editToInlineDiff, withLineNumbers, writeToInlineDiff, type DiffLine } from "./diff";

const RUNS = { numRuns: 100 };

// A text made of lines without \r or \n; the last line is non-empty so the trailing-newline
// normalisation of the diff helpers does not apply.
const lineArb = fc.string({ unit: fc.constantFrom(..."abc XYZ_-+@\t09"), maxLength: 8 });
const nonEmptyTextArb = fc
  .tuple(fc.array(lineArb, { maxLength: 6 }), fc.string({ unit: fc.constantFrom(..."abc XYZ_-+@09"), minLength: 1, maxLength: 8 }))
  .map(([init, last]) => [...init, last].join("\n"));
const anyTextArb = fc.oneof({ weight: 9, arbitrary: nonEmptyTextArb }, { weight: 1, arbitrary: fc.constant("") });

describe("diff properties", () => {
  // Feature: chat-timeline-parity, Property 4: Edit round-trip through the inline diff
  it("Property 4: edit round-trip through the inline diff", () => {
    fc.assert(
      fc.property(anyTextArb, anyTextArb, (oldS, newS) => {
        fc.pre(oldS !== newS);
        const lines = editToInlineDiff(oldS, newS);
        const oldBack = lines.filter((l) => l.kind === "del" || l.kind === "ctx").map((l) => l.text).join("\n");
        const newBack = lines.filter((l) => l.kind === "add" || l.kind === "ctx").map((l) => l.text).join("\n");
        expect(oldBack).toBe(oldS);
        expect(newBack).toBe(newS);
      }),
      RUNS,
    );
  });

  // Feature: chat-timeline-parity, Property 4: Edit round-trip through the inline diff (write)
  it("Property 4: write diff reconstructs the content", () => {
    fc.assert(
      fc.property(anyTextArb, (content) => {
        const lines = writeToInlineDiff(content);
        expect(lines.map((l) => l.text).join("\n")).toBe(content);
      }),
      RUNS,
    );
  });

  // Feature: chat-timeline-parity, Property 5: Diff line numbering is monotonic and internally consistent
  it("Property 5: line numbering is monotonic and consistent with the hunk header", () => {
    const kindArb = fc.constantFrom<"ctx" | "add" | "del">("ctx", "add", "del");
    fc.assert(
      fc.property(
        fc.integer({ min: 1, max: 5000 }),
        fc.integer({ min: 1, max: 5000 }),
        fc.array(fc.tuple(kindArb, lineArb), { minLength: 1, maxLength: 30 }),
        fc.array(fc.constantFrom<"meta">("meta"), { maxLength: 2 }),
        (a, c, body, metas) => {
          const b = body.filter(([k]) => k !== "add").length;
          const d = body.filter(([k]) => k !== "del").length;
          const input: DiffLine[] = [
            ...metas.map((): DiffLine => ({ kind: "meta", text: "--- a/f" })),
            { kind: "hunk", text: `@@ -${a},${b} +${c},${d} @@` },
            ...body.map(([kind, text]): DiffLine => ({ kind, text })),
          ];
          const out = withLineNumbers(input);
          expect(out).toHaveLength(input.length);

          for (const l of out) {
            if (l.kind === "hunk" || l.kind === "meta") {
              expect(l.oldLine).toBeUndefined();
              expect(l.newLine).toBeUndefined();
            }
          }
          const olds = out.filter((l) => l.kind === "del" || l.kind === "ctx").map((l) => l.oldLine);
          const news = out.filter((l) => l.kind === "add" || l.kind === "ctx").map((l) => l.newLine);
          expect(olds.every((n) => n !== undefined)).toBe(true);
          expect(news.every((n) => n !== undefined)).toBe(true);
          for (let i = 1; i < olds.length; i++) expect(olds[i]!).toBeGreaterThan(olds[i - 1]!);
          for (let i = 1; i < news.length; i++) expect(news[i]!).toBeGreaterThan(news[i - 1]!);
          if (olds.length > 0) expect(olds[0]).toBe(a);
          if (news.length > 0) expect(news[0]).toBe(c);
          expect(olds).toHaveLength(b);
          expect(news).toHaveLength(d);
          if (b > 0) expect(olds[b - 1]).toBe(a + b - 1);
          if (d > 0) expect(news[d - 1]).toBe(c + d - 1);
          // add lines have no oldLine, del lines no newLine
          for (const l of out) {
            if (l.kind === "add") expect(l.oldLine).toBeUndefined();
            if (l.kind === "del") expect(l.newLine).toBeUndefined();
          }
        },
      ),
      RUNS,
    );
  });
});
