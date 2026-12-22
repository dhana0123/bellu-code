import { createSignal } from "solid-js";
import { desktop, type UpdateStatus } from "../../desktop";

/** What the update banner shows: restart into a downloaded update, or download one by hand. */
export type UpdateBanner = { kind: "restart"; version: string } | { kind: "download"; version: string; url: string };

/** The banner for a status, or null. A version the user dismissed stays hidden until a newer one arrives. */
export function bannerFor(status: UpdateStatus | null, dismissed: string | null): UpdateBanner | null {
  if (!status) return null;
  if (status.state === "downloaded" && status.version !== dismissed) return { kind: "restart", version: status.version };
  if (status.state === "manual" && status.version !== dismissed) return { kind: "download", version: status.version, url: status.url };
  return null;
}

/** One line for the settings row. */
export function statusText(status: UpdateStatus | null): string {
  switch (status?.state) {
    case undefined:
      return "";
    case "checking":
      return "Checking for updates…";
    case "available":
      return `Downloading ${status.version}…`;
    case "downloaded":
      return `${status.version} is ready. Restart to update.`;
    case "manual":
      return `${status.version} is available to download.`;
    case "none":
      return "Bellu Code is up to date.";
    case "disabled":
      return "This build does not check for updates.";
    case "error":
      return `Update check failed: ${status.message}`;
  }
}

const [status, setStatus] = createSignal<UpdateStatus | null>(null);
const [dismissed, setDismissed] = createSignal<string | null>(null);
let listening = false;

/** Shared update state of the desktop app. Outside the desktop app everything stays empty. */
export function updates() {
  if (!listening) {
    const d = desktop();
    if (d) {
      listening = true;
      d.onUpdateStatus((s) => {
        // A background check that finds nothing keeps the banner of a pending update.
        setStatus((prev) => (s.state === "error" && (prev?.state === "downloaded" || prev?.state === "manual") ? prev : s));
      });
    }
  }
  return {
    status,
    banner: () => bannerFor(status(), dismissed()),
    dismiss: () => setDismissed(bannerFor(status(), null)?.version ?? null),
    restart: () => void desktop()?.installUpdate(),
    download: (url: string) => void desktop()?.openExternal(url),
    check: () => void desktop()?.checkUpdate?.(),
    canCheck: () => Boolean(desktop()?.checkUpdate),
  };
}
