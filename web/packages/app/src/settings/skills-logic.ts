/** Enabled-state overrides the user has applied but the loaded list may not yet reflect. */
export type EnabledState = Readonly<Record<string, boolean>>;

/** Returns a new state with the skill's enabled value set, or the override removed when `value` is null. */
export function applyEnabled(state: EnabledState, name: string, value: boolean | null): EnabledState {
  const next = { ...state };
  if (value === null) delete next[name];
  else next[name] = value;
  return next;
}

/** The value shown for a skill: the override when present, otherwise the loaded one. */
export const shownEnabled = (state: EnabledState, name: string, loaded: boolean): boolean => state[name] ?? loaded;

/** Whether a URL may be used as a Skill_Index link: absolute https only. */
export function isHttpsUrl(value: string): boolean {
  try {
    return new URL(value).protocol === "https:";
  } catch {
    return false;
  }
}
