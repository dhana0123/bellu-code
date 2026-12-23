import { describe, expect, it } from "vitest";
import { componentPrompt, documentPrompt } from "./ask";
import type { BomFinding, BomItem } from "./store";

const item: BomItem = {
  id: "1",
  name: "lodash",
  version: "4.17.20",
  type: "library",
  ecosystem: "npm",
  purl: "pkg:npm/lodash@4.17.20",
  licenses: ["MIT"],
  locations: ["package-lock.json"],
  properties: {},
};
const vuln = (rule: string, severity: string): BomFinding => ({ id: rule, rule, severity, component: "lodash", version: "4.17.20", message: "" });

describe("componentPrompt", () => {
  it("names the component, its facts and its vulnerabilities", () => {
    const text = componentPrompt("sbom", item, [vuln("CVE-2021-23337", "high")]);
    expect(text).toContain('"lodash 4.17.20"');
    expect(text).toContain("SBOM");
    expect(text).toContain("ecosystem: npm");
    expect(text).toContain("license: MIT");
    expect(text).toContain("package-lock.json");
    expect(text).toContain("CVE-2021-23337 (high)");
  });
  it("says so when nothing is known against it, and when the license is unknown", () => {
    const text = componentPrompt("aibom", { ...item, licenses: [], locations: [], purl: "" }, []);
    expect(text).toContain("No vulnerabilities are known");
    expect(text).toContain("license: unknown");
    expect(text).not.toContain("It is found in");
  });
  it("lists at most five vulnerabilities and locations", () => {
    const many = Array.from({ length: 8 }, (_, i) => vuln(`CVE-${i}`, "low"));
    const text = componentPrompt("sbom", { ...item, locations: Array.from({ length: 7 }, (_, i) => `f${i}`) }, many);
    expect(text).toContain("and 3 more");
    expect(text).toContain("and 2 more");
    expect(text).not.toContain("CVE-5");
  });
});

describe("documentPrompt", () => {
  it("counts components and vulnerabilities", () => {
    expect(documentPrompt("sbom", 12, 3)).toContain("lists 12 components and 3 known vulnerabilities");
    expect(documentPrompt("cloudbom", 1, 1)).toContain("lists 1 component and 1 known vulnerability");
    expect(documentPrompt("aibom", 4, 0)).toContain("lists 4 components. Point out");
  });
});
