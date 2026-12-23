// Timeline settings: the old app's timeline detail model (presets, per-category
// Placement and Details) plus the per-turn changed-files toggle, the background
// activity position and the timeline width. Stored as one JSON object under
// `bellu.timeline.v1`. This module holds the types, the pure functions and
// the app-wide reactive store.
import { createEffect, createRoot, createSignal } from "solid-js";

export const SETTINGS_KEY = "bellu.timeline.v1";
export const LEGACY_THINKING_KEY = "bellu.timeline.thinking";

export const CATEGORIES = ["shell", "edit", "thinking", "subagents", "notices", "tools", "commentary"] as const;
export const DETAIL_CATEGORIES = ["shell", "edit", "thinking"] as const;
export const PLACEMENTS = ["separate", "grouped", "hidden"] as const;
export const DETAILS = ["expanded", "collapsed"] as const;
export const BACKGROUND_ACTIVITY = ["off", "left", "center", "right"] as const;
export const TIMELINE_WIDTHS = ["focused", "comfortable", "wide"] as const;

export type Category = (typeof CATEGORIES)[number];
export type DetailCategory = (typeof DETAIL_CATEGORIES)[number];
export type Placement = (typeof PLACEMENTS)[number];
export type Details = (typeof DETAILS)[number];
export type TimelineDetail = {
  [C in DetailCategory]: { placement: Placement; details: Details };
} & { [C in Exclude<Category, DetailCategory>]: { placement: Placement } };
export type BackgroundActivity = (typeof BACKGROUND_ACTIVITY)[number];
export type TimelineWidth = (typeof TIMELINE_WIDTHS)[number];

export interface TimelineSettings {
  detail: TimelineDetail;
  showTurnDiffs: boolean;
  backgroundActivity: BackgroundActivity;
  timelineWidth: TimelineWidth;
}

export type PresetId = "everything" | "detailed" | "compact" | "quiet" | "messages";

function detail(
  shell: [Placement, Details],
  edit: [Placement, Details],
  thinking: [Placement, Details],
  subagents: Placement,
  notices: Placement,
  tools: Placement,
  commentary: Placement,
): TimelineDetail {
  return {
    shell: { placement: shell[0], details: shell[1] },
    edit: { placement: edit[0], details: edit[1] },
    thinking: { placement: thinking[0], details: thinking[1] },
    subagents: { placement: subagents },
    notices: { placement: notices },
    tools: { placement: tools },
    commentary: { placement: commentary },
  };
}

// Req 9.2–9.6, in selector order (Req 9.1).
export const PRESETS: readonly { id: PresetId; label: string; value: TimelineDetail }[] = [
  {
    id: "everything",
    label: "Everything",
    value: detail(
      ["separate", "expanded"],
      ["separate", "expanded"],
      ["separate", "expanded"],
      "separate",
      "separate",
      "separate",
      "separate",
    ),
  },
  {
    id: "detailed",
    label: "Detailed",
    value: detail(
      ["separate", "expanded"],
      ["separate", "expanded"],
      ["grouped", "collapsed"],
      "separate",
      "grouped",
      "grouped",
      "separate",
    ),
  },
  {
    id: "compact",
    label: "Compact",
    value: detail(
      ["grouped", "collapsed"],
      ["grouped", "collapsed"],
      ["grouped", "collapsed"],
      "separate",
      "grouped",
      "grouped",
      "separate",
    ),
  },
  {
    id: "quiet",
    label: "Quiet",
    value: detail(
      ["hidden", "collapsed"],
      ["grouped", "collapsed"],
      ["hidden", "collapsed"],
      "separate",
      "hidden",
      "hidden",
      "separate",
    ),
  },
  {
    id: "messages",
    label: "Messages",
    value: detail(
      ["hidden", "collapsed"],
      ["hidden", "collapsed"],
      ["hidden", "collapsed"],
      "hidden",
      "hidden",
      "hidden",
      "separate",
    ),
  },
];

function presetValue(id: PresetId): TimelineDetail {
  const found = PRESETS.find((p) => p.id === id);
  if (!found) throw new Error(`unknown timeline preset: ${id}`);
  return found.value;
}

