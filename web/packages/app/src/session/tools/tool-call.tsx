import type { Part } from "@bellucode/client";
import { Show } from "solid-js";
import { Dynamic } from "solid-js/web";
import { rendererFor } from "./registry";
import { ToolErrorCard } from "./tool-error-card";
import type { ToolView } from "./types";
/** One tool call: failed parts always show the error card (never the per-tool renderer, so nothing reads as applied). */
export function ToolCall(props: { view: ToolView; part: Part }) {
  return (
    <Show when={props.view.status === "error"} fallback={<Dynamic component={rendererFor(props.view.tool)} part={props.part} view={props.view} sessionId={props.part.session_id} />}>
      <ToolErrorCard view={props.view} />
    </Show>
  );
}
