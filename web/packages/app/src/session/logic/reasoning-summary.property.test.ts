import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { reasoningSummary } from "./reasoning-summary";

describe("reasoningSummary", () => {
  it("Property 13: Reasoning title split", () => {
    // Feature: timeline-opencode-layout, Property 13: Reasoning title split
    // **Validates: Requirements 8.2, 8.7**
    const title = fc.string({ maxLength: 30 }).map((s) => s.replace(/[*\n\r]/g, "")).filter((s) => s.trim() !== "");
    fc.assert(
      fc.property(title, fc.string({ maxLength: 60 }), (t, body) => {
        const r = reasoningSummary(`**${t}**\n\n${body}`);
        expect(r.title).toBe(t.trim());
        expect(r.body).toBe(body.trim() === "" ? "" : body.trimEnd());
      }),
      { numRuns: 200 },
    );
    fc.assert(
      fc.property(fc.string({ maxLength: 60 }).filter((s) => !s.trim().startsWith("**")), (text) => {
        expect(reasoningSummary(text)).toEqual({ title: null, body: text.trim() });
      }),
      { numRuns: 200 },
    );
  });
  it("accepts a complete title while streaming", () => {
    expect(reasoningSummary("**Inspecting**")).toEqual({ title: "Inspecting", body: "" });
  });
});
