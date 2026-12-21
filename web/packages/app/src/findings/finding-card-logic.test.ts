import { describe, expect, test } from "vitest";
import { findingCardView, lowestFixed, sourceLabel } from "./finding-card-logic";
import type { Finding } from "./model";

const base: Finding = {
  id: "f1", ruleId: "vuln.advisory", title: "t", description: "d".repeat(300), category: "vuln", type: "vuln",
  severity: "info", status: "open", assetId: "a", source: "s", firstSeen: "", lastSeen: "", occurrences: 1, evidence: [],
};

describe("finding card logic", () => {
  test("lowestFixed picks smallest greater version", () => {
    expect(lowestFixed("1.2.3", ["1.10.0", "1.2.4", "1.2.3", "1.0.0"])).toBe("1.2.4");
    expect(lowestFixed("1.2.0-rc.1", ["1.2.0-rc.2", "1.2.0"])).toBe("1.2.0-rc.2");
    expect(lowestFixed("2.0.0", ["1.0.0", "2.0.0"])).toBeUndefined();
  });
  test("labels", () => {
    expect(sourceLabel("self_hosted")).toBe("Full · Self-hosted");
    expect(sourceLabel(undefined)).toBeUndefined();
  });
  test("basic finding view", () => {
    const v = findingCardView(base, { vuln_source: "basic", cvss: 9, epss: 0.5, cve: ["CVE-1"], installed_version: "1.0.0", fixed_versions: ["1.0.1"] });
    expect(v.description.length).toBe(200);
    expect(v.risk.rating).toBe("Unrated");
    expect(v.sourceLabel).toBe("Basic · OSV");
    expect(v.details).toEqual({ cves: ["CVE-1"] });
    expect(v.fix.text).toBe("Upgrade to 1.0.1");
  });
  test("no fix", () => {
    const v = findingCardView({ ...base, severity: "high" }, { vuln_source: "hosted", cvss: 7.5 });
    expect(v.fix).toEqual({ version: undefined, text: "No fix available yet", canFix: false });
    expect(v.risk.rating).toBe("High");
    expect(v.details.cvss).toBe("7.5");
  });
});
