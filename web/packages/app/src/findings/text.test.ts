import { describe, expect, it } from "vitest";
import { formatWhen, humanize, projectLabel, typeLabel } from "./text";

describe("humanize", () => {
  it("turns snake_case into a sentence and leaves other text alone", () => {
    expect(humanize("data_classification")).toBe("Data classification");
    expect(humanize("alice")).toBe("alice");
    expect(humanize("CVE-2024-1")).toBe("CVE-2024-1");
    expect(humanize("_")).toBe("");
  });
});

describe("typeLabel", () => {
  it("joins type and category, skipping an empty one", () => {
    expect(typeLabel("data_exposure", "data_security")).toBe("Data exposure · Data security");
    expect(typeLabel("vuln", "")).toBe("vuln");
  });
});

describe("projectLabel", () => {
  it("shortens a long hex id and keeps anything else", () => {
    expect(projectLabel("repository:9615cac8d02f7aeb65360fa5034e3b76")).toBe("repository 9615cac8");
    expect(projectLabel("my-app")).toBe("my-app");
    expect(projectLabel("repo:abc")).toBe("repo:abc");
  });
});

describe("formatWhen", () => {
  it("formats an RFC 3339 time, nanoseconds included", () => {
    const text = formatWhen("2026-12-21T17:06:08.875426156Z");
    expect(text).toContain("2026");
    expect(text).not.toContain("T17:06");
    expect(text).not.toContain("875426156");
  });
  it("returns text that is not a date unchanged", () => {
    expect(formatWhen("yesterday")).toBe("yesterday");
    expect(formatWhen("")).toBe("");
  });
});
