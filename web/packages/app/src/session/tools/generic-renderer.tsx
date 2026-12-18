import type { JSX } from "solid-js";
import { Show } from "solid-js";
import { formatDuration } from "../logic/duration";
import { Collapsible, StatusIcon } from "./collapsible";
import type { ToolRendererProps } from "./types";

/** Fallback renderer: tool name, status, duration, input and output as text. */
export function GenericRenderer(props: ToolRendererProps & { aside?: JSX.Element }) {
  const duration = () => (props.view.status === "completed" || props.view.status === "error" ? formatDuration(props.part.time_updated - props.part.time_created) : "");
  return (
    <Collapsible
      part="tool"
      status={props.view.status}
      open={props.view.status === "error"}
      header={
        <>
          <StatusIcon status={props.view.status} />
          <span class="font-mono text-xs">{props.view.tool}</span>
          <span class="text-xs text-muted-foreground" data-tool-status>{props.view.status}</span>
          <Show when={duration()}>
            <span class="ml-auto text-xs text-muted-foreground" data-tool-duration>{duration()}</span>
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
      <Show when={props.view.error}>
        <pre data-tool-error role="alert" class="overflow-x-auto rounded bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
      </Show>
    </Collapsible>
  );
}