function cloneDetail(d: TimelineDetail): TimelineDetail {
  return {
    shell: { ...d.shell },
    edit: { ...d.edit },
    thinking: { ...d.thinking },
    subagents: { ...d.subagents },
    notices: { ...d.notices },
    tools: { ...d.tools },
    commentary: { ...d.commentary },
  };
}

// Req 8.2: compact detail, no turn diffs, background activity left, comfortable width.
export const DEFAULT_SETTINGS: TimelineSettings = {
  detail: cloneDetail(presetValue("compact")),
  showTurnDiffs: false,
  backgroundActivity: "left",
  timelineWidth: "comfortable",
};

function defaults(): TimelineSettings {
  return { ...DEFAULT_SETTINGS, detail: cloneDetail(DEFAULT_SETTINGS.detail) };
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function oneOf<T extends string>(allowed: readonly T[], v: unknown, fallback: T): T {
  return typeof v === "string" && (allowed as readonly string[]).includes(v) ? (v as T) : fallback;
}

function isDetailCategory(c: Category): c is DetailCategory {
  return (DETAIL_CATEGORIES as readonly string[]).includes(c);
}

/** Total parse with field-level fallback (Req 8.3, 8.4, 8.10). Never throws. */
export function parseSettings(raw: string | null): TimelineSettings {
  const out = defaults();
  if (raw === null) return out;
  let data: unknown;
  try {
    data = JSON.parse(raw);
  } catch {
    return out;
  }
  if (!isRecord(data)) return out;

  const rawDetail = isRecord(data.detail) ? data.detail : {};
  for (const c of CATEGORIES) {
    const entry = isRecord(rawDetail[c]) ? rawDetail[c] : {};
    out.detail[c].placement = oneOf(PLACEMENTS, entry.placement, out.detail[c].placement);
    if (isDetailCategory(c)) {
      out.detail[c].details = oneOf(DETAILS, entry.details, out.detail[c].details);
    }
  }
  if (typeof data.showTurnDiffs === "boolean") out.showTurnDiffs = data.showTurnDiffs;
  out.backgroundActivity = oneOf(BACKGROUND_ACTIVITY, data.backgroundActivity, out.backgroundActivity);
  out.timelineWidth = oneOf(TIMELINE_WIDTHS, data.timelineWidth, out.timelineWidth);
  return out;
}

/** JSON of the canonical shape (only known fields, fixed key order). */
export function serializeSettings(s: TimelineSettings): string {
  const d = s.detail;
  return JSON.stringify({
    detail: {
      shell: { placement: d.shell.placement, details: d.shell.details },
      edit: { placement: d.edit.placement, details: d.edit.details },
      thinking: { placement: d.thinking.placement, details: d.thinking.details },
      subagents: { placement: d.subagents.placement },
      notices: { placement: d.notices.placement },
      tools: { placement: d.tools.placement },
      commentary: { placement: d.commentary.placement },
    },
    showTurnDiffs: s.showTurnDiffs,
    backgroundActivity: s.backgroundActivity,
    timelineWidth: s.timelineWidth,
  });
}

/** Set all Timeline_Detail fields to the preset; leave the other fields alone (Req 9.7). */
export function applyPreset(s: TimelineSettings, p: PresetId): TimelineSettings {
  return { ...s, detail: cloneDetail(presetValue(p)) };
}

/**
 * The preset whose Placements all match and whose Details match for every
 * category that is not hidden, or "custom" (Req 9.8, 9.9).
 */
export function detectPreset(d: TimelineDetail): PresetId | "custom" {
  for (const preset of PRESETS) {
    const matches = CATEGORIES.every((c) => {
      const placement = d[c].placement;
      if (placement !== preset.value[c].placement) return false;
      if (placement === "hidden" || !isDetailCategory(c)) return true;
      return d[c].details === preset.value[c].details;
    });
    if (matches) return preset.id;
  }
  return "custom";
}

/** Change one category's Placement only (Req 10.4). */
export function setPlacement(s: TimelineSettings, c: Category, p: Placement): TimelineSettings {
  const next = cloneDetail(s.detail);
  next[c].placement = p;
  return { ...s, detail: next };
}

/** Change one category's Details only (Req 10.4). */
export function setDetails(s: TimelineSettings, c: DetailCategory, d: Details): TimelineSettings {
  const next = cloneDetail(s.detail);
  next[c].details = d;
  return { ...s, detail: next };
}

/** Settings migrated from the legacy Thinking value (Req 11.1–11.4). */
export function fromLegacy(legacy: string | null): TimelineSettings {
  const out = defaults();
  if (legacy === "expanded" || legacy === "collapsed") {
    out.detail.thinking = { placement: "separate", details: legacy };
  } else if (legacy === "hidden") {
    out.detail.thinking = { placement: "hidden", details: "collapsed" };
  }
  return out;
}

/**
 * First-read decision. A present v1 key wins, valid or not, and the legacy key
 * is ignored (Req 11.7). Otherwise migrate from the legacy key (Req 11.1–11.5).
 */
export function initialRead(
  v1: string | null,
  legacy: string | null,
): { settings: TimelineSettings; migrate: boolean } {
  if (v1 !== null) return { settings: parseSettings(v1), migrate: false };
  return { settings: fromLegacy(legacy), migrate: true };
}

// Reactive store: one app-wide signal so the settings page and every open
// timeline agree. Nothing here writes LEGACY_THINKING_KEY (Req 11.8).

function storage(): Storage | undefined {
  try {
    return globalThis.localStorage ?? undefined;
  } catch {
    return undefined;
  }
}

/** Storage operations used by the first-read migration. */
export type MigrationStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

/**
 * Read both keys and migrate on first load (Req 11.5–11.7). Exported so the
 * store's real first-read path can be tested against an in-memory storage.
 */
export function migrate(ls: MigrationStorage | undefined): TimelineSettings {
  let v1: string | null = null;
  let legacy: string | null = null;
  try {
    v1 = ls?.getItem(SETTINGS_KEY) ?? null;
    legacy = ls?.getItem(LEGACY_THINKING_KEY) ?? null;
  } catch {
    return parseSettings(null);
  }
  const { settings, migrate } = initialRead(v1, legacy);
  if (migrate && ls) {
    try {
      ls.setItem(SETTINGS_KEY, serializeSettings(settings));
    } catch {
      // Keep the migrated values in memory and the legacy key for the next load (Req 11.6).
      return settings;
    }
    try {
      ls.removeItem(LEGACY_THINKING_KEY);
    } catch {
      /* the next load sees v1 and ignores the legacy key (Req 11.7) */
    }
  }
  return settings;
}

function load(): TimelineSettings {
  return migrate(storage());
}

const store = createRoot(() => {
  const [get, set] = createSignal<TimelineSettings>(load());
  // Req 14.2, 14.3: the root runs this effect before createRoot returns, so the
  // attribute is set as soon as the module is imported (entry.tsx, before render).
  createEffect(() => {
    if (typeof document !== "undefined") document.documentElement.dataset.timelineWidth = get().timelineWidth;
  });
  return { get, set };
});

if (typeof window !== "undefined") {
  // Another tab wrote or removed the key, or cleared storage (key === null) (Req 8.7, 8.8).
  window.addEventListener("storage", (e) => {
    if (e.key !== null && e.key !== SETTINGS_KEY) return;
    if (e.storageArea && e.storageArea !== storage()) return;
    store.set(parseSettings(e.key === null ? null : e.newValue));
  });
}

/** Current Timeline_Settings (reactive). */
export const timelineSettings: () => TimelineSettings = store.get;

/**
 * Apply a change: the signal updates first so every reader in this tab sees it
 * synchronously (Req 8.6), then the value is persisted; a write error is
 * swallowed and the in-memory value stays (Req 8.5).
 */
export function updateTimelineSettings(change: (s: TimelineSettings) => TimelineSettings): void {
  const next = change(store.get());
  store.set(next);
  try {
    storage()?.setItem(SETTINGS_KEY, serializeSettings(next));
  } catch {
    /* storage unavailable or full */
  }
}
