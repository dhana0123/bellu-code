import type { DeviceStart, IntelApi, IntelloginStatus } from "@bellucode/client";
import { createSignal } from "solid-js";
import { desktop } from "../desktop";

export type IntelState =
  | { type: "loading" }
  | { type: "disconnected"; revoked?: boolean }
  | { type: "popup" }
  | { type: "device"; userCode: string; uri: string; expiresAt: number }
  | { type: "connected"; email: string }
  | { type: "failed"; reason: string }
  | { type: "unsupported" };

export const STATUS_POLL_MS = 2000;
/** A popup flow that has not connected after this long returns to `disconnected`. */
export const POPUP_TIMEOUT_MS = 10 * 60 * 1000;
export const INTEL_MESSAGE_TYPE = "bellu-intel-connected";

export interface IntelTimers {
  setTimeout(fn: () => void, ms: number): unknown;
  clearTimeout(handle: unknown): void;
}

export interface PopupHandle {
  closed?: boolean;
  close?(): void;
}

export interface IntelOptions {
  timers?: IntelTimers;
  now?: () => number;
  statusPollMs?: number;
  popupTimeoutMs?: number;
  /** Opens the authorize URL. Returns null when blocked. Defaults to `openIntelPopup`. */
  openPopup?: (url: string) => PopupHandle | null;
  /** Origin of the API server; messages from it and from `appOrigin` are accepted. */
  apiOrigin?: string;
  appOrigin?: string;
  /** Subscribes to window messages and returns the unsubscribe. Defaults to `window.addEventListener`. */
  listen?: (handler: (event: { origin: string; data: unknown }) => void) => () => void;
}

const defaultTimers: IntelTimers = {
  setTimeout: (fn, ms) => setTimeout(fn, ms),
  clearTimeout: (h) => clearTimeout(h as ReturnType<typeof setTimeout>),
};

/**
 * Opens `url` in a centred popup. Returns null when the browser blocks it.
 * In the desktop app a popup window is not possible (the shell sends every outside URL to the system
 * browser and denies window.open, which returns null), so the URL goes to the system browser and a
 * handle with nothing to close is returned. The status poll then finishes the flow once the loopback
 * callback has connected the account.
 */
export function openIntelPopup(url: string, open: typeof window.open = window.open.bind(window)): PopupHandle | null {
  const bridge = desktop();
  if (bridge) {
    try {
      void bridge.openExternal(url).catch(() => {});
    } catch {
      return null;
    }
    return {};
  }
  try {
    return open(url, "bellu-intel-login", "popup=yes,width=520,height=720");
  } catch {
    return null;
  }
}

/** True when a message of this origin and shape is the callback page's "connected" hint. */
export function isIntelMessage(event: { origin: string; data: unknown }, origins: readonly (string | undefined)[]): boolean {
  if (!event.origin || !origins.includes(event.origin)) return false;
  const data = event.data as { type?: unknown } | null;
  return typeof data === "object" && data !== null && data.type === INTEL_MESSAGE_TYPE;
}

function errorCode(e: unknown): string {
  const body = (e as { body?: { error?: { code?: unknown } } } | null)?.body;
  const code = body?.error?.code;
  return typeof code === "string" ? code : "error";
}

function fromStatus(s: IntelloginStatus): IntelState {
  if (s.connected || s.state === "connected") return { type: "connected", email: s.email };
  return s.state === "revoked" ? { type: "disconnected", revoked: true } : { type: "disconnected" };
}

/**
 * State of the Bellu Intel sign-in banner.
 *
 * loading -> disconnected | connected | failed | unsupported (no `api.intel`)
 * disconnected | failed -> signIn() -> popup, or device when the popup is blocked or start answers callback_unreachable
 * disconnected | failed -> useCode() -> device
 * popup -> connected (status poll or message hint) | disconnected (timeout, cancel) | failed (error)
 * device -> connected | failed{denied|expired|error} | disconnected (cancel)
 * connected -> disconnect() -> disconnected
 *
 * Every transition is keyed to a generation counter so a result from a replaced flow is dropped.
 */
