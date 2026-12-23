import type { Message } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { noticePlacement } from "./rows";
import { DETAILS, PLACEMENTS, type TimelineDetail } from "./timeline-settings";
// Feature: reasoning-timeline-parity, Property 24: Notice placement
// **Validates: Requirements 10.12, 10.13**
const placementArb = fc.constantFrom(...PLACEMENTS);
const withDetailsArb = fc.record({ placement: placementArb, details: fc.constantFrom(...DETAILS) });
const detailArb: fc.Arbitrary<TimelineDetail> = fc.record({
  shell: withDetailsArb,
  edit: withDetailsArb,
  thinking: withDetailsArb,
  subagents: fc.record({ placement: placementArb }),
  notices: fc.record({ placement: placementArb }),
  tools: fc.record({ placement: placementArb }),
  commentary: fc.record({ placement: placementArb }),
});
type Notice = { source?: "subagent" | "shell"; state?: "completed" | "aborted" | "failed" };
const noticeArb: fc.Arbitrary<Notice | undefined> = fc.option(
  fc.record(
    { source: fc.constantFrom("subagent" as const, "shell" as const), state: fc.constantFrom("completed" as const, "aborted" as const, "failed" as const) },
    { requiredKeys: [] },
  ),
  { nil: undefined },
);
let n = 0;
// `Message.notice` is not in the generated client types yet, hence the cast.
const synthetic = (notice: Notice | undefined): Message =>
  ({ id: `m${++n}`, role: "user", seq: n, session_id: "s", time_created: 0, ...(notice ? { notice } : {}) }) as Message;
describe("noticePlacement", () => {
  test("failed notices are separate; otherwise hidden exactly when the controlling Placement is hidden", () => {
    fc.assert(
      fc.property(noticeArb, detailArb, (notice, detail) => {
        const got = noticePlacement(synthetic(notice), detail);
        const control = notice?.source === "subagent" ? detail.subagents.placement : detail.notices.placement;
        const want = notice?.state === "failed" || control !== "hidden" ? "separate" : "hidden";
        expect(got).toBe(want);
      }),
      { numRuns: 200 },
    );
  });
});
