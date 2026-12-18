/** Compact age: "now", "Nm", "Nh" or "Nd". Negative differences count as 0. */
export function compactAge(thenMs: number, nowMs: number): string {
  const d = Math.max(0, Math.floor((nowMs - thenMs) / 1000));
  if (d < 60) return "now";
  if (d < 3600) return `${Math.floor(d / 60)}m`;
  if (d < 86400) return `${Math.floor(d / 3600)}h`;
  return `${Math.floor(d / 86400)}d`;
}
