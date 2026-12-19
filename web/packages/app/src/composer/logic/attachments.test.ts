import fc from "fast-check";
import { describe, expect, test, vi } from "vitest";
import { ATTACHMENT_CAP, type Attachment, type AttachmentsAction, attachmentsReducer, capCheck, classifyFile, MAX_ATTACHMENTS } from "./attachments";

const runs = { numRuns: 200 };

describe("classifyFile", () => {
  test("examples", () => {
    expect(classifyFile({ name: "a.png", type: "image/png" })).toBe("image");
    expect(classifyFile({ name: "a.md", type: "" })).toBe("text");
    expect(classifyFile({ name: "a.txt", type: "text/plain" })).toBe("text");
    expect(classifyFile({ name: "a.zip", type: "application/zip" })).toBe("binary");
  });
});

describe("capCheck", () => {
  // Feature: skills-mcp-context-composer-parity, Property 36: The client-side attachment cap rejects before any upload call
  // **Validates: Requirements 20.8**
  test("Property 36", () => {
    fc.assert(
      fc.property(fc.integer({ min: ATTACHMENT_CAP + 1, max: ATTACHMENT_CAP * 4 }), (size) => {
        const upload = vi.fn();
        const file = { name: "big.bin", type: "", size };
        const err = capCheck(file);
        if (!err) upload(file);
        expect(err).toBeTruthy();
        expect(upload).not.toHaveBeenCalled();
      }),
      runs,
    );
    expect(capCheck({ name: "ok", size: ATTACHMENT_CAP })).toBeNull();
  });
});

const att = (id: number, size = 1): Attachment => ({ id: String(id), name: `f${id}`, kind: "text", size });
const actionArb: fc.Arbitrary<AttachmentsAction> = fc.oneof(
  fc.record({ type: fc.constant("add" as const), attachment: fc.nat(30).chain((i) => fc.integer({ min: 0, max: ATTACHMENT_CAP * 2 }).map((s) => att(i, s))) }),
  fc.record({ type: fc.constant("remove" as const), id: fc.nat(30).map(String) }),
);

describe("attachmentsReducer", () => {
  // Feature: skills-mcp-context-composer-parity, Property 37: The attachment list never exceeds 10 and removal is exact
  // **Validates: Requirements 20.9, 20.10**
  test("Property 37: never exceeds 10", () => {
    fc.assert(
      fc.property(fc.array(actionArb, { maxLength: 60 }), (actions) => {
        let state = { list: [] as Attachment[], error: null as string | null };
        for (const a of actions) {
          const before = state.list;
          state = attachmentsReducer(state, a);
          expect(state.list.length).toBeLessThanOrEqual(MAX_ATTACHMENTS);
          if (a.type === "add" && before.length >= MAX_ATTACHMENTS) {
            expect(state.list).toEqual(before);
            expect(state.error).toBeTruthy();
          }
        }
      }),
      runs,
    );
  });

  test("Property 37: removal is exact", () => {
    fc.assert(
      fc.property(fc.integer({ min: 1, max: MAX_ATTACHMENTS }), fc.nat(), (n, pick) => {
        const list = Array.from({ length: n }, (_, i) => att(i));
        const target = list[pick % n];
        const out = attachmentsReducer({ list, error: null }, { type: "remove", id: target.id }).list;
        expect(out).toEqual(list.filter((a) => a !== target));
        expect(out.some((a) => a.id === target.id)).toBe(false);
      }),
      runs,
    );
  });
});
