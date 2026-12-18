import { createSignal, Show } from "solid-js";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";
export const OUTPUT_CAP = 4000;
/** Renderer for `webfetch` (URL) and `websearch` (query); output is capped with an expand control. */
export function FetchRenderer(props: ToolRendererProps) {
  const field = () => (props.view.tool === "websearch" ? "query" : "url");
  const target = () => {
    const v = parseInput(props.view.input)?.[field()];
    return typeof v === "string" ? v : "";
  };
  const [expanded, setExpanded] = createSignal(false);
  const output = () => props.view.output ?? "";
  const capped = () => output().length > OUTPUT_CAP;
  const shown = () => (expanded() || !capped() ? output() : output().slice(0, OUTPUT_CAP));
  return (
    <Show when={target()} fallback={<GenericRenderer {...props} />}>
      <Collapsible
        part="tool"
        status={props.view.status}
        open={props.view.status === "error"}
        header={
          <>
            <StatusIcon status={props.view.status} />
            <span class="font-mono text-xs">{props.view.tool}</span>
            <span class="min-w-0 truncate font-mono text-xs text-muted-foreground" data-fetch-target>{target()}</span>
          </>
        }
      >
        <Show when={output()}>
          <pre data-tool-output class="overflow-x-auto whitespace-pre-wrap break-words rounded-md bg-layer-2 p-2 font-mono text-xs">{shown()}</pre>
          <Show when={capped()}>
            <button
              type="button"
              data-fetch-expand
              aria-expanded={expanded()}
              onClick={() => setExpanded(!expanded())}
              class="rounded-md text-xs text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {expanded() ? "Show less" : `Show all (${output().length - OUTPUT_CAP} more characters)`}
            </button>
          </Show>
        </Show>
        <Show when={props.view.error}>
          <pre data-tool-error role="alert" class="overflow-x-auto rounded-md bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
        </Show>
      </Collapsible>
    </Show>
  );
}
