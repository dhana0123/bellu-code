import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { RequestError } from "@bellucode/client";
import { classifyTrigger } from "./outcome";

const err = (status: number, code = "x", message = "msg") =>
  new RequestError("server", "experimental.scans.projects", status, { error: { code, message, retryable: false } });

describe("classifyTrigger", () => {
  it("maps each documented response", () => {
    expect(classifyTrigger({ scanId: "s1", directory: "/a" })).toEqual({ type: "started", scanId: "s1" });
    expect(classifyTrigger({ skipped: true })).toEqual({ type: "skipped" });
    expect(classifyTrigger(err(409, "scanner_unavailable"))).toEqual({ type: "unavailable" });
    expect(classifyTrigger(err(409, "queue_full"))).toEqual({ type: "queue_full" });
    expect(classifyTrigger(err(404))).toEqual({ type: "unavailable" });
    expect(classifyTrigger(err(400, "validation", "directory is required"))).toEqual({
      type: "invalid",
      message: "directory is required",
    });
    expect(classifyTrigger(err(500))).toEqual({ type: "failed" });
    expect(classifyTrigger(new TypeError("boom"))).toEqual({ type: "failed" });
  });
});

// Feature: scan-findings-parity, Property 7: Trigger outcome classification is total and consistent
describe("Property 7: trigger outcome classification", () => {
  const types = ["started", "skipped", "unavailable", "queue_full", "invalid", "failed"];
  const code = fc.oneof(fc.constantFrom("scanner_unavailable", "queue_full", "validation"), fc.string());
  const failure = fc.oneof(
    fc.record({ status: fc.integer({ min: 0, max: 599 }), code, message: fc.string() }).map((r) => err(r.status, r.code, r.message)),
    fc.string().map((m) => new Error(m)),
    fc.anything(),
  );
  const result = fc.record(
    { scanId: fc.option(fc.string(), { nil: undefined }), skipped: fc.option(fc.boolean(), { nil: undefined }), directory: fc.string() },
    { requiredKeys: [] },
  );

  /**
   * **Validates: Requirements 4.1, 4.2, 4.3, 4.4, 4.5, 4.6, 4.7**
   */
  it("returns exactly one variant matching the status/code table", () => {
    fc.assert(
      fc.property(fc.oneof(result, failure), (input) => {
        const out = classifyTrigger(input);
        expect(types).toContain(out.type);
        if (input instanceof RequestError) {
          const c = input.body.error.code;
          const expected =
            input.status === 404 || (input.status === 409 && c === "scanner_unavailable")
              ? "unavailable"
              : input.status === 409 && c === "queue_full"
                ? "queue_full"
                : input.status === 400
                  ? "invalid"
                  : "failed";
          expect(out.type).toBe(expected);
          if (out.type === "invalid") expect(out.message).toBe(input.body.error.message || input.message);
        } else if (out.type === "started") {
          expect((input as { scanId: string }).scanId).toBe(out.scanId);
          expect(out.scanId).not.toBe("");
        } else if (out.type === "skipped") {
          expect((input as { skipped: boolean }).skipped).toBe(true);
        }
      }),
      { numRuns: 200 },
    );
  });
});
