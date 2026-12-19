import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { parseShellLine } from "./shell-line";

describe("parseShellLine", () => {
  test("examples", () => {
    expect(parseShellLine("!ls -la")).toBe("ls -la");
    expect(parseShellLine("  !  pwd  ")).toBe("pwd");
    expect(parseShellLine("!!")).toBe("!");
    expect(parseShellLine("!")).toBeNull();
    expect(parseShellLine("!   \n")).toBeNull();
    expect(parseShellLine("ls !")).toBeNull();
    expect(parseShellLine("")).toBeNull();
  });

  // Feature: skills-mcp-context-composer-parity, Property 50: A shell line's command is exactly the text after its leading `!`
  test("Property 50: command is the trimmed remainder after `!`", () => {
    // **Validates: Requirements 26.1, 26.6**
    fc.assert(
      fc.property(fc.string(), fc.string(), (lead, rest) => {
        const ws = lead.replace(/\S/g, " ");
        const result = parseShellLine(`${ws}!${rest}`);
        if (rest.trim() === "") expect(result).toBeNull();
        else expect(result).toBe(rest.trim());
      }),
      { numRuns: 100 },
    );
  });
});
