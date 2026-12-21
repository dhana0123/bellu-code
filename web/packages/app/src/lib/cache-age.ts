/** Formats a cache age (seconds) as "Updated …". Negative/non-finite input counts as 0. */
export function formatAge(ageSeconds: number): string {
  const s = Number.isFinite(ageSeconds) && ageSeconds > 0 ? ageSeconds : 0
  if (s < 60) return "Updated just now"
  const m = Math.floor(s / 60)
  if (m < 60) return `Updated ${m}m ago`
  const h = Math.floor(s / 3600)
  if (h < 24) return `Updated ${h}h ago`
  return `Updated ${Math.floor(s / 86400)}d ago`
}
