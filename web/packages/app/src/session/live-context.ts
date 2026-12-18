import { createContext, useContext } from "solid-js";
import type { LiveState } from "./logic/deltas";
/** Live (transient) session state, provided by the Timeline so tool renderers can read streamed output. */
export const LiveContext = createContext<() => LiveState | undefined>();
export function useLive(): LiveState | undefined {
  return useContext(LiveContext)?.();
}
