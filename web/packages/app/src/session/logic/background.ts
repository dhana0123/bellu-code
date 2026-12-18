import type { BackgroundChild, Event } from "@bellucode/client";

/**
 * Applies a background-subagent event to the running children of one parent session. Other
 * sessions' events and other types return the list unchanged (same reference).
 */
export function applyBackgroundEvent(list: readonly BackgroundChild[], parentId: string, event: Event): readonly BackgroundChild[] {
  switch (event.type) {
    case "subagent.background.started": {
      const d = event.data;
      if (d.parent_session_id !== parentId || list.some((c) => c.session_id === d.session_id)) return list;
      return [...list, { session_id: d.session_id, parent_session_id: d.parent_session_id, agent: d.agent }];
    }
    case "subagent.background.ended":
      return list.some((c) => c.session_id === event.data.session_id) ? list.filter((c) => c.session_id !== event.data.session_id) : list;
    default:
      return list;
  }
}

/** "1 subagent running in the background", "2 subagents ...". */
export function backgroundLabel(n: number): string {
  return `${n} ${n === 1 ? "subagent" : "subagents"} running in the background`;
}
