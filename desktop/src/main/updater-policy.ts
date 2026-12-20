/** True when updates may run: a packaged build that has an update feed, with the switch not turned off. */
export function updatesEnabled(env: Record<string, string | undefined>, packaged: boolean, hasFeed: boolean): boolean {
  if (env.BELLU_DESKTOP_NO_UPDATE === "1") return false
  return packaged && hasFeed
}
