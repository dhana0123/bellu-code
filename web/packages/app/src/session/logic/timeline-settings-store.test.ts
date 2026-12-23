// Store-level tests for timeline-settings.ts. The store reads localStorage at
// module import, so each test seeds a fake storage, resets the module registry
// and imports a fresh copy (together with a fresh solid-js for reactivity).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const SETTINGS_KEY = "bellu.timeline.v1";
const LEGACY_KEY = "bellu.timeline.thinking";

type Op = { op: "get" | "set" | "remove"; key: string; value?: string };

interface FakeOptions {
  throwOnGet?: boolean;
  throwOnSet?: boolean;
  throwOnRemove?: boolean;
}

class FakeStorage implements Storage {
  data = new Map<string, string>();
  log: Op[] = [];
  constructor(
    seed: Record<string, string> = {},
    public opts: FakeOptions = {},
  ) {
    for (const [k, v] of Object.entries(seed)) this.data.set(k, v);
  }
  get length(): number {
    return this.data.size;
  }
  clear(): void {
    this.data.clear();
  }
  key(i: number): string | null {
    return [...this.data.keys()][i] ?? null;
  }
  getItem(key: string): string | null {
    this.log.push({ op: "get", key });
    if (this.opts.throwOnGet) throw new Error("SecurityError");
    return this.data.get(key) ?? null;
  }
  setItem(key: string, value: string): void {
    this.log.push({ op: "set", key, value });
    if (this.opts.throwOnSet) throw new Error("QuotaExceededError");
    this.data.set(key, String(value));
  }
  removeItem(key: string): void {
    this.log.push({ op: "remove", key });
    if (this.opts.throwOnRemove) throw new Error("SecurityError");
    this.data.delete(key);
  }
  writes(): Op[] {
    return this.log.filter((o) => o.op !== "get");
  }
}

async function loadStore(ls: Storage | (() => never)) {
  if (typeof ls === "function") {
    Object.defineProperty(globalThis, "localStorage", { configurable: true, get: ls });
  } else {
    Object.defineProperty(globalThis, "localStorage", { configurable: true, get: () => ls });
  }
  vi.resetModules();
  const mod = await import("./timeline-settings");
  const solid = await import("solid-js");
  return { ...mod, solid };
}

const original = Object.getOwnPropertyDescriptor(globalThis, "localStorage");

beforeEach(() => {
  delete document.documentElement.dataset.timelineWidth;
});

afterEach(() => {
  if (original) Object.defineProperty(globalThis, "localStorage", original);
});

const compact = {
  shell: { placement: "grouped", details: "collapsed" },
  edit: { placement: "grouped", details: "collapsed" },
  thinking: { placement: "grouped", details: "collapsed" },
  subagents: { placement: "separate" },
  notices: { placement: "grouped" },
  tools: { placement: "grouped" },
  commentary: { placement: "separate" },
};

const defaults = {
  detail: compact,
  showTurnDiffs: false,
  backgroundActivity: "left",
  timelineWidth: "comfortable",
};

describe("timeline settings store: load and defaults", () => {
  it("uses the Req 8.2 defaults when neither key is present", async () => {
    const ls = new FakeStorage();
    const { timelineSettings } = await loadStore(ls);
    expect(timelineSettings()).toEqual(defaults);
  });

  it("reads a stored v1 value", async () => {
    const stored = { ...defaults, showTurnDiffs: true, timelineWidth: "wide" };
    const ls = new FakeStorage({ [SETTINGS_KEY]: JSON.stringify(stored) });
    const { timelineSettings } = await loadStore(ls);
    expect(timelineSettings()).toEqual(stored);
    expect(document.documentElement.dataset.timelineWidth).toBe("wide");
  });

  it("falls back to defaults when getItem throws", async () => {
    const ls = new FakeStorage({ [SETTINGS_KEY]: "{}" }, { throwOnGet: true });
    const { timelineSettings } = await loadStore(ls);
    expect(timelineSettings()).toEqual(defaults);
    expect(ls.writes()).toEqual([]);
  });

  it("falls back to defaults when the localStorage getter throws", async () => {
    const { timelineSettings } = await loadStore(() => {
      throw new Error("SecurityError");
    });
    expect(timelineSettings()).toEqual(defaults);
  });
});

