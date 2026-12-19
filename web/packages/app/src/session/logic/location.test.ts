import { describe, expect, it } from "vitest";
import { isMissing, locationLabel, locationTooltip } from "./location";

describe("location", () => {
  it("labels the last two segments", () => {
    expect(locationLabel("/home/ubuntu/proj")).toBe("ubuntu/proj");
    expect(locationLabel("/proj")).toBe("proj");
  });
  it("handles trailing slashes, root and Windows separators", () => {
    expect(locationLabel("/a/b/c/")).toBe("b/c");
    expect(locationLabel("/")).toBe("/");
    expect(locationLabel("")).toBe("");
    expect(locationLabel("C:\\Users\\me\\proj")).toBe("me/proj");
  });
  it("tooltip is the full path", () => {
    expect(locationTooltip("/a/b/c")).toBe("/a/b/c");
  });
  it("reads directory_missing", () => {
    expect(isMissing({ directory_missing: true })).toBe(true);
    expect(isMissing({ directory_missing: false })).toBe(false);
    expect(isMissing({})).toBe(false);
  });
});
