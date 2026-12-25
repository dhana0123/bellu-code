import type { Part } from "@bellucode/client";
import type { PreparingTool } from "./deltas";
/*
 * A tool call whose input is still streaming is shown as a pending tool part with the id of
 * the part that will replace it. The row keeps its key when the real part arrives, so the
 * component instance persists.
 *
 * The data shape is the one `describePart` reads for tool parts: top-level `tool`, `status`
 * and `input` (not nested under `state`). "pending" is the status `ToolCall` and the
 * collapsible header already treat as not yet running.
 */
/** The pending tool part for a preparing call; `input` is the raw argument text streamed so far. */
export function preparingPart(tool: PreparingTool, sessionId: string, ordinal: number): Part {
  return {
    id: tool.partId,
    call_id: tool.callId,
    message_id: tool.messageId,
    session_id: sessionId,
    ordinal,
    type: "tool",
    time_created: 0,
    time_updated: 0,
    data: { tool: tool.tool, status: "pending", input: tool.input },
  };
}
/**
 * `parts` followed by a pending part for each preparing call whose part id is not in `parts`.
 * Once the real part exists it wins, so a call that ended without a part simply drops out
 * when it leaves `preparing`. Returns `parts` itself (as a copy) in the same order otherwise.
 */
export function withPreparing(parts: readonly Part[], preparing: readonly PreparingTool[], sessionId: string): Part[] {
  const known = new Set(parts.map((p) => p.id));
  const out = [...parts];
  let ordinal = parts.reduce((max, p) => Math.max(max, p.ordinal), -1);
  for (const tool of preparing) {
    if (known.has(tool.partId)) continue;
    known.add(tool.partId);
    out.push(preparingPart(tool, sessionId, ++ordinal));
  }
  return out;
}
