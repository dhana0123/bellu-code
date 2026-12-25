import type { Part } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { createRowKeeper } from "./row-keeper";
import type { Row } from "./rows";

const part = (id: string, type = "tool", data: unknown = { tool: "read", status: "completed" }): Part => ({ id, message_id: "m", session_id: "s", ordinal: 0, time_created: 0, time_updated: 0, type, data }) as Part;
const group = (...parts: Part[]): Row => ({ kind: "exploration", parts, pinned: [] });
const leaf = (p: Part): Row => ({ kind: "text", part: p });

describe("createRowKeeper", () => {
  it("reuses objects of structurally equal rows", () => {
    const keeper = createRowKeeper();
    const a = part("a");
    const b = part("b", "text", { text: "x" });
    keeper.keep([group(a), leaf(b)]);
    const first = keeper.keep([group(a), leaf(b)]);
    const second = keeper.keep([group({ ...a }), leaf({ ...b })]);
    expect(second.rows[0]).toBe(first.rows[0]);
    expect(second.rows[1]).toBe(first.rows[1]);
  });

  it("returns a new object for a changed row", () => {
    const keeper = createRowKeeper();
    const b = part("b", "text", { text: "x" });
    const first = keeper.keep([leaf(b)]);
    const next = leaf(part("b", "text", { text: "xy" }));
    const second = keeper.keep([next]);
    expect(second.rows[0]).toBe(next);
    expect(second.rows[0]).not.toBe(first.rows[0]);
    expect(second.keys).toEqual(first.keys);
  });

  it("keeps a group key when it gains and loses parts", () => {
    const keeper = createRowKeeper();
    const [a, b, c] = [part("a"), part("b"), part("c")];
    const k0 = keeper.keep([group(a, b)]).keys[0];
    expect(keeper.keep([group(a, b, c)]).keys[0]).toBe(k0);
    expect(keeper.keep([group(a, b)]).keys[0]).toBe(k0);
  });

  it("keeps the key when the first part is replaced", () => {
    const keeper = createRowKeeper();
    const [a, b, c] = [part("a"), part("b"), part("c")];
    const k0 = keeper.keep([group(a, b)]).keys[0];
    expect(keeper.keep([group(b, c)]).keys[0]).toBe(k0);
    expect(keeper.keep([group(c)]).keys[0]).toBe(k0);
  });

  it("gives distinct rows distinct keys on collision", () => {
    const keeper = createRowKeeper();
    const [a, b, c] = [part("a"), part("b"), part("c")];
    keeper.keep([group(a, b)]);
    // Both new groups inherit from the old one; only one may keep the key.
    const keys = keeper.keep([group(a), group(b, c)]).keys;
    expect(new Set(keys).size).toBe(2);
    expect(keys[0]).toBe("a");
  });
});
