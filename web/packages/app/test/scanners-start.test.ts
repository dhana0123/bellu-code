import fc from "fast-check";
import { createRoot } from "solid-js";
import { describe, expect, it } from "vitest";
import { applyProgressLine, parseProgressLine } from "../src/scanners/progress";
import { createScannersStore, type ScanRoot } from "../src/scanners/store";
import { describeCve } from "../src/scanners/cve";
const memory = () => ({ getItem: () => null, setItem: () => undefined });
const idle: ScanRoot = { path: "/p", status: "completed", engines: [] };
const line = (v: unknown) => JSON.stringify({ schema_version: 1, ...(v as object) });
describe("progress lines", () => {
  it("decodes percent and engine events and ignores bad lines", () => {
    expect(parseProgressLine(line({ type: "progress", percent: 40 }))).toEqual({ type: "percent", percent: 40 });
    expect(parseProgressLine(line({ type: "event", event: { kind: "engine_start", engine: "iac" } }))).toEqual({
      type: "engine_start",
      engine: "iac",
    });
    expect(parseProgressLine("nope").type).toBe("other");
    expect(parseProgressLine(JSON.stringify({ schema_version: 2, type: "progress", percent: 1 })).type).toBe("other");
    expect(parseProgressLine(line({ type: "progress", percent: 101 })).type).toBe("other");
  });
  it("never moves the percent backwards", () => {
    fc.assert(
      fc.property(fc.array(fc.integer({ min: 0, max: 100 })), (percents) => {
        let run = undefined as ReturnType<typeof applyProgressLine>;
        let seen = 0;
        for (const percent of percents) {
          run = applyProgressLine(run, line({ type: "progress", percent }));
          const now = run?.percent ?? 0;
          expect(now).toBeGreaterThanOrEqual(seen);
          seen = now;
        }
      }),
    );
  });
});
describe("starting a scan", () => {
  // Like the server, the project list reports the project running once a scan was accepted.
  const make = (startProject: (b: unknown) => Promise<{ scanId?: string; skipped?: boolean }>) => {
    let status = "completed";
    return {
      scanners: async () => ({ items: [] }),
      roots: async () => ({ items: [{ ...idle, status }] }),
      startProject: (async (b: unknown) => {
        const result = await startProject(b);
        if (result.scanId) status = "running";
        return result;
      }) as never,
    };
  };
  it("sends the checked engines and shows the project running with live progress", async () => {
    let body: unknown;
    await createRoot(async (dispose) => {
      const store = createScannersStore(
        make(async (b) => ((body = b), { scanId: "s1" })),
        memory(),
      );
      await store.load();
      await store.start();
      expect(body).toMatchObject({ directory: "/p" });
      // Every engine is checked by default, Code analysis included.
      expect((body as { engines: string[] }).engines).toContain("code");
      expect(store.project()?.status).toBe("running");
      store.applyEvent({
        type: "scan.progress",
        data: { root: "/p", line: line({ type: "event", event: { kind: "engine_start", engine: "iac" } }) },
      } as never);
      store.applyEvent({ type: "scan.progress", data: { root: "/p", line: line({ type: "progress", percent: 30 }) } } as never);
      expect(store.progress()).toMatchObject({ started: ["iac"], percent: 30 });
      dispose();
    });
  });
  it("keeps the error of an unavailable scanner and does not mark the project running", async () => {
    await createRoot(async (dispose) => {
      const store = createScannersStore(
        make(async () => Promise.reject(new Error("bellu-scan is unavailable"))),
        memory(),
      );
      await store.load();
      await store.start();
      expect((store.startError() as Error).message).toBe("bellu-scan is unavailable");
      expect(store.project()?.status).toBe("completed");
      dispose();
    });
  });
  it("reports a skipped scan", async () => {
    await createRoot(async (dispose) => {
      const store = createScannersStore(make(async () => ({ skipped: true })), memory());
      await store.load();
      await store.start();
      expect(store.notice()).toMatch(/nothing changed/i);
      dispose();
    });
  });
});
describe("CVE state", () => {
  it("words stale and missing data", () => {
    expect(describeCve({ mode: "db", dbInstalled: false, dataAgeHours: 0, stale: false, staleLimitHours: 72 })).not.toMatch(/No CVE/);
    expect(describeCve({ mode: "db", dbInstalled: true, dataAgeHours: 100, stale: true, staleLimitHours: 72 })).toMatch(/stale/);
  });
});
