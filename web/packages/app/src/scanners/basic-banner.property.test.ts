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
    // A fresh module reads its shared dismissed state from session storage once.
    const fresh = await load({ other: "x" });
    expect(fresh.mod.isDismissed()).toBe(false);
    const stored = await load({ "bellu.basicBanner.dismissed": "1" });
    expect(stored.mod.isDismissed()).toBe(true);
    // Reading and writing take the storage explicitly, so the property needs no module reload per run.
    const { mod } = fresh;
    fc.assert(
      fc.property(fc.dictionary(fc.string().filter((s) => s !== "bellu.basicBanner.dismissed"), fc.string()), (junk) => {
        const storage = fakeStorage(junk);
        expect(mod.readDismissed(storage)).toBe(false);
        mod.writeDismissed(storage);
        expect(mod.readDismissed(storage)).toBe(true);
      }),
      { numRuns: 100 },
    );
  });

  // The input space is four sources times dismiss or not, so every case is checked once. Each case needs a fresh
  // module, because the shared dismissed state only ever turns on.
  const cases = (["basic", "hosted", "self_hosted", null] as const).flatMap((kind) => [false, true].map((doDismiss) => ({ kind, doDismiss })));
  it.each(cases)("dismissal applies to both pages and never affects the summary (%o)", async ({ kind, doDismiss }) => {
    const { mod, storage } = await load();
    const api = { source: async () => ({ kind: kind ?? "hosted", label: "x" }) };
    const findings = mod.createVulnSource(api, { pollMs: 1e9 });
    const scanners = mod.createVulnSource(api, { pollMs: 1e9 });
    await vi.waitFor(() => expect(findings.kind()).not.toBeNull());
    await vi.waitFor(() => expect(scanners.kind()).not.toBeNull());
    const effective = kind ?? "hosted";

    expect(findings.bannerVisible()).toBe(effective === "basic");
    expect(scanners.bannerVisible()).toBe(effective === "basic");

    if (doDismiss) findings.dismiss();
    expect(findings.bannerVisible()).toBe(effective === "basic" && !doDismiss);
    expect(scanners.bannerVisible()).toBe(effective === "basic" && !doDismiss);
    expect(findings.summaryVisible()).toBe(effective === "basic");
    expect(scanners.summaryVisible()).toBe(effective === "basic");
    expect(mod.readDismissed(storage)).toBe(doDismiss);

    findings.dispose();
    scanners.dispose();
  });
});
