import { describe, expect, it } from "vitest";
import { initialUsageWarning, percent, reduceUsageWarning, type UsageWarningEvent } from "./usage-warning";

const run = (events: UsageWarningEvent[]) => events.reduce(reduceUsageWarning, initialUsageWarning);
const usage = (used: number, limit: number): UsageWarningEvent => ({ type: "usage", used, limit });

describe("usage warning", () => {
  it("shows at exactly 80 percent and hides below", () => {
    expect(run([usage(80, 100)]).visible).toBe(true);
    expect(run([usage(79, 100)]).visible).toBe(false);
  });
  it("never shows for limit 0", () => {
    expect(run([usage(50, 0)]).visible).toBe(false);
  });
  it("dismiss suppresses until the share drops and rises again", () => {
    let s = run([usage(90, 100), { type: "dismiss" }]);
    expect(s.visible).toBe(false);
    s = reduceUsageWarning(s, usage(95, 100));
    expect(s.visible).toBe(false);
    s = reduceUsageWarning(reduceUsageWarning(s, usage(10, 100)), usage(85, 100));
    expect(s.visible).toBe(true);
  });
  it("compaction suppresses the same way", () => {
    expect(run([usage(90, 100), { type: "compacted" }, usage(91, 100)]).visible).toBe(false);
  });
  it("dismiss while below threshold does not suppress the next rise", () => {
    expect(run([usage(10, 100), { type: "dismiss" }, usage(90, 100)]).visible).toBe(true);
  });
  it("percent rounds and guards a zero limit", () => {
    expect(percent(81, 100)).toBe(81);
    expect(percent(1, 3)).toBe(33);
    expect(percent(5, 0)).toBe(0);
  });
});
