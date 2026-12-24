import type { JSX } from "solid-js";
import { Show } from "solid-js";
import { formatDuration } from "../logic/duration";
import { Collapsible } from "./collapsible";
import { InlineLine, InlineToolRow } from "./inline-row";
import type { ToolRendererProps } from "./types";

/** Fallback renderer: tool name, status, duration, input and output as text. */
export function GenericRenderer(props: ToolRendererProps & { aside?: JSX.Element }) {
  const duration = () => (props.view.status === "completed" || props.view.status === "error" ? formatDuration(props.part.time_updated - props.part.time_created) : "");
  return (
    <Show
      when={props.view.status !== "error"}
      fallback={<InlineToolRow view={props.view} partId={props.part.id} />}
    >
    <Collapsible
      part="tool"
      status={props.view.status}
      header={
        <>
          <InlineLine view={props.view} />
          <Show when={duration()}>
            <span class="ml-auto shrink-0 text-xs text-muted-foreground" data-tool-duration>{duration()}</span>
          </Show>
        </>
      }
      aside={props.aside}
    >
      <Show when={props.view.input}>
        <pre data-tool-input class="overflow-x-auto rounded bg-layer-2 p-2 font-mono text-xs">{props.view.input}</pre>
      </Show>
      <Show when={props.view.output}>
        <pre data-tool-output class="overflow-x-auto rounded bg-layer-2 p-2 font-mono text-xs">{props.view.output}</pre>
      </Show>
    </Collapsible>
    </Show>
  );
}
