import { describe, it } from "vitest";
import fc from "fast-check";
import { EMPTY_OUTPUT, mergeShellOutput, type ShellOutputState } from "./shell-output";

// Feature: timeline-opencode-followups, Property 9: Output merging keeps a bounded tail
// **Validates: Requirements 7.4, 7.5, 7.6, 7.7**
describe("Feature: timeline-opencode-followups, Property 9", () => {
  const pageArb = fc.record({
    output: fc.string({ maxLength: 40 }).map((s) => s.replace(/\u001b/g, "")),
    advance: fc.nat(30),
    truncated: fc.boolean(),
    exited: fc.boolean(),
    extra: fc.nat(5),
  });

  it("keeps the last limit chars, monotonic cursor, omitted and done rules", () => {
    fc.assert(
      fc.property(fc.array(pageArb, { maxLength: 12 }), fc.integer({ min: 0, max: 60 }), (pages, limit) => {
        let state: ShellOutputState = EMPTY_OUTPUT;
        let all = "";
        let cursor = 0;
        let trimmed = false;
        let sawTruncatedLater = false;
        let expectDone = false;
        for (const p of pages) {
          const start = state.cursor;
          cursor += p.advance;
          const size = cursor + p.extra;
          const prev = state;
          state = mergeShellOutput(
            state,
            { output: p.output, cursor, size, truncated: p.truncated },
            start,
            p.exited,
            limit,
          );
          all += p.output;
          if (p.truncated && start > 0) sawTruncatedLater = true;
          if (all.length > limit) trimmed = true;
          if (p.exited && cursor >= size) expectDone = true;
          if (state.cursor < prev.cursor) return false;
          if (state.text !== (limit > 0 ? all.slice(Math.max(0, all.length - limit)) : "")) return false;
          if (state.omitted !== (sawTruncatedLater || trimmed)) return false;
          if (state.done !== expectDone) return false;
        }
        return true;
      }),
      { numRuns: 100 },
    );
  });
});
