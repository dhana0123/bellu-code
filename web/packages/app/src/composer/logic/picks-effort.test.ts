import { describe, expect, it } from "vitest";
import { effortFor, effortsOf } from "./picks";

describe("effortsOf", () => {
  it("returns [] for null, undefined and a missing list (Req 5.2)", () => {
    expect(effortsOf(undefined)).toEqual([]);
    expect(effortsOf({ efforts: null })).toEqual([]);
    expect(effortsOf({})).toEqual([]);
  });
  it("drops unknown values and keeps order", () => {
    expect(effortsOf({ efforts: ["high", "bogus", "low", "xhigh"] })).toEqual(["high", "low", "xhigh"]);
  });
});

describe("effortFor", () => {
  it("keeps a current effort the list has (Req 5.4)", () => {
    expect(effortFor("high", ["low", "medium", "high"])).toBe("high");
  });
  it("falls back to medium when the current effort is not listed", () => {
    expect(effortFor("xhigh", ["low", "medium", "high"])).toBe("medium");
    expect(effortFor(undefined, ["off", "medium"])).toBe("medium");
  });
  it("falls back to the lowest active effort when medium is absent", () => {
    expect(effortFor("medium", ["off", "high", "max"])).toBe("high");
    expect(effortFor(null, ["none", "minimal", "high"])).toBe("minimal");
  });
  it("falls back to the first entry when only off is listed", () => {
    expect(effortFor("high", ["off"])).toBe("off");
  });
  it("returns undefined for an empty list", () => {
    expect(effortFor("medium", [])).toBeUndefined();
  });
});
