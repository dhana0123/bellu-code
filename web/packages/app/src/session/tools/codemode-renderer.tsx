import { Show } from "solid-js";
import { CodeBlock } from "../markdown/code-block";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";

/** Renderer for `codemode`: the program source as plain text, then the result and console output. */
export function CodemodeRenderer(props: ToolRendererProps) {
  const code = () => {
    const c = parseInput(props.view.input)?.code;
    return typeof c === "string" ? c : "";
  };
  return (
    <Show when={code()} fallback={<GenericRenderer {...props} />}>
      <Collapsible
        part="tool"
        status={props.view.status}
        open={props.view.status === "error"}
        header={
          <>
            <StatusIcon status={props.view.status} />
            <span class="font-mono text-xs">codemode</span>
          </>
        }
      >
        <div data-codemode-source>
          <CodeBlock code={code()} lang="javascript" />
        </div>
        <Show when={props.view.output}>
          <pre data-codemode-output data-tool-output class="overflow-x-auto rounded-md bg-layer-2 p-2 font-mono text-xs">{props.view.output}</pre>
        </Show>
        <Show when={props.view.error}>
          <pre data-tool-error role="alert" class="overflow-x-auto rounded-md bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
        </Show>
      </Collapsible>
    </Show>
  );
}
