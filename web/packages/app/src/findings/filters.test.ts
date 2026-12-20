import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { EMPTY_FILTERS, filterRows, filtersFromQuery, filtersToQuery, listQuery, SORT_KEYS, sortKeyToQuery, type Filters } from "./filters";
import { SEVERITIES, STATUSES, type Finding } from "./model";

const arbFilters: fc.Arbitrary<Filters> = fc.record({
  search: fc.string(),
  severity: fc.constantFrom<Filters["severity"]>("all", ...SEVERITIES),
  status: fc.constantFrom<Filters["status"]>("all", ...STATUSES),
  type: fc.string(),
  category: fc.string(),
  source: fc.string(),
  asset: fc.string(),
  purl: fc.string(),
  ecosystem: fc.string(),
  file: fc.string(),
  sort: fc.constantFrom<Filters["sort"]>("", ...SORT_KEYS),
});

const arbRow: fc.Arbitrary<Finding> = fc.record({
  id: fc.string(),
  ruleId: fc.string({ minLength: 1 }),
  title: fc.string({ minLength: 1 }),
  description: fc.string(),
  category: fc.string(),
  type: fc.string(),
  severity: fc.constantFrom(...SEVERITIES),
  status: fc.constantFrom(...STATUSES),
  assetId: fc.string({ minLength: 1 }),
  source: fc.string({ minLength: 1 }),
  firstSeen: fc.constant("2024-01-01T00:00:00Z"),
  lastSeen: fc.constant("2024-01-01T00:00:00Z"),
  occurrences: fc.nat(),
  evidence: fc.array(fc.record({ kind: fc.constantFrom("file", "package", "url"), ref: fc.string({ minLength: 1 }) })),
});

/** A non-empty substring of `text` with its letter case randomly flipped. */
const arbSubstring = (text: string) =>
  fc
    .tuple(fc.nat(text.length - 1), fc.nat(text.length - 1), fc.boolean())
    .map(([a, b, upper]) => {
      const sub = text.slice(Math.min(a, b), Math.max(a, b) + 1);
      return upper ? sub.toUpperCase() : sub.toLowerCase();
    });

describe("Property 23: Filter round trip through the URL query", () => {
  /** **Validates: Requirements 13.2, 13.3, 13.4** */
  it("round-trips and omits defaults", () => {
    fc.assert(
      fc.property(arbFilters, (f) => {
        const query = filtersToQuery(f);
        expect(filtersFromQuery(query)).toEqual(f);
        const keys: [string, unknown, unknown][] = [
          ["q", f.search, ""],
          ["severity", f.severity, "all"],
          ["status", f.status, "all"],
          ["type", f.type, ""],
          ["category", f.category, ""],
          ["source", f.source, ""],
          ["asset", f.asset, ""],
          ["purl", f.purl, ""],
          ["ecosystem", f.ecosystem, ""],
          ["file", f.file, ""],
          ["sort", f.sort, ""],
        ];
        for (const [key, value, def] of keys) if (value === def) expect(query[key]).toBeUndefined();
      }),
      { numRuns: 200 },
    );
  });

  it("treats values outside the allowed set as unset", () => {
    expect(filtersFromQuery({ severity: "bogus", status: "nope", sort: "name" })).toEqual(EMPTY_FILTERS);
  });
});

describe("Property 24: Search and file filters match by case-insensitive substring", () => {
  /** **Validates: Requirements 13.7, 13.8** */
  it("search matches a substring of title, rule id, asset id or source", () => {
    const arb = arbRow.chain((row) =>
      fc
        .constantFrom(row.title, row.ruleId, row.assetId, row.source)
        .chain((text) => arbSubstring(text).map((search) => ({ row, search }))),
    );
    fc.assert(
      fc.property(arb, ({ row, search }) => {
        // Search is trimmed, so skip whitespace-only needles that trim to empty and edge-space needles.
        fc.pre(search.trim() === search);
        expect(filterRows([row], { ...EMPTY_FILTERS, search })).toEqual([row]);
      }),
      { numRuns: 200 },
    );
  });

  it("file filter matches a substring of a file evidence ref", () => {
    const arb = arbRow
      .chain((row) => fc.string({ minLength: 1 }).map((ref) => ({ ...row, evidence: [...row.evidence, { kind: "file", ref }] })))
      .chain((row) => arbSubstring(row.evidence[row.evidence.length - 1]!.ref).map((file) => ({ row, file })));
    fc.assert(
      fc.property(arb, ({ row, file }) => {
        expect(filterRows([row], { ...EMPTY_FILTERS, file })).toEqual([row]);
      }),
      { numRuns: 200 },
    );
  });

  it("file filter ignores evidence of other kinds", () => {
    const row = { evidence: [{ kind: "package", ref: "pkg:npm/a" }] } as Finding;
    expect(filterRows([row], { ...EMPTY_FILTERS, file: "pkg" })).toEqual([]);
  });
});

describe("sort key mapping", () => {
  /** **Validates: Requirements 14.9, 14.10** */
  it.each([
    ["severity", "severity"],
    ["-severity", "-severity"],
    ["risk_score", "risk_score"],
    ["-risk_score", "-risk_score"],
    ["first_seen", "first_seen"],
    ["-first_seen", "-first_seen"],
    ["last_seen", "last_seen"],
    ["-last_seen", "-last_seen"],
  ] as const)("maps %s to %s", (key, expected) => {
    expect(sortKeyToQuery(key)).toBe(expected);
    expect(new URLSearchParams(listQuery({ ...EMPTY_FILTERS, sort: key })).get("sort")).toBe(expected);
  });

  it("sends -last_seen when no sort is set", () => {
    expect(sortKeyToQuery("")).toBe("-last_seen");
    expect(new URLSearchParams(listQuery(EMPTY_FILTERS)).get("sort")).toBe("-last_seen");
  });

  it("sends the server-side filters as query parameters", () => {
    const q = new URLSearchParams(listQuery({ ...EMPTY_FILTERS, type: "sast", category: "c", source: "s", search: "x", file: "f" }));
    expect([q.get("type"), q.get("category"), q.get("source"), q.has("q"), q.has("file")]).toEqual(["sast", "c", "s", false, false]);
  });
});
