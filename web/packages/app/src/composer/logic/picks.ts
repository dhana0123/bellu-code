// Composer model and agent picks kept in localStorage.
//   bellu.composer.model          the last model picked in any composer ("provider/model")
//   bellu.composer.pick.<session> the model and agent picked in one session's composer
//   bellu.composer.effort.<model> the reasoning effort picked for one "provider/model"
// Storage failures are swallowed; picks then live in an in-memory map for the page's lifetime.
export type PickStore = Pick<Storage, "getItem" | "setItem" | "removeItem">;
export interface SessionPick {
  model?: string;
  agent?: string;
}

/** The agent a composer starts with when nothing else is known: Secure Build. */
export const DEFAULT_AGENT = "build";

const LAST_MODEL_KEY = "bellu.composer.model";
export const pickKey = (sessionId: string) => `bellu.composer.pick.${sessionId}`;
const memory = new Map<string, string>();

function defaultStore(): PickStore | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.localStorage;
  } catch {
    return undefined;
  }
}

function read(key: string, store?: PickStore): string | undefined {
  // memory only holds values whose last write failed, so it wins over a stale stored value.
  const kept = memory.get(key);
  if (kept !== undefined) return kept;
  try {
    const value = (store ?? defaultStore())?.getItem(key);
    if (typeof value === "string") return value;
  } catch {
    // storage unavailable
  }
  return undefined;
}

function write(key: string, value: string, store?: PickStore): void {
  memory.set(key, value);
  try {
    const s = store ?? defaultStore();
    if (!s) return;
    if (value === "") s.removeItem(key);
    else s.setItem(key, value);
    memory.delete(key);
  } catch {
    // kept in memory
  }
}

/** The last model picked in any composer, or "" for the server default. */
export function loadLastModel(store?: PickStore): string {
  return read(LAST_MODEL_KEY, store) ?? "";
}

export function saveLastModel(key: string, store?: PickStore): void {
  write(LAST_MODEL_KEY, key, store);
}

export function loadSessionPick(sessionId: string, store?: PickStore): SessionPick {
  const raw = read(pickKey(sessionId), store);
  if (!raw) return {};
  try {
    const v = JSON.parse(raw) as unknown;
    if (!v || typeof v !== "object") return {};
    const o = v as Record<string, unknown>;
    return {
      ...(typeof o.model === "string" ? { model: o.model } : {}),
      ...(typeof o.agent === "string" && o.agent ? { agent: o.agent } : {}),
    };
  } catch {
    return {};
  }
}

export function saveSessionPick(sessionId: string, change: SessionPick, store?: PickStore): void {
  const next = { ...loadSessionPick(sessionId, store), ...change };
  write(pickKey(sessionId), JSON.stringify(next), store);
}

/** The Reasoning_Effort values a composer can pick, in menu order. */
export const EFFORTS = ["off", "low", "medium", "high"] as const;
/** Every effort value a model's list can hold, in menu order. */
export const ALL_EFFORTS = ["off", "none", "minimal", "low", "medium", "high", "xhigh", "max"] as const;
export type Effort = (typeof ALL_EFFORTS)[number];
export const DEFAULT_EFFORT: Effort = "medium";
const isEffort = (v: unknown): v is Effort => (ALL_EFFORTS as readonly unknown[]).includes(v);

/** The model's effort list, filtered to known values with order kept. Missing or null means [] (no control). */
export function effortsOf(m: { efforts?: readonly string[] | null } | undefined): Effort[] {
  return (m?.efforts ?? []).filter(isEffort);
}

/**
 * `current` when the list has it, else the list default: medium when listed, else the lowest active
 * effort (first entry other than off/none), else the first entry. undefined for an empty list.
 */
export function effortFor(current: string | null | undefined, list: readonly Effort[]): Effort | undefined {
  if (list.length === 0) return undefined;
  if (current && (list as readonly string[]).includes(current)) return current as Effort;
  if (list.includes("medium")) return "medium";
  return list.find((e) => e !== "off" && e !== "none") ?? list[0];
}

/** The stored effort for a model if it is a known value, else undefined. Never writes. */
export function loadStoredEffort(modelKey: string, store?: PickStore): Effort | undefined {
  const raw = read(effortKey(modelKey), store);
  return isEffort(raw) ? raw : undefined;
}
/** `bellu.composer.effort.<provider_id>/<model_id>` */
export const effortKey = (modelKey: string) => `bellu.composer.effort.${modelKey}`;
/** Exact lowercase match of one of EFFORTS, else "medium". */
export function parseEffort(raw: string | null | undefined): Effort {
  return (EFFORTS as readonly string[]).includes(raw ?? "") ? (raw as Effort) : DEFAULT_EFFORT;
}
/** The saved effort for a model, or "medium". Never writes, even when the stored value is invalid. */
export function loadEffort(modelKey: string, store?: PickStore): Effort {
  return parseEffort(read(effortKey(modelKey), store));
}
/** Writes this model's effort key only; on storage failure the value is kept in the in-memory map. */
export function saveEffort(modelKey: string, effort: Effort, store?: PickStore): void {
  write(effortKey(modelKey), effort, store);
}
/**
 * The picks a composer opens with. Model: this session's own pick, then the model stored on the session,
 * then the last model picked anywhere, then "" (server default). Agent: this session's pick, then the
 * session's agent, then Secure Build.
 */
export function initialPicks(
  local: SessionPick,
  session: { agent?: string; model?: { provider_id: string; model_id: string } } | undefined,
  lastModel: string,
): { model: string; agent: string } {
  const stored = session?.model ? `${session.model.provider_id}/${session.model.model_id}` : undefined;
  return {
    model: local.model ?? stored ?? lastModel,
    agent: local.agent || session?.agent || DEFAULT_AGENT,
  };
}
