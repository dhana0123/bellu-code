import type { Links } from "@bellucode/client";

export type LinkName = "console" | "account";

/** Setting that supplies each link target; named in the message shown when it is unset. */
export const LINK_SETTINGS: Record<LinkName, string> = {
  console: "endpoints.console",
  account: "endpoints.account",
};

export type ResolvedLink = { configured: true; url: string } | { configured: false; message: string };

/**
 * Resolves a console or account link from the `links` of `GET /api/info`. The app holds no URL of its own:
 * an absent or empty target yields the "not configured" message that names the setting.
 */
export function resolveLink(links: Links | null | undefined, name: LinkName): ResolvedLink {
  const url = links?.[name];
  if (typeof url === "string" && url.trim() !== "") return { configured: true, url };
  return { configured: false, message: `${name} link not configured (setting ${LINK_SETTINGS[name]})` };
}
