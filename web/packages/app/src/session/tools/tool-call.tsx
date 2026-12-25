import type { Part } from "@bellucode/client";
import { IsoLoader } from "@bellucode/ui";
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
 * renderer, so nothing reads as applied. The error text appears below the row after a click, and the
 * open state lives in the expansion memory under `err:<part id>`. A denied call shows the row struck through with no
 * error text. The shell card, the subagent row and the generic renderer handle their own failures.
 */
export function ToolCall(props: { view: ToolView; part: Part }) {
  const failed = () => props.view.status === "error";
  const kind = () => toolDisplay(props.view.tool);
  const ownsError = () => kind() === "shell" || kind() === "subagent" || rendererFor(props.view.tool) === GenericRenderer;
  const blockHeader = () => (kind() === "edit" || kind() === "patch" ? headerFor(props.view) : undefined);
  const pending = () => props.view.status === "pending";
  // The wrapper persists while the call moves from pending to running to done, so the row keeps its DOM element.
  return (
    <div data-tool-call class="contents" data-status={pending() ? "pending" : undefined} data-preparing={pending() ? props.part.id : undefined}>
      <Show when={!pending()} fallback={<PendingCall view={props.view} />}>
        <Switch fallback={<Dynamic component={rendererFor(props.view.tool)} part={props.part} view={props.view} sessionId={props.part.session_id} />}>
          <Match when={failed() && !ownsError()}>
            <Show when={blockHeader()} fallback={<InlineToolRow view={props.view} partId={props.part.id} />}>
              {(text) => <BlockErrorRow view={props.view} partId={props.part.id} text={text()} />}
            </Show>
          </Match>
        </Switch>
      </Show>
    </div>
  );
}
/** A call whose input is still streaming: the tool name, a preparing status, and the arguments so far. */
function PendingCall(props: { view: ToolView }) {
  return (
    <div data-part="tool" class="rounded-lg border border-hairline bg-layer-1 text-foreground">
      <div class="flex items-center gap-2 px-3 py-2 text-[13px]">
        <IsoLoader size={16} class="text-muted-foreground" data-icon="preparing" />
        <span class="font-mono text-xs">{props.view.tool}</span>
        <span class="text-xs text-muted-foreground" data-tool-status>preparing</span>
      </div>
      <Show when={props.view.input}>
        <pre data-tool-input class="mx-3 mb-3 max-h-40 overflow-auto rounded bg-layer-2 p-2 font-mono text-xs">{props.view.input}</pre>
      </Show>
    </div>
  );
}
