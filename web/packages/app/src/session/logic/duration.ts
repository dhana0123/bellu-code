/** Compact duration: milliseconds below one second, seconds with one decimal above. "" for invalid input. */
export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return "";
  return ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(1)}s`;
}
/** Elapsed thinking time in whole seconds: "<1s" below one second, else floor((end - start) / 1000) + "s" (Req 7.6). */
export function elapsedLabel(start: number, end: number): string {
  const ms = end - start;
  return ms < 1000 ? "<1s" : `${Math.floor(ms / 1000)}s`;
}
