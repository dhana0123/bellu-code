import fc from "fast-check";
import { afterEach, describe, expect, it, vi } from "vitest";

// Feature: onboarding-and-vuln-sources, Property 20: Basic banner visibility
// **Validates: Requirements 12.1, 12.2, 12.3, 12.6**

type Mod = typeof import("./source");

function fakeStorage(initial: Record<string, string> = {}) {
  const m = new Map(Object.entries(initial));
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
  };
}

/** Fresh module instance (fresh shared dismissed signal) over a fresh fake session storage. */
async function load(initial: Record<string, string> = {}) {
  vi.resetModules();
  const storage = fakeStorage(initial);
  vi.stubGlobal("sessionStorage", storage);
  const mod: Mod = await import("./source");
  return { mod, storage };
}

const kindArb = fc.constantFrom<"basic" | "hosted" | "self_hosted" | null>("basic", "hosted", "self_hosted", null);

afterEach(() => vi.unstubAllGlobals());

describe("Property 20: Basic banner visibility", () => {
  it("pure predicates: banner iff basic && !dismissed; summary iff basic", async () => {
    const { mod } = await load();
    fc.assert(
      fc.property(kindArb, fc.boolean(), (kind, dismissed) => {
        expect(mod.bannerVisible(kind, dismissed)).toBe(kind === "basic" && !dismissed);
        expect(mod.summaryVisible(kind)).toBe(kind === "basic");
      }),
      { numRuns: 100 },
    );
  });

  it("fresh storage starts undismissed; dismissal persists in storage", async () => {
    await fc.assert(
      fc.asyncProperty(fc.dictionary(fc.string().filter((s) => s !== "bellu.basicBanner.dismissed"), fc.string()), async (junk) => {
        const { mod, storage } = await load(junk);
        expect(mod.readDismissed(storage)).toBe(false);
        expect(mod.isDismissed()).toBe(false);
        mod.writeDismissed(storage);
        expect(mod.readDismissed(storage)).toBe(true);
      }),
      { numRuns: 100 },
    );
  });

  it("dismissal applies to both pages and never affects the summary", async () => {
    await fc.assert(
      fc.asyncProperty(kindArb, fc.boolean(), async (kind, doDismiss) => {
        const { mod, storage } = await load();
        const api = { source: async () => ({ kind: kind ?? "hosted", label: "x" }) };
        const findings = mod.createVulnSource(api, { pollMs: 1e9 });
        const scanners = mod.createVulnSource(api, { pollMs: 1e9 });
        await new Promise((r) => setTimeout(r, 0));
        const effective = kind ?? "hosted";

        expect(findings.bannerVisible()).toBe(effective === "basic");
        expect(scanners.bannerVisible()).toBe(effective === "basic");

        if (doDismiss) findings.dismiss();
        const dismissed = doDismiss;
        expect(findings.bannerVisible()).toBe(effective === "basic" && !dismissed);
        expect(scanners.bannerVisible()).toBe(effective === "basic" && !dismissed);
        expect(findings.summaryVisible()).toBe(effective === "basic");
        expect(scanners.summaryVisible()).toBe(effective === "basic");
        expect(mod.readDismissed(storage)).toBe(dismissed);

        findings.dispose();
        scanners.dispose();
      }),
      { numRuns: 100 },
    );
  });
});
