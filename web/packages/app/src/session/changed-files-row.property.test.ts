import type { FileChange } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { fileRows } from "./changed-files-row";

const fileChange: fc.Arbitrary<FileChange> = fc.record(
  {
    path: fc.string({ minLength: 1, maxLength: 40 }),
    status: fc.oneof(fc.constantFrom("added", "modified", "deleted", "renamed"), fc.string({ maxLength: 10 })),
    additions: fc.nat({ max: 100_000 }),
    deletions: fc.nat({ max: 100_000 }),
    binary: fc.constant(true as const),
    outside: fc.constant(true as const),
    patch: fc.string({ maxLength: 80 }),
  },
  { requiredKeys: ["path", "status", "additions", "deletions"] },
);

describe("changed files row properties", () => {
  it("Property 29: Changed-files rows list every file", () => {
    // Feature: reasoning-timeline-parity, Property 29: Changed-files rows list every file
    // **Validates: Requirements 12.3**
    fc.assert(
      fc.property(fc.array(fileChange, { maxLength: 30 }), (files) => {
        const rows = fileRows(files);
        expect(rows).toHaveLength(files.length);
        rows.forEach((row, i) => {
          const f = files[i]!;
          expect(row).toEqual({ path: f.path, status: f.status, additions: f.additions, deletions: f.deletions });
        });
      }),
      { numRuns: 200 },
    );
  });
});
