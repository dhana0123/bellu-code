import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  CATEGORIES,
  DETAIL_CATEGORIES,
  DETAILS,
  PLACEMENTS,
  PRESETS,
  detectPreset,
  type DetailCategory,
  type TimelineDetail,
} from "./timeline-settings";

const placement = fc.constantFrom(...PLACEMENTS);
const details = fc.constantFrom(...DETAILS);
const randomDetail: fc.Arbitrary<TimelineDetail> = fc.record({
  shell: fc.record({ placement, details }),
  edit: fc.record({ placement, details }),
  thinking: fc.record({ placement, details }),
  subagents: fc.record({ placement }),
  notices: fc.record({ placement }),
  tools: fc.record({ placement }),
  commentary: fc.record({ placement }),
});

function clone(d: TimelineDetail): TimelineDetail {
  return JSON.parse(JSON.stringify(d)) as TimelineDetail;
}

// A preset value with its Details randomized: hits matches (hidden Details
// differ) and near misses (visible Details differ) far more often than a
// uniformly random detail would.
const nearPreset: fc.Arbitrary<TimelineDetail> = fc
  .tuple(fc.constantFrom(...PRESETS), fc.tuple(details, details, details), fc.boolean())
  .map(([p, ds, flipPlacement]) => {
    const d = clone(p.value);
    DETAIL_CATEGORIES.forEach((c, i) => (d[c].details = ds[i]!));
    if (flipPlacement) d.notices.placement = d.notices.placement === "hidden" ? "grouped" : "hidden";
    return d;
  });

const anyDetail = fc.oneof(randomDetail, nearPreset);

// Oracle written directly from Req 9.8 / 9.9.
function expected(d: TimelineDetail): string {
  for (const p of PRESETS) {
    const placementsMatch = CATEGORIES.every((c) => d[c].placement === p.value[c].placement);
    const detailsMatch = DETAIL_CATEGORIES.every(
      (c) => d[c].placement === "hidden" || d[c].details === p.value[c].details,
    );
    if (placementsMatch && detailsMatch) return p.id;
  }
  return "custom";
}

describe("timeline-settings detectPreset properties", () => {
  it("Property 19: Preset detection follows the hidden-aware rule", () => {
    // Feature: reasoning-timeline-parity, Property 19: Preset detection follows the hidden-aware rule
    // Validates: Requirements 9.8, 9.9
    fc.assert(
      fc.property(anyDetail, fc.constantFrom(...DETAIL_CATEGORIES), details, (d, c: DetailCategory, x) => {
        const result = detectPreset(d);
        expect(result).toBe(expected(d));
        if (d[c].placement === "hidden") {
          const changed = clone(d);
          changed[c].details = x;
          expect(detectPreset(changed)).toBe(result);
        }
      }),
      { numRuns: 300 },
    );
  });
});
