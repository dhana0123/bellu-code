import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { STATUSES } from "./model";
import { statusReducer, type StatusDrawer, type StatusEvent } from "./status-machine";
import { buildStatusRequest } from "./status-request";
describe("status request and drawer properties", () => {
  // Feature: scan-findings-parity, Property 28: Status save request omits reason and until outside snooze statuses
  // **Validates: Requirements 16.2, 16.3**
  it("carries reason and until only for ignored and accepted_risk", () => {
    fc.assert(
      fc.property(
        fc.constantFrom(...STATUSES),
        fc.option(fc.string({ minLength: 1 }), { nil: undefined }),
        fc.option(fc.date().map((d) => (Number.isNaN(d.getTime()) ? "2030-01-01T00:00:00Z" : d.toISOString())), {
          nil: undefined,
        }),
        (status, reason, until) => {
          const body = buildStatusRequest(status, reason, until);
          expect(body.status).toBe(status);
          if (status === "ignored" || status === "accepted_risk") {
            expect(body.reason).toBe(reason);
            expect(body.until).toBe(until);
          } else {
            expect(Object.keys(body)).toEqual(["status"]);
          }
        },
      ),
    );
  });
  // Feature: scan-findings-parity, Property 29: Stale drawer responses never change the open finding
  // **Validates: Requirements 16.5, 16.6, 16.7, 16.8**
  it("ignores results of another attempt and applies the current one", () => {
    const result = (attempt: number): fc.Arbitrary<StatusEvent> =>
      fc.oneof(
        fc.constant<StatusEvent>({ type: "saved", attempt, events: [] }),
        fc.constant<StatusEvent>({ type: "save-failed", attempt, message: "x", field: "reason" }),
        fc.constant<StatusEvent>({ type: "history-loaded", attempt, events: [] }),
        fc.constant<StatusEvent>({ type: "history-failed", attempt, message: "x" }),
      );
    fc.assert(
      fc.property(
        fc.nat(50),
        fc.nat(50),
        fc.boolean(),
        fc.boolean(),
        fc.nat(3),
        (n, delta, saving, otherOpen, pick) => {
          const other = n + 1 + delta;
          let state: StatusDrawer = statusReducer({ kind: "closed" }, { type: "open", id: "a", attempt: other });
          if (otherOpen) state = statusReducer(state, { type: "open", id: "b", attempt: n });
          const attempt = otherOpen ? n : other;
          if (saving) state = statusReducer(state, { type: "save", attempt });
          const stale = fc.sample(result(attempt === n ? other : n), 4)[pick]!;
          expect(statusReducer(state, stale)).toBe(state);
          const current = fc.sample(result(attempt), 4)[pick]!;
          expect(statusReducer(state, current)).not.toBe(state);
        },
      ),
    );
  });
  it("keeps the form on rejection and disables nothing afterwards", () => {
    let s = statusReducer({ kind: "closed" }, { type: "open", id: "a", attempt: 1 });
    s = statusReducer(s, { type: "save", attempt: 1 });
    expect(s.kind === "open" && s.save.kind).toBe("saving");
    s = statusReducer(s, { type: "save-failed", attempt: 1, message: "bad", field: "until" });
    expect(s.kind === "open" && s.save).toEqual({ kind: "rejected", message: "bad", field: "until" });
  });
});
