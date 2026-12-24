import { createContext, useContext } from "solid-js";
import type { LiveState } from "./logic/deltas";
/** Live (transient) session state, provided by the Timeline so tool renderers can read streamed output. */
export const LiveContext = createContext<() => LiveState | undefined>();
export function useLive(): LiveState | undefined {
  return useContext(LiveContext)?.();
}
/** Reactive accessor of the live state; read it inside effects and memos to follow updates. */
export function useLiveAccessor(): () => LiveState | undefined {
  const get = useContext(LiveContext);
  return () => get?.();
}
