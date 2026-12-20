import { isAbsolute } from "node:path"

/** Pure security rules for what the window may open and what the page may ask for. */

/** Returns the URL when it is a well-formed http or https URL, else null. */
export function parseExternalUrl(raw: unknown): URL | null {
  if (typeof raw !== "string" || raw.length === 0 || raw.length > 4096) return null
  let url: URL
  try {
    url = new URL(raw)
  } catch {
    return null
  }
  return url.protocol === "http:" || url.protocol === "https:" ? url : null
}

export type NavigationDecision = "allow" | "external" | "deny"

/** Same origin stays in the window, http(s) elsewhere goes to the system browser, the rest is dropped. */
export function classifyNavigation(raw: string, serverOrigin: string): NavigationDecision {
  const url = parseExternalUrl(raw)
  if (!url) return "deny"
  return url.origin === serverOrigin ? "allow" : "external"
}

/** Only clipboard writes are granted. */
const ALLOWED_PERMISSIONS = new Set(["clipboard-sanitized-write"])

export function isAllowedPermission(permission: string): boolean {
  return ALLOWED_PERMISSIONS.has(permission)
}

/** True when an IPC message came from a page of the bundled server. */
export function isTrustedSender(frameUrl: string | undefined, serverOrigin: string): boolean {
  if (!frameUrl) return false
  try {
    return new URL(frameUrl).origin === serverOrigin
  } catch {
    return false
  }
}

/** Absolute, non-empty path without NUL bytes. */
export function isValidPath(p: unknown): p is string {
  return typeof p === "string" && p.length > 0 && p.length < 4096 && !p.includes("\0") && isAbsolute(p)
}

/** Parses bellu://open?path=<dir>. Returns the directory path, or null for anything else. */
export function parseOpenLink(raw: string): string | null {
  let url: URL
  try {
    url = new URL(raw)
  } catch {
    return null
  }
  if (url.protocol !== "bellu:" || url.hostname !== "open") return null
  const path = url.searchParams.get("path")
  return isValidPath(path) ? path : null
}
