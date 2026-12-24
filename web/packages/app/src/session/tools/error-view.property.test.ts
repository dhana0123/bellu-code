import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { errorView } from "./tool-format";

const STATUSES = ["pending", "running", "streaming", "awaiting_permission", "completed", "error"];

describe("errorView", () => {
  // Feature: timeline-opencode-followups, Property 1: Error text is visible only after a click
  it("Feature: timeline-opencode-followups, Property 1: error text is visible only after a click", () => {
    fc.assert(
      fc.property(
        fc.oneof(fc.constantFrom(...STATUSES), fc.string()),
        fc.oneof(fc.constant(undefined), fc.constant(""), fc.stringMatching(/^[ \t\n]*$/), fc.string()),
        fc.boolean(),
        (status, text, expanded) => {
          const v = errorView(status, text, expanded);
          const danger = status === "error";
          const clickable = danger && (text ?? "").trim() !== "";
          expect(v.danger).toBe(danger);
          expect(v.clickable).toBe(clickable);
          expect(v.showText).toBe(clickable && expanded);
        },
      ),
      { numRuns: 200 },
    );
  });
});
