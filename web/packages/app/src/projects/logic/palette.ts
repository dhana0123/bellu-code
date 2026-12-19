import { TILE_HUES, tileHue, type TileHue } from "../../shell/logic/projects";

/** The colour names a project may carry; the same nine as the theme tile hues. */
export const PALETTE: readonly TileHue[] = TILE_HUES;

export function isPalette(value: string): value is TileHue {
  return (PALETTE as readonly string[]).includes(value);
}

/** The project's own colour when it is a palette name, else a hue derived from its id. */
export function projectHue(project: { id: string; color: string }): TileHue {
  return isPalette(project.color) ? project.color : tileHue(project.id);
}
