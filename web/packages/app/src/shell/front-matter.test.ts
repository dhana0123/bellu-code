import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { parseProperties, serializeProperties, yamlValue } from "./front-matter";

describe("front matter properties", () => {
  it("reads plain and quoted values", () => {
    expect(parseProperties(`---\nname: test\ndescription: "Use: when \\"x\\""\nother: 'it''s'\n---\n`)).toEqual([
      { key: "name", value: "test" },
      { key: "description", value: 'Use: when "x"' },
      { key: "other", value: "it's" },
    ]);
  });
  it("gives up on anything that is not one key and value per line", () => {
    expect(parseProperties("---\nmetadata:\n  a: 1\n---\n")).toBeNull();
    expect(parseProperties("---\ntags: [a, b]\n---\n")).toBeNull();
    expect(parseProperties("---\nd: |\n  long\n---\n")).toBeNull();
    expect(parseProperties("")).toBeNull();
  });
  it("quotes values only when YAML would read them differently", () => {
    expect(yamlValue("Describe when to use it.")).toBe("Describe when to use it.");
    expect(yamlValue("a: b")).toBe('"a: b"');
    expect(yamlValue("true")).toBe('"true"');
    expect(yamlValue("12")).toBe('"12"');
    expect(yamlValue("")).toBe('""');
  });
  it("round-trips any values", () => {
    const key = fc.stringMatching(/^[a-z][a-z0-9_-]{0,8}$/);
    fc.assert(
      fc.property(fc.uniqueArray(fc.record({ key, value: fc.string() }), { selector: (p) => p.key, maxLength: 5 }), (props) => {
        expect(parseProperties(serializeProperties(props))).toEqual(props);
      }),
    );
  });
});
