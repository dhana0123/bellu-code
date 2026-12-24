import fc from "fast-check";
import { describe, expect, it, vi } from "vitest";
import { RequestError, type ScanRoot, type StartProjectBody, type StartProjectResult } from "@bellucode/client";
import { autoScanAllows, createOpenScan } from "./open-scan";

const reqErr = (status: number, code = "x") =>
  new RequestError("server", "experimental.scans.projects", status, { error: { code, message: "m", retryable: false } });
const root = (path: string, autoScan?: boolean): ScanRoot => ({ path, status: "never", engines: [], autoScan }) as ScanRoot;

type Step = "started" | "skipped" | "queue_full" | "transport" | "failed" | "unavailable";
const respond = (step: Step): Promise<StartProjectResult> => {
  switch (step) {
    case "started": return Promise.resolve({ scanId: "s" });
    case "skipped": return Promise.resolve({ skipped: true });
    case "queue_full": return Promise.reject(reqErr(409, "queue_full"));
    case "transport": return Promise.reject(new TypeError("net"));
    case "failed": return Promise.reject(reqErr(500));
    case "unavailable": return Promise.reject(reqErr(404));
  }
};
const quiet = () => {};
const dirs = fc.constantFrom("/a", "/b", "/c");

describe("open-scan examples", () => {
  it("posts force false with no engines", async () => {
    const scan = vi.fn<(b: StartProjectBody) => Promise<StartProjectResult>>(async () => ({ scanId: "s" }));
    await createOpenScan({ scan, rootsOf: () => [], log: quiet }).openProject("/a");
    expect(scan).toHaveBeenCalledWith({ directory: "/a", force: false });
  });
  it("sends the saved engine choice of the directory", async () => {
    const scan = vi.fn<(b: StartProjectBody) => Promise<StartProjectResult>>(async () => ({ scanId: "s" }));
    const engines = (dir: string) => (dir === "/a" ? ["secrets", "vuln"] : undefined);
    const o = createOpenScan({ scan, rootsOf: () => [], engines, log: quiet });
    await o.openProject("/a");
    await o.openProject("/b");
    expect(scan).toHaveBeenNthCalledWith(1, { directory: "/a", force: false, engines: ["secrets", "vuln"] });
    expect(scan).toHaveBeenNthCalledWith(2, { directory: "/b", force: false });
  });
  it("sends no engines for an empty choice", async () => {
    const scan = vi.fn<(b: StartProjectBody) => Promise<StartProjectResult>>(async () => ({ scanId: "s" }));
    await createOpenScan({ scan, rootsOf: () => [], engines: () => [], log: quiet }).openProject("/a");
    expect(scan).toHaveBeenCalledWith({ directory: "/a", force: false });
  });
  it("skips empty, missing and opted-out directories", async () => {
    const scan = vi.fn(async () => ({ scanId: "s" }));
    const o = createOpenScan({ scan, rootsOf: () => [root("/off", false)], log: quiet });
    await o.openProject("");
    await o.openProject("/m", { missing: true });
    await o.openProject("/off");
    expect(scan).not.toHaveBeenCalled();
  });
  it("logs a failure once and does not throw", async () => {
    const log = vi.fn();
    const o = createOpenScan({ scan: () => respond("failed"), rootsOf: () => [], log });
    await expect(o.openProject("/a")).resolves.toBeUndefined();
    expect(log).toHaveBeenCalledTimes(1);
  });
  it("stays silent for skipped", async () => {
    const log = vi.fn();
    await createOpenScan({ scan: () => respond("skipped"), rootsOf: () => [], log }).openProject("/a");
    expect(log).not.toHaveBeenCalled();
  });
});

// Feature: scan-findings-parity, Property 16: Auto-scan gate follows the explicit opt-out rule
describe("Property 16", () => {
  it("is false only when a root with that path has autoScan false", () => {
    // Validates: Requirements 8.1
    const rootArb = fc.record({ path: dirs, autoScan: fc.option(fc.boolean(), { nil: undefined }) });
    fc.assert(
      fc.property(fc.array(rootArb, { maxLength: 6 }), fc.constantFrom("/a", "/b", "/c", "/d"), (rs, dir) => {
        const roots = rs.map((r) => root(r.path, r.autoScan));
        const first = roots.find((r) => r.path === dir);
        expect(autoScanAllows(roots, dir)).toBe(first?.autoScan !== false);
      }),
      { numRuns: 100 },
    );
  });
});

// Feature: scan-findings-parity, Property 17: Open-scan asks each directory at most once per session, except after a retryable failure
describe("Property 17", () => {
  it("asks once per directory unless the previous answer was retryable", async () => {
    // Validates: Requirements 8.2, 8.3, 8.8
    const call = fc.record({
      dir: dirs,
      missing: fc.boolean(),
      step: fc.constantFrom<Step>("started", "skipped", "queue_full", "transport", "failed"),
    });
    await fc.assert(
      fc.asyncProperty(fc.array(call, { maxLength: 20 }), async (calls) => {
        const requests: string[] = [];
        let next: Step = "started";
        const o = createOpenScan({
          scan: (b) => (requests.push(b.directory), respond(next)),
          rootsOf: () => [],
          log: quiet,
        });
        const settled = new Set<string>();
        let expected = 0;
        for (const c of calls) {
          next = c.step;
          const before = requests.length;
          await o.openProject(c.dir, { missing: c.missing });
          const shouldAsk = !c.missing && !settled.has(c.dir);
          expect(requests.length - before).toBe(shouldAsk ? 1 : 0);
          if (shouldAsk) {
            expected++;
            if (c.step !== "queue_full" && c.step !== "transport") settled.add(c.dir);
          }
        }
        expect(requests.length).toBe(expected);
      }),
      { numRuns: 100 },
    );
  });
});

// Feature: scan-findings-parity, Property 18: A disabling outcome stops every later open-scan request
describe("Property 18", () => {
  it("sends nothing after unavailable", async () => {
    // Validates: Requirements 8.4
    const call = fc.record({
      dir: dirs,
      step: fc.constantFrom<Step>("started", "skipped", "queue_full", "transport", "failed", "unavailable"),
    });
    await fc.assert(
      fc.asyncProperty(fc.array(call, { maxLength: 20 }), async (calls) => {
        let n = 0;
        let next: Step = "started";
        const o = createOpenScan({ scan: () => (n++, respond(next)), rootsOf: () => [], log: quiet });
        let disabled = false;
        for (const c of calls) {
          next = c.step;
          const before = n;
          await o.openProject(c.dir);
          if (disabled) expect(n).toBe(before);
          else if (n > before && c.step === "unavailable") disabled = true;
        }
      }),
      { numRuns: 100 },
    );
  });
});
describe("savedEngines", () => {
  it("reads the Scanners page choice of one path and ignores unset or empty ones", async () => {
    const { savedEngines, STORAGE_KEY } = await import("./engine-choice");
    const data = new Map<string, string>([[STORAGE_KEY, JSON.stringify({ "/a": ["code"], "/b": [] })]]);
    const storage = { getItem: (k: string) => data.get(k) ?? null, setItem: () => {} };
    expect(savedEngines("/a", storage)).toEqual(["code"]);
    expect(savedEngines("/b", storage)).toBeUndefined();
    expect(savedEngines("/c", storage)).toBeUndefined();
    expect(savedEngines("/a", { getItem: () => "not json", setItem: () => {} })).toBeUndefined();
  });
});