describe("timeline settings store: writes", () => {
  it("stores every field as one JSON object under the single v1 key (Req 8.1)", async () => {
    const ls = new FakeStorage();
    const { updateTimelineSettings, timelineSettings } = await loadStore(ls);
    ls.log = [];
    updateTimelineSettings((s) => ({ ...s, showTurnDiffs: true, backgroundActivity: "right" }));
    const writes = ls.writes();
    expect(writes).toHaveLength(1);
    expect(writes[0]).toMatchObject({ op: "set", key: SETTINGS_KEY });
    expect([...ls.data.keys()]).toEqual([SETTINGS_KEY]);
    expect(JSON.parse(ls.data.get(SETTINGS_KEY) ?? "")).toEqual(timelineSettings());
  });

  it("keeps the change in memory and the stored value unchanged when setItem throws (Req 8.5)", async () => {
    const before = JSON.stringify({ ...defaults, timelineWidth: "focused" });
    const ls = new FakeStorage({ [SETTINGS_KEY]: before }, { throwOnSet: true });
    const { updateTimelineSettings, timelineSettings } = await loadStore(ls);
    expect(() => updateTimelineSettings((s) => ({ ...s, timelineWidth: "wide" }))).not.toThrow();
    expect(timelineSettings().timelineWidth).toBe("wide");
    expect(ls.data.get(SETTINGS_KEY)).toBe(before);
  });

  it("applies changes in memory when localStorage is unavailable (Req 8.5)", async () => {
    const { updateTimelineSettings, timelineSettings } = await loadStore(() => {
      throw new Error("SecurityError");
    });
    expect(() => updateTimelineSettings((s) => ({ ...s, showTurnDiffs: true }))).not.toThrow();
    expect(timelineSettings().showTurnDiffs).toBe(true);
  });

  it("updates reactive readers in the same tab synchronously (Req 8.6)", async () => {
    const ls = new FakeStorage();
    const { updateTimelineSettings, timelineSettings, solid } = await loadStore(ls);
    const seen: string[] = [];
    const dispose = solid.createRoot((dispose) => {
      solid.createComputed(() => seen.push(timelineSettings().timelineWidth));
      return dispose;
    });
    updateTimelineSettings((s) => ({ ...s, timelineWidth: "wide" }));
    expect(seen).toEqual(["comfortable", "wide"]);
    expect(document.documentElement.dataset.timelineWidth).toBe("wide");
    dispose();
  });
});

describe("timeline settings store: other-tab sync", () => {
  it("parses a new value written by another tab (Req 8.7)", async () => {
    const ls = new FakeStorage();
    const { timelineSettings } = await loadStore(ls);
    const partial = { showTurnDiffs: true, timelineWidth: "nope", detail: { tools: { placement: "hidden" } } };
    window.dispatchEvent(new StorageEvent("storage", { key: SETTINGS_KEY, newValue: JSON.stringify(partial) }));
    expect(timelineSettings()).toEqual({
      ...defaults,
      showTurnDiffs: true,
      detail: { ...compact, tools: { placement: "hidden" } },
    });
  });

  it("applies defaults when another tab removes the key (Req 8.8)", async () => {
    const ls = new FakeStorage({ [SETTINGS_KEY]: JSON.stringify({ ...defaults, timelineWidth: "wide" }) });
    const { timelineSettings } = await loadStore(ls);
    expect(timelineSettings().timelineWidth).toBe("wide");
    window.dispatchEvent(new StorageEvent("storage", { key: SETTINGS_KEY, newValue: null }));
    expect(timelineSettings()).toEqual(defaults);
    expect(document.documentElement.dataset.timelineWidth).toBe("comfortable");
  });

  it("applies defaults when another tab clears storage (key null)", async () => {
    const ls = new FakeStorage({ [SETTINGS_KEY]: JSON.stringify({ ...defaults, showTurnDiffs: true }) });
    const { timelineSettings } = await loadStore(ls);
    window.dispatchEvent(new StorageEvent("storage", { key: null }));
    expect(timelineSettings()).toEqual(defaults);
  });

  it("ignores storage events for other keys", async () => {
    const ls = new FakeStorage({ [SETTINGS_KEY]: JSON.stringify({ ...defaults, showTurnDiffs: true }) });
    const { timelineSettings } = await loadStore(ls);
    window.dispatchEvent(new StorageEvent("storage", { key: LEGACY_KEY, newValue: "hidden" }));
    expect(timelineSettings().showTurnDiffs).toBe(true);
  });
});

