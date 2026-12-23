import { describe, expect, it } from "vitest";
import { EFFORTS, effortKey, loadEffort, parseEffort, saveEffort, type PickStore } from "./picks";

function mapStore(): PickStore & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return {
    data,
    getItem: (k) => data.get(k) ?? null,
    setItem: (k, v) => void data.set(k, v),
    removeItem: (k) => void data.delete(k),
  };
}

describe("reasoning effort picks", () => {
  it("lists the four efforts in menu order", () => {
    expect(EFFORTS).toEqual(["off", "low", "medium", "high"]);
  });

  it("parses exact lowercase values and falls back to medium", () => {
    for (const e of EFFORTS) expect(parseEffort(e)).toBe(e);
    for (const bad of [null, undefined, "", "HIGH", " low", "max"]) expect(parseEffort(bad)).toBe("medium");
  });

  it("returns medium without writing when nothing is saved", () => {
    const store = mapStore();
    expect(loadEffort("anthropic/claude-a", store)).toBe("medium");
    expect(store.data.size).toBe(0);
  });

  it("saves under the provider/model key and leaves other models alone", () => {
    const store = mapStore();
    store.data.set(effortKey("openai/gpt-b"), "low");
    saveEffort("anthropic/claude-a", "high", store);
    expect(store.data.get("bellu.composer.effort.anthropic/claude-a")).toBe("high");
    expect(loadEffort("anthropic/claude-a", store)).toBe("high");
    expect(loadEffort("openai/gpt-b", store)).toBe("low");
  });

  it("keeps the effort in memory when storage writes throw", () => {
    const store = mapStore();
    store.data.set(effortKey("google/gem-c"), "low");
    const failing: PickStore = {
      ...store,
      setItem: () => {
        throw new Error("quota");
      },
    };
    expect(() => saveEffort("google/gem-c", "off", failing)).not.toThrow();
    expect(loadEffort("google/gem-c", failing)).toBe("off");
  });
});
