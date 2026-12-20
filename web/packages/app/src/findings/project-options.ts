import type { TileHue } from "@bellucode/ui";

/** The fields of a project the switcher needs. */
export interface SwitcherProject {
  key: string;
  name: string;
  hue: TileHue;
  root: string;
}

/** The fields of a scan root the switcher needs. */
export interface SwitcherRoot {
  path: string;
  assetId?: string;
}

export interface ProjectOption {
  key: string;
  name: string;
  hue: TileHue;
  /** The `asset` filter value; undefined when the project has no scan root with an asset id. */
  assetId: string | undefined;
  disabled: boolean;
  hint?: string;
}

export const NOT_SCANNED_HINT = "Not scanned yet";

/** One option per project; a project is enabled only when a scan root at its folder has an `assetId`. */
export function projectOptions(
  projects: readonly SwitcherProject[],
  roots: readonly SwitcherRoot[],
): ProjectOption[] {
  return projects.map((project) => {
    const assetId = roots.find((r) => r.path === project.root && r.assetId)?.assetId;
    return assetId
      ? { key: project.key, name: project.name, hue: project.hue, assetId, disabled: false }
      : { key: project.key, name: project.name, hue: project.hue, assetId: undefined, disabled: true, hint: NOT_SCANNED_HINT };
  });
}

export type SwitcherSelection =
  | { kind: "all"; label: string }
  | { kind: "project"; label: string; option: ProjectOption }
  | { kind: "raw"; label: string };

/** What the switcher shows for the `asset` filter: "All projects", the project, or the raw asset id. */
export function resolveSelection(asset: string, options: readonly ProjectOption[]): SwitcherSelection {
  if (!asset) return { kind: "all", label: "All projects" };
  const option = options.find((o) => o.assetId === asset);
  return option ? { kind: "project", label: option.name, option } : { kind: "raw", label: asset };
}
