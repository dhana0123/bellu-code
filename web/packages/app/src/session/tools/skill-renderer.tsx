import { Show } from "solid-js";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";
/** Renderer for `skill`: the loaded skill name, with the returned instructions in the body. */
export function SkillRenderer(props: ToolRendererProps) {
  const name = () => {
    const v = parseInput(props.view.input)?.name;
    return typeof v === "string" ? v : "";
  };
  return (
    <Show when={name()} fallback={<GenericRenderer {...props} />}>
      <Collapsible
        part="tool"
        status={props.view.status}
        open={props.view.status === "error"}
        header={
          <>
            <StatusIcon status={props.view.status} />
            <span class="font-mono text-xs">skill</span>
            <span class="min-w-0 truncate font-mono text-xs text-muted-foreground" data-skill-name>{name()}</span>
          </>
        }
      >
        <Show when={props.view.output}>
          <pre data-tool-output class="max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-md bg-layer-2 p-2 font-mono text-xs">{props.view.output}</pre>
        </Show>
        <Show when={props.view.error}>
          <pre data-tool-error role="alert" class="overflow-x-auto rounded-md bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
        </Show>
      </Collapsible>
    </Show>
  );
}