export function createIntelState(api: { intel?: IntelApi }, opts: IntelOptions = {}) {
  const intel = api.intel;
  const timers = opts.timers ?? defaultTimers;
  const now = opts.now ?? Date.now;
  const statusMs = opts.statusPollMs ?? STATUS_POLL_MS;
  const popupTimeoutMs = opts.popupTimeoutMs ?? POPUP_TIMEOUT_MS;
  const openPopup = opts.openPopup ?? ((url: string) => openIntelPopup(url));
  const appOrigin = opts.appOrigin ?? (typeof window !== "undefined" ? window.location.origin : undefined);
  const [state, setState] = createSignal<IntelState>(intel ? { type: "loading" } : { type: "unsupported" });
  let gen = 0;
  let timer: unknown;
  let popup: PopupHandle | null = null;

  const stopTimer = () => {
    if (timer !== undefined) timers.clearTimeout(timer);
    timer = undefined;
  };
  const closePopup = () => {
    try {
      popup?.close?.();
    } catch {
      // A detached or cross-origin handle may refuse close().
    }
    popup = null;
  };
  /** Starts a new flow and cancels whatever was in flight. */
  const begin = () => {
    stopTimer();
    closePopup();
    return ++gen;
  };
  const schedule = (mine: number, ms: number, fn: () => void) => {
    timer = timers.setTimeout(() => {
      timer = undefined;
      if (mine === gen) fn();
    }, ms);
  };
  const finish = (mine: number, next: IntelState) => {
    if (mine !== gen) return;
    // A final state ends the flow: bump the generation so its other in-flight checks are dropped.
    gen++;
    stopTimer();
    closePopup();
    setState(next);
  };

  async function load() {
    if (!intel) return;
    const mine = begin();
    try {
      finish(mine, fromStatus(await intel.status()));
    } catch (e) {
      finish(mine, { type: "failed", reason: errorCode(e) });
    }
  }

  /** One status check while a flow is pending. Errors are transient and keep the flow going. */
  async function checkStatus(mine: number): Promise<boolean> {
    if (!intel) return false;
    try {
      const s = await intel.status();
      if (mine !== gen) return true;
      if (s.connected || s.state === "connected") {
        finish(mine, { type: "connected", email: s.email });
        return true;
      }
    } catch {
      // Keep polling.
    }
    return false;
  }

  function pollPopup(mine: number, deadline: number) {
    schedule(mine, statusMs, async () => {
      if (await checkStatus(mine)) return;
      if (mine !== gen) return;
      if (now() >= deadline) return finish(mine, { type: "disconnected" });
      pollPopup(mine, deadline);
    });
  }

  async function startDevice(mine: number) {
    if (!intel) return;
    let start: DeviceStart;
    try {
      start = await intel.device.start();
    } catch (e) {
      return finish(mine, { type: "failed", reason: errorCode(e) });
    }
    if (mine !== gen) return;
    const expiresAt = now() + start.expiresIn * 1000;
    setState({
      type: "device",
      userCode: start.userCode,
      uri: start.verificationUriComplete || start.verificationUri,
      expiresAt,
    });
    const interval = Math.max(1, start.interval) * 1000;
    const tick = () =>
      schedule(mine, interval, async () => {
        let result: string;
        try {
          result = (await intel.device.poll()).result;
        } catch (e) {
          return finish(mine, { type: "failed", reason: errorCode(e) });
        }
        if (mine !== gen) return;
        if (result === "connected") {
          if (await checkStatus(mine)) return;
          if (mine !== gen) return;
          return finish(mine, { type: "failed", reason: "error" });
        }
        if (result === "denied" || result === "expired") return finish(mine, { type: "failed", reason: result });
        if (now() >= expiresAt) return finish(mine, { type: "failed", reason: "expired" });
        tick();
      });
    tick();
  }

  async function signIn() {
    if (!intel) return;
    const mine = begin();
    let url: string;
    try {
      url = (await intel.connect.start()).url;
    } catch (e) {
      if (mine !== gen) return;
      if (errorCode(e) === "callback_unreachable") return startDevice(mine);
      return finish(mine, { type: "failed", reason: errorCode(e) });
    }
    if (mine !== gen) return;
    // Opening happens after the await, so some browsers block it. A null handle sends the user to the code flow.
    popup = openPopup(url);
    if (!popup) return startDevice(mine);
    setState({ type: "popup" });
    pollPopup(mine, now() + popupTimeoutMs);
  }

  function useCode() {
    if (!intel) return Promise.resolve();
    return startDevice(begin());
  }

  /** Cancels a pending popup or device flow. */
  function cancel() {
    begin();
    if (intel) setState({ type: "disconnected" });
  }

  async function disconnect() {
    if (!intel) return;
    const mine = begin();
    try {
      await intel.disconnect();
    } catch (e) {
      return finish(mine, { type: "failed", reason: errorCode(e) });
    }
    finish(mine, { type: "disconnected" });
  }

  const listen =
    opts.listen ??
    ((handler) => {
      if (typeof window === "undefined") return () => {};
      const fn = (e: MessageEvent) => handler({ origin: e.origin, data: e.data });
      window.addEventListener("message", fn);
      return () => window.removeEventListener("message", fn);
    });
  const unlisten = intel
    ? listen((event) => {
        // The message is only a hint; status decides.
        if (state().type !== "popup") return;
        if (!isIntelMessage(event, [opts.apiOrigin, appOrigin])) return;
        void checkStatus(gen);
      })
    : () => {};

  function dispose() {
    unlisten();
    begin();
  }

  return { state, load, signIn, useCode, cancel, disconnect, dispose };
}
