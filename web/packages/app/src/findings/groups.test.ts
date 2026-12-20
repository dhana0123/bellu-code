import { describe, expect, it } from "vitest";
import { groupRows, shortAge, shortId } from "./groups";
import type { Finding } from "./model";

const row = (id: string, over: Partial<Finding> = {}): Finding => ({
  id,
  ruleId: "r",
  title: id,
  description: "",
  category: "",
  type: "code",
  severity: "high",
  status: "open",
  assetId: "a",
  source: "scan",
  firstSeen: "",
  lastSeen: "",
  occurrences: 1,
  evidence: [],
  ...over,
});

describe("groupRows", () => {
  it("orders status groups by work order, keeps row order and drops empty groups", () => {
    const rows = [row("a"), row("b", { status: "resolved" }), row("c", { status: "in_progress" }), row("d")];
    const groups = groupRows(rows, "status");
    expect(groups.map((g) => g.key)).toEqual(["in_progress", "open", "resolved"]);
    expect(groups[1]!.rows.map((r) => r.id)).toEqual(["a", "d"]);
  });
  it("groups by severity, puts unknown values in Other, and gives one group without grouping", () => {
    const rows = [row("a", { severity: "low" }), row("b", { severity: "critical" }), row("c", { status: "weird" as never })];
    expect(groupRows(rows, "severity").map((g) => g.key)).toEqual(["critical", "high", "low"]);
    expect(groupRows(rows, "status").map((g) => g.key)).toEqual(["open", "other"]);
    expect(groupRows(rows, "none")).toHaveLength(1);
    expect(groupRows([], "none")).toEqual([]);
  });
});

describe("shortId and shortAge", () => {
  it("shortens ids and ages", () => {
    expect(shortId("fnd_d07691ab")).toBe("F-D07691");
    expect(shortId("--")).toBe("F-?");
    const now = Date.parse("2024-02-01T00:00:00Z");
    expect(shortAge("2024-02-01T00:00:00Z", now)).toBe("now");
    expect(shortAge("2024-01-31T23:59:00Z", now)).toBe("1m");
    expect(shortAge("2024-01-28T00:00:00Z", now)).toBe("4d");
    expect(shortAge("2024-01-21T00:00:00Z", now)).toBe("1w");
    expect(shortAge("nope", now)).toBe("");
  });
});
