/** True when updates may run: a packaged build that has an update feed, with the switch not turned off. */
export function updatesEnabled(env: Record<string, string | undefined>, packaged: boolean, hasFeed: boolean): boolean {
  if (env.BELLU_DESKTOP_NO_UPDATE === "1") return false
  return packaged && hasFeed
}

/**
 * "auto" downloads and installs updates; "notify" only reports them and links to the release page.
 * macOS refuses to install an update into an unsigned app, so unsigned Mac builds notify.
 */
export function updateMode(platform: string, macSigned: unknown): "auto" | "notify" {
  if (platform !== "darwin") return "auto"
  return macSigned === true || macSigned === "true" ? "auto" : "notify"
}

/** The GitHub release page of a version, where the installers can be downloaded by hand. */
export function releasePage(version: string): string {
  return `https://github.com/dhana0123/bellu-code/releases/tag/v${encodeURIComponent(version.replace(/^v/, ""))}`
}