describe("timeline settings store: legacy Thinking migration", () => {
  it("writes the v1 key first and then removes the legacy key (Req 11.5)", async () => {
    const ls = new FakeStorage({ [LEGACY_KEY]: "expanded" });
    const { timelineSettings } = await loadStore(ls);
    const expected = { ...defaults, detail: { ...compact, thinking: { placement: "separate", details: "expanded" } } };
    expect(timelineSettings()).toEqual(expected);
    const writes = ls.writes();
    expect(writes.map((o) => [o.op, o.key])).toEqual([
      ["set", SETTINGS_KEY],
      ["remove", LEGACY_KEY],
    ]);
    expect(JSON.parse(writes[0].value ?? "")).toEqual(expected);
    expect(ls.data.has(LEGACY_KEY)).toBe(false);
  });

  it("keeps migrated values in memory and the legacy key when the write fails (Req 11.6)", async () => {
    const ls = new FakeStorage({ [LEGACY_KEY]: "hidden" }, { throwOnSet: true });
    const { timelineSettings } = await loadStore(ls);
    expect(timelineSettings().detail.thinking).toEqual({ placement: "hidden", details: "collapsed" });
    expect(ls.writes().map((o) => o.op)).toEqual(["set"]);
    expect(ls.data.get(LEGACY_KEY)).toBe("hidden");
    expect(ls.data.has(SETTINGS_KEY)).toBe(false);
  });

  it("keeps migrated values when removing the legacy key fails", async () => {
    const ls = new FakeStorage({ [LEGACY_KEY]: "collapsed" }, { throwOnRemove: true });
    const { timelineSettings } = await loadStore(ls);
    expect(timelineSettings().detail.thinking).toEqual({ placement: "separate", details: "collapsed" });
    expect(ls.data.has(SETTINGS_KEY)).toBe(true);
  });

  it("migrates an unknown legacy value to defaults and completes the migration (Req 11.4, 11.5)", async () => {
    const ls = new FakeStorage({ [LEGACY_KEY]: "Expanded" });
    const { timelineSettings } = await loadStore(ls);
    expect(timelineSettings()).toEqual(defaults);
    expect(ls.data.has(LEGACY_KEY)).toBe(false);
    expect(JSON.parse(ls.data.get(SETTINGS_KEY) ?? "")).toEqual(defaults);
  });

  it("ignores and keeps the legacy key while the v1 key is present, even if invalid (Req 11.7)", async () => {
    const ls = new FakeStorage({ [SETTINGS_KEY]: "not json", [LEGACY_KEY]: "expanded" });
    const { timelineSettings } = await loadStore(ls);
    expect(timelineSettings()).toEqual(defaults);
    expect(ls.writes()).toEqual([]);
    expect(ls.data.get(LEGACY_KEY)).toBe("expanded");
  });

  it("never writes the legacy key on updates (Req 11.8)", async () => {
    const ls = new FakeStorage();
    const { updateTimelineSettings, applyPreset } = await loadStore(ls);
    // Load-time migration may remove the legacy key; it must never set it.
    expect(ls.log.some((o) => o.op === "set" && o.key === LEGACY_KEY)).toBe(false);
    ls.log = [];
    updateTimelineSettings((s) => applyPreset(s, "everything"));
    updateTimelineSettings((s) => ({ ...s, showTurnDiffs: true }));
    expect(ls.writes().some((o) => o.key === LEGACY_KEY)).toBe(false);
    expect(ls.data.has(LEGACY_KEY)).toBe(false);
  });
});

describe("timeline presets", () => {
  it("defines the five presets in selector order with the Req 9.2–9.6 values", async () => {
    const { PRESETS } = await loadStore(new FakeStorage());
    const table = Object.fromEntries(PRESETS.map((p) => [p.id, p.value]));
    expect(PRESETS.map((p) => [p.id, p.label])).toEqual([
      ["everything", "Everything"],
      ["detailed", "Detailed"],
      ["compact", "Compact"],
      ["quiet", "Quiet"],
      ["messages", "Messages"],
    ]);
    const sep = "separate";
    const grp = "grouped";
    const hid = "hidden";
    const d = (placement: string, details: string) => ({ placement, details });
    const p = (placement: string) => ({ placement });
    expect(table.everything).toEqual({
      shell: d(sep, "expanded"),
      edit: d(sep, "expanded"),
      thinking: d(sep, "expanded"),
      subagents: p(sep),
      notices: p(sep),
      tools: p(sep),
      commentary: p(sep),
    });
    expect(table.detailed).toEqual({
      shell: d(sep, "expanded"),
      edit: d(sep, "expanded"),
      thinking: d(grp, "collapsed"),
      subagents: p(sep),
      notices: p(grp),
      tools: p(grp),
      commentary: p(sep),
    });
    expect(table.compact).toEqual(compact);
    expect(table.quiet).toEqual({
      shell: d(hid, "collapsed"),
      edit: d(grp, "collapsed"),
      thinking: d(hid, "collapsed"),
      subagents: p(sep),
      notices: p(hid),
      tools: p(hid),
      commentary: p(sep),
    });
    expect(table.messages).toEqual({
      shell: d(hid, "collapsed"),
      edit: d(hid, "collapsed"),
      thinking: d(hid, "collapsed"),
      subagents: p(hid),
      notices: p(hid),
      tools: p(hid),
      commentary: p(sep),
    });
  });
});
