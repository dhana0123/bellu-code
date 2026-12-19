/** Location chip formatting and missing-folder detection. */

/** Path segments of dir, accepting "/" and "\" separators and ignoring empty ones. */
function segments(dir: string): string[] {
  return dir.split(/[\\/]+/).filter((s) => s !== "");
}

/** The last two path segments of dir joined by "/"; "/" for the root. */
export function locationLabel(dir: string): string {
  const segs = segments(dir);
  if (segs.length === 0) return dir.trim() === "" ? "" : "/";
  return segs.slice(-2).join("/");
}

/** The tooltip of the location chip: the full path. */
export function locationTooltip(dir: string): string {
  return dir;
}

/** True while the session folder does not exist on disk. */
export function isMissing(info: { directory_missing?: boolean }): boolean {
  return info.directory_missing === true;
}
