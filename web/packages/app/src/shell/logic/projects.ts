export const TILE_HUES = ["orange", "yellow", "cyan", "green", "red", "pink", "blue", "purple", "grey"] as const;
export type TileHue = (typeof TILE_HUES)[number];

export interface ProjectEntry {
  key: string;
  name: string;
  hue: TileHue;
  /** Larger of `lastUsed` and the newest session update */
  lastActivity: number;
  /** Absolute folder of the project */
  root: string;
  /** Colour name; empty is automatic */
  color: string;
  /** Epoch milliseconds of the last session start; 0 when none */
  lastUsed: number;
  /** The project of the folder the server was started in */
  current: boolean;
  git: boolean;
  missing: boolean;
  sessionCount: number;
}

/** Stable hue for a project key (32-bit FNV-1a). */
export function tileHue(key: string): TileHue {
  let h = 0x811c9dc5;
  for (let i = 0; i < key.length; i++) h = Math.imul(h ^ key.charCodeAt(i), 0x01000193) >>> 0;
  return TILE_HUES[h % TILE_HUES.length];
}
