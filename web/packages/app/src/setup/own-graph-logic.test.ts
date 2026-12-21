import { describe, expect, it } from "vitest";
import { failureMessage, initialOwnGraph, reduce, runTest, saveEnabled, testEnabled, type OwnGraphApi } from "./own-graph-logic";

const ok = (u: string, k: string) => reduce(reduce(reduce(initialOwnGraph(), { type: "edit", url: u, key: k }), { type: "testStart" }), { type: "testDone", url: u, key: k, code: null });

describe("own graph logic", () => {
  it("enables Save only after a Test of the current pair", () => {
    const s = ok("https://g.example", "k");
    expect(saveEnabled(s)).toBe(true);
    expect(saveEnabled(reduce(s, { type: "edit", key: "k2" }))).toBe(false);
    expect(saveEnabled(reduce(s, { type: "testStart" }))).toBe(false);
  });
  it("keeps inputs and shows the fixed sentence on failure", () => {
    let s = reduce(initialOwnGraph(), { type: "edit", url: "https://g", key: "k" });
    s = reduce(reduce(s, { type: "testStart" }), { type: "testDone", url: "https://g", key: "k", code: "key_rejected" });
    expect(s.url).toBe("https://g");
    expect(saveEnabled(s)).toBe(false);
    expect(failureMessage(s)).toBe("The API key was rejected.");
  });
  it("disables Test while empty or in flight", () => {
    expect(testEnabled(initialOwnGraph())).toBe(false);
    const s = reduce(initialOwnGraph(), { type: "edit", url: "u", key: "k" });
    expect(testEnabled(s)).toBe(true);
    expect(testEnabled(reduce(s, { type: "testStart" }))).toBe(false);
  });
  it("reports a storage failure", () => {
    const s = reduce(ok("https://g", "k"), { type: "saveDone", ok: false });
    expect(failureMessage(s)).toBe("The change was not saved. Try again.");
  });
  it("maps test results to codes", async () => {
    const api = (r: () => Promise<{ ok: boolean; code?: string }>) => ({ test: r }) as unknown as OwnGraphApi;
    expect(await runTest(api(async () => ({ ok: true })), "u", "k")).toBeNull();
    expect(await runTest(api(async () => ({ ok: false, code: "timeout" })), "u", "k")).toBe("timeout");
    expect(await runTest(api(async () => { throw new Error("x"); }), "u", "k")).toBe("unreachable");
  });
});
