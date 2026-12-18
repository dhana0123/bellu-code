import { AlertCircle } from "lucide-solid";
import { Show } from "solid-js";
import { describeToolError } from "../logic/tool-error";
import type { ToolView } from "./types";
/** Card for a failed tool call: always expanded, with the rule-based title, the message and an optional retry hint. */
export function ToolErrorCard(props: { view: ToolView }) {
  const info = () => describeToolError({ tool: props.view.tool, error: props.view.error, output: props.view.output, metadata: props.view.metadata });
  return (
    <div data-part="tool-error" data-status="error" data-tool={props.view.tool} class="rounded-lg border border-danger/40 bg-danger/10 p-3 text-foreground">
      <div class="flex items-center gap-2">
        <AlertCircle aria-hidden="true" class="size-4 shrink-0 text-danger" />
        <span data-error-title class="text-[13px] font-medium text-danger">{info().title}</span>
        <span data-error-tool class="ml-auto font-mono text-xs text-muted-foreground">{props.view.tool}</span>
      </div>
      <Show when={info().message}>
        <pre role="alert" data-error-message class="mt-2 overflow-x-auto whitespace-pre-wrap font-mono text-xs text-danger">{info().message}</pre>
      </Show>
      <Show when={info().hint}>
        <p data-error-hint class="mt-2 text-xs text-muted-foreground">{info().hint}</p>
      </Show>
    </div>
  );
}
