import type { Message, Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { findMatches } from "./search";

const ascii = fc.string({ unit: fc.constantFrom(..."aAbB "), maxLength: 25 });
const query = fc.string({ unit: fc.constantFrom(..."aAbB"), minLength: 1, maxLength: 3 });
const fixture = fc.array(fc.array(ascii, { maxLength: 3 }), { maxLength: 4 });

describe("search properties", () => {
  it("Property 9: Session search matches are non-overlapping and cover every occurrence", () => {
    // Feature: chat-timeline-parity, Property 9: Session search matches are non-overlapping and cover every occurrence
    // Validates: Requirements 17.3
    fc.assert(
      fc.property(fixture, query, (msgs, q) => {
        const messages = msgs.map((_, i) => ({ id: `m${i}` }) as unknown as Message);
        const parts: Record<string, Part[]> = {};
        msgs.forEach((texts, i) => {
          parts[`m${i}`] = texts.map(
            (text, j) => ({ id: `p${i}_${j}`, message_id: `m${i}`, type: "text", data: { text }, ordinal: j, session_id: "s", time_created: 0, time_updated: 0 }) as Part,
          );
        });
        const got = findMatches(messages, parts, q);
        // Reference scan.
        const expected: { partId: string; start: number }[] = [];
        msgs.forEach((texts, i) =>
          texts.forEach((text, j) => {
            const hay = text.toLowerCase();
            const nd = q.toLowerCase();
            for (let k = 0; k + nd.length <= hay.length; ) {
              if (hay.startsWith(nd, k)) {
                expected.push({ partId: `p${i}_${j}`, start: k });
                k += nd.length;
              } else k++;
            }
          }),
        );
        expect(got.map((m) => ({ partId: m.partId, start: m.start }))).toEqual(expected);
        for (let k = 1; k < got.length; k++) {
          if (got[k]!.partId === got[k - 1]!.partId) expect(got[k]!.start).toBeGreaterThanOrEqual(got[k - 1]!.end);
        }
      }),
      { numRuns: 200 },
    );
  });
});
