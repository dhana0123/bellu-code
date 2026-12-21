import { createOperations, createRequester } from "@bellucode/client";
import { createSignal, getOwner, onCleanup } from "solid-js";

export type VulnKind = "basic" | "hosted" | "self_hosted";
export interface VulnSource {
  kind: VulnKind;
  label: string;
}

/** Local shape of the vuln.source op, so tests can stub it. */
export interface VulnSourceApi {
  source(): Promise<{ kind: string; label: string }>;
}

export const BASIC_BANNER_TEXT =
  "Basic scan: only known package warnings from OSV. Results are incomplete. Sign in to Bellu Intel for full results.";
export const BASIC_SUMMARY_TEXT = "Sign in to Bellu Intel for full results.";
export const DISMISS_KEY = "bellu.basicBanner.dismissed";
export const POLL_MS = 2000;

/** The banner shows while the source is basic and the user has not dismissed it. */
export const bannerVisible = (kind: VulnKind | null | undefined, dismissed: boolean): boolean => kind === "basic" && !dismissed;
/** The summary line shows whenever the source is basic, dismissed or not. */
export const summaryVisible = (kind: VulnKind | null | undefined): boolean => kind === "basic";

type StorageLike = Pick<Storage, "getItem" | "setItem">;
function store(): StorageLike | undefined {
  try {
    return typeof sessionStorage === "undefined" ? undefined : sessionStorage;
  } catch {
    return undefined;
  }
}

export function readDismissed(storage: StorageLike | undefined = store()): boolean {
  try {
    return storage?.getItem(DISMISS_KEY) === "1";
  } catch {
    return false;
  }
}

export function writeDismissed(storage: StorageLike | undefined = store()): void {
  try {
    storage?.setItem(DISMISS_KEY, "1");
  } catch {
    /* storage unavailable: dismissal lasts for this page load only */
  }
}

// Shared by every page in this window, so dismissing on one hides the banner on the other.
const [dismissedSig, setDismissedSig] = createSignal(readDismissed());

export function dismissBanner(): void {
  writeDismissed();
  setDismissedSig(true);
}

export const isDismissed = dismissedSig;

export interface VulnSourceOptions {
  pollMs?: number;
}

/**
 * Active vulnerability source, polled every 2 s until disposed (or the owner is cleaned up).
 * `kind()` is null until the first answer. A failed poll keeps the last known source.
 */
export function createVulnSource(api: VulnSourceApi, opts: VulnSourceOptions = {}) {
  const pollMs = opts.pollMs ?? POLL_MS;
  const [source, setSource] = createSignal<VulnSource | null>(null);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let disposed = false;

  const tick = async () => {
    try {
      const s = await api.source();
      if (!disposed) setSource({ kind: s.kind as VulnKind, label: s.label });
    } catch {
      /* keep last source */
    }
    if (!disposed) timer = setTimeout(() => void tick(), pollMs);
  };
  void tick();

  const dispose = () => {
    disposed = true;
    clearTimeout(timer);
  };
  if (getOwner()) onCleanup(dispose);

  const kind = () => source()?.kind ?? null;
  return {
    source,
    kind,
    dismissed: dismissedSig,
    dismiss: dismissBanner,
    bannerVisible: () => bannerVisible(kind(), dismissedSig()),
    summaryVisible: () => summaryVisible(kind()),
    dispose,
  };
}

export const defaultVulnSourceApi = (): VulnSourceApi => {
  const ops = createOperations(createRequester({ baseUrl: "" }));
  return { source: () => ops.vuln.source() };
};
