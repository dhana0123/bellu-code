import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { EXPORT_SLUG_MAX, exportFilename } from "./export";

const id = fc.stringMatching(/^[a-z0-9_]{1,32}$/);
const title = fc.oneof(fc.string({ unit: "binary" }), fc.string(), fc.constantFrom("", "   ", "../../etc/passwd", "a/b\\c", "Ünï çödé 日本語"));

describe("export filename properties", () => {
  it("Property 28: The export filename is a safe, deterministic slug", () => {
    // Feature: skills-mcp-context-composer-parity, Property 28: The export filename is a safe, deterministic slug
    // Validates: Requirements 16.6
    fc.assert(
      fc.property(title, id, (t, i) => {
        const name = exportFilename(t, i);
        expect(name.endsWith(`-${i}.json`)).toBe(true);
        const slug = name.slice(0, name.length - `-${i}.json`.length);
        expect(slug).toMatch(/^[a-z0-9]+(-[a-z0-9]+)*$/);
        expect(slug.length).toBeLessThanOrEqual(EXPORT_SLUG_MAX);
        expect(exportFilename(t, i)).toBe(name);
      }),
      { numRuns: 200 },
    );
  });
});
