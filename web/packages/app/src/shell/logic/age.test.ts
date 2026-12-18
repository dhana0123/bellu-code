import { describe, expect, it } from "vitest";
import { compactAge } from "./age";

describe("compactAge", () => {
  it("applies thresholds", () => {
    expect(compactAge(0, 59_999)).toBe("now");
    expect(compactAge(0, 60_000)).toBe("1m");
    expect(compactAge(0, 3_599_000)).toBe("59m");
    expect(compactAge(0, 3_600_000)).toBe("1h");
    expect(compactAge(0, 86_400_000)).toBe("1d");
    expect(compactAge(0, 3 * 86_400_000 + 5)).toBe("3d");
  });
  it("treats clock skew as 0", () => {
    expect(compactAge(10_000, 0)).toBe("now");
  });
});
