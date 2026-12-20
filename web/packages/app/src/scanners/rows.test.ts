import type { ScanRoot } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { TILE_HUES, type ProjectEntry } from "../shell/logic/projects";
import { joinRows, rowSummary } from "./rows";

const project = (root: string, i = 0): ProjectEntry => ({
  key: `k${i}`,
  name: `p${i}`,
  hue: "blue",
  lastActivity: 0,
  root,
  color: "",
  lastUsed: 0,
  current: false,
  git: false,
  missing: false,
  sessionCount: 0,
});
const scanRoot = (path: string, extra: Partial<ScanRoot> = {}): ScanRoot => ({ path, status: "never", engines: [], ...extra });

const pathArb = fc.constantFrom("/a", "/b", "/c", "/d", "/e", "/f");
const projectsArb: fc.Arbitrary<ProjectEntry[]> = fc
  .uniqueArray(fc.tuple(pathArb, fc.constantFrom(...TILE_HUES)), { maxLength: 6, selector: ([p]) => p })
  .map((items) => items.map(([p, hue], i) => ({ ...project(p, i), key: p, hue })));
const rootsArb = fc.uniqueArray(pathArb, { maxLength: 6 }).map((paths) => paths.map((p) => scanRoot(p)));
const severityArb = fc.dictionary(fc.constantFrom("critical", "high", "medium", "low", "info", "other"), fc.nat(1000));
const rootArb = fc.record(
  {
    path: pathArb,
    status: fc.constantFrom("never", "queued", "running", "succeeded", "failed"),
    percent: fc.double({ min: -50, max: 150, noNaN: true }),
    severity: severityArb,
    engines: fc.constant([]),
  },
  { requiredKeys: ["path", "status", "engines"] },
) as fc.Arbitrary<ScanRoot>;

describe("joinRows", () => {
  test("Property 1: partitions projects and roots", () => {
    // **Validates: Requirements 1.1, 1.3, 1.5**
    fc.assert(
      fc.property(projectsArb, rootsArb, (projects, roots) => {
        const rows = joinRows(projects, roots);
        const projectRows = rows.filter((r) => r.kind === "project");
        const folders = rows.filter((r) => r.kind === "folder");
        expect(rows.slice(0, projects.length)).toEqual(projectRows);
        expect(projectRows.map((r) => r.project.key)).toEqual(projects.map((p) => p.key));
        for (const r of projectRows) {
          expect(r.root?.path).toBe(roots.find((x) => x.path === r.project.root)?.path);
        }
        const placed = [...projectRows.flatMap((r) => (r.root ? [r.root.path] : [])), ...folders.map((r) => r.root.path)];
        expect([...placed].sort()).toEqual(roots.map((r) => r.path).sort());
        for (const f of folders) expect(projects.some((p) => p.root === f.root.path)).toBe(false);
      }),
      { numRuns: 200 },
    );
  });

  test("keeps an unmatched project without a root", () => {
    expect(joinRows([project("/x")], [])).toEqual([{ kind: "project", project: project("/x"), root: undefined }]);
  });
});

describe("rowSummary", () => {
  test("Property 2: status, total and percent derive from the root", () => {
    // **Validates: Requirements 2.1, 2.4, 2.5**
    fc.assert(
      fc.property(rootArb, (root) => {
        const s = rowSummary(root);
        const expected = root.status === "succeeded" ? "done" : root.status;
        expect(s.status).toBe(expected);
        const sum = Object.values(root.severity ?? {}).reduce((a, b) => a + b, 0);
        expect(s.total).toBe(sum);
        expect(s.chips.reduce((a, c) => a + c.count, 0)).toBe(sum);
        expect(s.chips.every((c) => c.count > 0)).toBe(true);
        if (root.status === "running" && root.percent !== undefined) {
          expect(s.percent).toBe(Math.round(Math.min(100, Math.max(0, root.percent))));
        } else {
          expect(s.percent).toBeUndefined();
        }
      }),
      { numRuns: 200 },
    );
  });

  test("missing root reads as never scanned", () => {
    expect(rowSummary(undefined)).toMatchObject({ status: "never", label: "Never scanned", total: 0, chips: [] });
  });

  test("last scan time prefers endedAt, error only when failed", () => {
    const base = { startedAt: "2024-01-01T00:00:00Z", endedAt: "2024-01-01T00:01:00Z", error: "boom" };
    expect(rowSummary(scanRoot("/a", { ...base, status: "failed" }))).toMatchObject({ lastScanAt: base.endedAt, error: "boom" });
    expect(rowSummary(scanRoot("/a", { startedAt: base.startedAt, status: "succeeded" })).lastScanAt).toBe(base.startedAt);
    expect(rowSummary(scanRoot("/a", { ...base, status: "running" }))).toMatchObject({ lastScanAt: undefined, error: undefined });
  });

  test("orders chips by severity and flags partial", () => {
    const s = rowSummary(scanRoot("/a", { status: "succeeded", partial: true, severity: { low: 2, critical: 1, high: 0 } }));
    expect(s.chips).toEqual([
      { severity: "critical", count: 1 },
      { severity: "low", count: 2 },
    ]);
    expect(s.partial).toBe(true);
  });
});
