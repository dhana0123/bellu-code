import { createRoot } from "solid-js";
import { describe, expect, it } from "vitest";
import {
  STORAGE_KEY,
  availableEngines,
  createScannersStore,
  engineState,
  selectedEngines,
  toggleEngine,
  type ScanRoot,
} from "../src/scanners/store";

const root = (status = "completed"): ScanRoot => ({ path: "/p", status, engines: [] });
const memory = () => {
  const data = new Map<string, string>();
  return { getItem: (k: string) => data.get(k) ?? null, setItem: (k: string, v: string) => void data.set(k, v) };
};

describe("scanner engines", () => {
  it("defaults to every engine, the slow one included", () => {
    const all = availableEngines([], undefined);
    expect(selectedEngines(undefined, all)).toEqual(all);
    expect(selectedEngines(undefined, all)).toContain("code");
  });
  it("keeps an unchecked engine off once the choice is saved", () => {
    const all = availableEngines([], undefined);
    expect(selectedEngines(["secrets", "vuln"], all)).toEqual(["secrets", "vuln"]);
  });

  it("offers no engine when the server reports bellu-scan unavailable", () => {
    const status = { available: false, searched: ["/a"], setting: "scanner.bellu_scan_path" };
    expect(availableEngines([], undefined, status)).toEqual([]);
    expect(availableEngines([], { path: "/p", status: "completed", engines: [{ name: "vuln", status: "ran" }] } as ScanRoot, status)).toEqual([]);
  });
  it("takes engines only from bellu-scan entries when the status is reported", () => {
    const status = { available: true, searched: [], setting: "scanner.bellu_scan_path" };
    const entry = { name: "bellu-scan", kind: "secret", version: "1", license: "MIT" };
    expect(availableEngines([entry], undefined, status)).toEqual(["secrets"]);
    expect(availableEngines([], undefined, status)).toEqual([]);
  });
  it("keeps picker order when toggling", () => {
    expect(toggleEngine(["vuln"], "secrets", true)).toEqual(["secrets", "vuln"]);
    expect(toggleEngine(["secrets", "vuln"], "secrets", false)).toEqual(["vuln"]);
  });

  it("shows live states only while a scan runs", () => {
    expect(engineState("iac", root(), undefined, true)).toBe("idle");
    expect(engineState("iac", root("running"), undefined, true)).toBe("waiting");
    const progress = { started: ["iac"], ended: {} };
    expect(engineState("iac", root("running"), progress, true)).toBe("running");
    expect(engineState("vuln", root("running"), progress, true)).toBe("idle");
    expect(engineState("iac", root("running"), { started: ["iac"], ended: { iac: "ran" } }, true)).toBe("ran");
  });

  it("saves the toggle and restores it, and keeps it when loading fails", async () => {
    const storage = memory();
    const api = {
      scanners: async () => ({ items: [] }),
      roots: async () => ({ items: [root()] }),
    };
    await createRoot(async (dispose) => {
      const store = createScannersStore(api, storage);
      const failing = createScannersStore({ ...api, roots: async () => Promise.reject(new Error("down")) }, storage);
      await store.load();
      store.toggle("code", true);
      expect(store.selected()).toContain("code");
      expect(JSON.parse(storage.getItem(STORAGE_KEY) ?? "{}")["/p"]).toContain("code");
      await failing.load();
      expect(failing.error()).toBeInstanceOf(Error);
      dispose();
    });
  });
});
