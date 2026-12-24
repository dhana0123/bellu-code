import type { Part } from "@bellucode/client";
import { Match, Show, Switch } from "solid-js";
import { Dynamic } from "solid-js/web";
import { toolDisplay } from "../logic/tool-display";
import { BlockErrorRow, InlineToolRow } from "./inline-row";
import { GenericRenderer } from "./generic-renderer";
import { rendererFor } from "./registry";
import { headerFor } from "./tool-format";
import type { ToolView } from "./types";
/**
 * One tool call. A failed call shows a one-line row in `danger` (a block header for edit and patch) and no per-tool
 * renderer, so nothing reads as applied. The error text appears below the row after a click, as in OpenCode, and the
 * open state lives in the expansion memory under `err:<part id>`. A denied call shows the row struck through with no
 * error text. The shell card, the subagent row and the generic renderer handle their own failures.
 */
export function ToolCall(props: { view: ToolView; part: Part }) {
  const failed = () => props.view.status === "error";
  const kind = () => toolDisplay(props.view.tool);
  const ownsError = () => kind() === "shell" || kind() === "subagent" || rendererFor(props.view.tool) === GenericRenderer;
  const blockHeader = () => (kind() === "edit" || kind() === "patch" ? headerFor(props.view) : undefined);
  return (
    <Switch fallback={<Dynamic component={rendererFor(props.view.tool)} part={props.part} view={props.view} sessionId={props.part.session_id} />}>
      <Match when={failed() && !ownsError()}>
        <Show when={blockHeader()} fallback={<InlineToolRow view={props.view} partId={props.part.id} />}>
          {(text) => <BlockErrorRow view={props.view} partId={props.part.id} text={text()} />}
        </Show>
      </Match>
    </Switch>
  );
}
