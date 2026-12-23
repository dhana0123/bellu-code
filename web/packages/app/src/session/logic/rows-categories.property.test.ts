import type { Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { categoryOf, forcedVisible } from "./rows";
import type { Category } from "./timeline-settings";

// Feature: reasoning-timeline-parity, Property 21: Part categories
// **Validates: Requirements 10.5, 10.6**

const SHELL = ["shell", "execute", "bash"];
const EDIT = ["edit", "write", "patch", "apply_patch"];
const SUBAGENTS = ["subagent", "task"];
const LISTED = [...SHELL, ...EDIT, ...SUBAGENTS];
const TYPES = ["text", "reasoning", "tool", "compaction", "notice", "attachment", "finish"] as const;
const MESSAGES = ["m1", "m2", "m3"];

const toolNameArb = fc.oneof(
  fc.constantFrom(...LISTED),
  // MCP-style names and near misses of the listed names.
  fc.tuple(fc.stringMatching(/^[a-z]{1,8}$/), fc.constantFrom(...LISTED, "search", "read")).map(([s, t]) => `${s}_${t}`),
  fc.constantFrom(...LISTED).map((t) => t.toUpperCase()),
  fc.string({ maxLength: 12 }),
);

let n = 0;
const partArb: fc.Arbitrary<Part> = fc
  .record({ type: fc.constantFrom(...TYPES), message: fc.constantFrom(...MESSAGES), tool: toolNameArb, text: fc.string({ maxLength: 8 }) })
  .map(({ type, message, tool, text }) => ({
    id: `p${++n}`,
    message_id: message,
    session_id: "s",
    ordinal: n,
    time_created: 0,
    time_updated: 0,
    type,
    data: type === "tool" ? { tool, status: "completed" } : { text },
  }));

/** Independent oracle for Req 10.5 and 10.6. */
function expected(part: Part, next: readonly Part[]): Category | undefined {
  switch (part.type) {
    case "reasoning":
      return "thinking";
    case "compaction":
    case "notice":
      return "notices";
    case "tool": {
      const name = (part.data as { tool: string }).tool;
      if (SHELL.includes(name)) return "shell";
      if (EDIT.includes(name)) return "edit";
      if (SUBAGENTS.includes(name)) return "subagents";
      return "tools";
    }
    case "text":
      return next.some((p) => p.type === "tool" && p.message_id === part.message_id) ? "commentary" : undefined;
    default:
      return undefined;
  }
}

describe("Property 21: Part categories", () => {
  test("categoryOf matches the category table for any part and following parts", () => {
    fc.assert(
      fc.property(partArb, fc.array(partArb, { maxLength: 6 }), (part, next) => {
        const category = categoryOf(part, next);
        expect(category).toBe(expected(part, next));
        // Text with no category is always its own row (Req 10.6).
        if (part.type === "text" && category === undefined) {
          expect(forcedVisible(part, { openCallIds: new Set() }, next)).toBe(true);
        }
      }),
      { numRuns: 200 },
    );
  });
});
