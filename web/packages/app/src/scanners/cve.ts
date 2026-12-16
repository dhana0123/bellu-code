import type { CveStatus } from "@bellucode/client";
import { createSignal } from "solid-js";
export type CveState =
  | { type: "loading"; data?: CveStatus }
  | { type: "ready"; data: CveStatus }
  | { type: "failed"; data?: CveStatus }
  | { type: "unsupported" };
/** One line for the CVE data panel: what is installed, how old it is, and whether it is stale. */
export function describeCve(data: CveStatus): string {
  if (!data.dbInstalled) return "No CVE database installed";
  const age = data.dataAgeHours < 48 ? `${data.dataAgeHours} h old` : `${Math.floor(data.dataAgeHours / 24)} days old`;
  return data.stale ? `CVE data is stale (${age}, limit ${data.staleLimitHours} h)` : `CVE data is current (${age})`;
}
/**
 * State of the CVE data panel. A newer load replaces an older one still in flight; a failed refresh keeps the data
 * already shown.
 */
export function createCveState(api: { cveStatus?: () => Promise<CveStatus> }) {
  const [state, setState] = createSignal<CveState>(api.cveStatus ? { type: "loading" } : { type: "unsupported" });
  let attempt = 0;
  async function load() {
    const fetchStatus = api.cveStatus;
    if (!fetchStatus) return;
    const mine = ++attempt;
    setState((current) => ({ type: "loading", ...("data" in current && current.data ? { data: current.data } : {}) }));
    try {
      const data = await fetchStatus();
      if (mine === attempt) setState({ type: "ready", data });
    } catch {
      if (mine === attempt) setState((current) => ({ type: "failed", ...("data" in current && current.data ? { data: current.data } : {}) }));
    }
  }
  return { state, load };
}
