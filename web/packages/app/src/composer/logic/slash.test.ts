import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { filterCommands, parseSlash } from "./slash";

const cmd = (name: string) => ({ name, source: "builtin" });

describe("parseSlash", () => {
  test("name only", () => expect(parseSlash("/help", 5)).toEqual({ name: "help", query: "help", args: "" }));
  test("name and args", () => expect(parseSlash("/model gpt 4", 3)).toEqual({ name: "model", query: "model", args: "gpt 4" }));
  test("bare slash", () => expect(parseSlash("/", 1)).toEqual({ name: "", query: "", args: "" }));
  test("not at start", () => expect(parseSlash("hi /help", 8)).toBeNull());
  test("empty text", () => expect(parseSlash("", 0)).toBeNull());
  test("caret before slash", () => expect(parseSlash("/help", 0)).toBeNull());
});

describe("filterCommands", () => {
  const list = [cmd("Help"), cmd("model"), cmd("hooks:x"), cmd("mcp:a:b")];
  test("case-insensitive prefix, order kept", () => expect(filterCommands(list, "H").map((c) => c.name)).toEqual(["Help", "hooks:x"]));
  test("empty query keeps all", () => expect(filterCommands(list, "")).toEqual(list));
  test("no match", () => expect(filterCommands(list, "zzz")).toEqual([]));
});

// Feature: skills-mcp-context-composer-parity, Property 46: Command filtering by prefix keeps exactly the matches, in order
// **Validates: Requirements 23.9**
describe("Property 46", () => {
  test("filter keeps exactly the prefix matches in order", () => {
    fc.assert(
      fc.property(fc.array(fc.string({ maxLength: 8 }).map(cmd), { maxLength: 30 }), fc.string({ maxLength: 4 }), (list, query) => {
        const out = filterCommands(list, query);
        const expected = list.filter((c) => c.name.toLowerCase().startsWith(query.toLowerCase()));
        expect(out.length).toBe(expected.length);
        out.forEach((c, i) => expect(c).toBe(expected[i]));
      }),
      { numRuns: 200 },
    );
  });
});
