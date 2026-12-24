// Timeline settings: OpenCode's three session settings (thinking, grouping,
// verbosity) plus the per-turn changed-files toggle, the background activity
// position and the timeline width. Stored as one JSON object under
// `bellu.timeline.v1`. This module holds the types, the pure functions and
// the app-wide reactive store.
import { createEffect, createRoot, createSignal } from "solid-js";

export const SETTINGS_KEY = "bellu.timeline.v1";
export const LEGACY_THINKING_KEY = "bellu.timeline.thinking";

export const THINKING = ["hide", "show"] as const;
export const GROUPING = ["none", "auto"] as const;
export const VERBOSITY = ["low", "medium", "high"] as const;
export const BACKGROUND_ACTIVITY = ["off", "left", "center", "right"] as const;
export const TIMELINE_WIDTHS = ["focused", "comfortable", "wide"] as const;

export type Thinking = (typeof THINKING)[number];
export type Grouping = (typeof GROUPING)[number];
export type Verbosity = (typeof VERBOSITY)[number];
export type BackgroundActivity = (typeof BACKGROUND_ACTIVITY)[number];
export type TimelineWidth = (typeof TIMELINE_WIDTHS)[number];

export interface TimelineSettings {
  thinking: Thinking;
  grouping: Grouping;
  verbosity: Verbosity;
  showTurnDiffs: boolean;
  backgroundActivity: BackgroundActivity;
  timelineWidth: TimelineWidth;
}

export const DEFAULT_SETTINGS: TimelineSettings = {
  thinking: "hide",
  grouping: "auto",
  verbosity: "low",
  showTurnDiffs: false,
  backgroundActivity: "left",
  timelineWidth: "comfortable",
};

function defaults(): TimelineSettings {
  return { ...DEFAULT_SETTINGS };
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function oneOf<T extends string>(allowed: readonly T[], v: unknown, fallback: T): T {
  return typeof v === "string" && (allowed as readonly string[]).includes(v) ? (v as T) : fallback;
}

function isValid<T extends string>(allowed: readonly T[], v: unknown): v is T {
  return typeof v === "string" && (allowed as readonly string[]).includes(v);
}

/** Thinking derived from an Old_Settings `detail` object. */
function thinkingFromDetail(detail: unknown): Thinking {
  const t = isRecord(detail) && isRecord(detail.thinking) ? detail.thinking : {};
  return t.placement === "hidden" || t.details === "collapsed" ? "hide" : "show";
}

/** Total parse with per-field fallback. Never throws. */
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

  if (isValid(THINKING, data.thinking)) out.thinking = data.thinking;
  else if ("detail" in data) out.thinking = thinkingFromDetail(data.detail);
  out.grouping = oneOf(GROUPING, data.grouping, out.grouping);
  out.verbosity = oneOf(VERBOSITY, data.verbosity, out.verbosity);
  if (typeof data.showTurnDiffs === "boolean") out.showTurnDiffs = data.showTurnDiffs;
  out.backgroundActivity = oneOf(BACKGROUND_ACTIVITY, data.backgroundActivity, out.backgroundActivity);
  out.timelineWidth = oneOf(TIMELINE_WIDTHS, data.timelineWidth, out.timelineWidth);
  return out;
}

/** JSON of the canonical shape (only known fields, fixed key order). */
export function serializeSettings(s: TimelineSettings): string {
  return JSON.stringify({
    thinking: s.thinking,
    grouping: s.grouping,
    verbosity: s.verbosity,
    showTurnDiffs: s.showTurnDiffs,
    backgroundActivity: s.backgroundActivity,
    timelineWidth: s.timelineWidth,
  });
}

/** Settings migrated from the legacy Thinking value. */
export function fromLegacy(legacy: string | null): TimelineSettings {
  const out = defaults();
  if (legacy === "hidden" || legacy === "collapsed") out.thinking = "hide";
  else if (legacy === "expanded") out.thinking = "show";
  return out;
}

/**
 * First-read decision. A present v1 key wins, valid or not, and the legacy key
 * is ignored. Otherwise migrate from the legacy key.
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
