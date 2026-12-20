/** Where Settings' Back button returns: the last screen outside Settings, such as the session the user came from. */
let target = "/";

/** Remembers a location unless it is inside Settings. */
export function rememberReturn(location: { pathname: string; search?: string; hash?: string }): void {
  if (location.pathname.startsWith("/settings")) return;
  target = `${location.pathname}${location.search ?? ""}${location.hash ?? ""}`;
}

export const returnTarget = (): string => target;
