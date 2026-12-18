import { Show } from "solid-js";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";
/** Renderer for `worktree` and `schedule`: the action from the input and a one-line result summary. */
export function ActionResultRenderer(props: ToolRendererProps) {
  const action = () => {
    const v = parseInput(props.view.input)?.action;
    return typeof v === "string" ? v : "";
  };
  const output = () => (props.view.output ?? "").trim();
  const summary = () => output().split("\n")[0] ?? "";
  return (
    <Show when={action()} fallback={<GenericRenderer {...props} />}>
      <Collapsible
        part="tool"
        status={props.view.status}
        open={props.view.status === "error"}
        header={
          <>
            <StatusIcon status={props.view.status} />
            <span class="font-mono text-xs">{props.view.tool}</span>
            <span class="shrink-0 font-mono text-xs text-muted-foreground" data-action>{action()}</span>
            <Show when={summary()}>
              <span class="min-w-0 truncate text-xs text-muted-foreground" data-action-summary>{summary()}</span>
            </Show>
          </>
        }
      >
        <Show when={output()}>
          <pre data-tool-output class="overflow-x-auto whitespace-pre-wrap break-words rounded-md bg-layer-2 p-2 font-mono text-xs">{output()}</pre>
        </Show>
        <Show when={props.view.error}>
          <pre data-tool-error role="alert" class="overflow-x-auto rounded-md bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
        </Show>
      </Collapsible>
    </Show>
  );
}
