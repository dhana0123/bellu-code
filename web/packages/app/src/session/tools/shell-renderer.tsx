import { cn, IsoLoader } from "@bellucode/ui";
import { createEffect, createSignal, on, Show } from "solid-js";
import { useOptionalClient } from "../../events/provider";
import { useLiveAccessor } from "../live-context";
import { createShellColumns } from "../logic/shell-measure";
import { shellOutputFor, shellStatusFor } from "../logic/deltas";
import { createShellOutput, displayOutput } from "../logic/shell-output";
import { useExpansion } from "../logic/expansion";
import { isDenied } from "../logic/tool-display";
import { collapseShellOutput, SHELL_MAX_LINES, shellCharCap, shellCommandLine, shellOutput, stoppedShell } from "../logic/shell-display";
import { Collapsible } from "./collapsible";
import { parseInput } from "./read-renderer";
import { ErrorToggle } from "./inline-row";
import { displayPath, errorView } from "./tool-format";
import type { ToolRendererProps } from "./types";

/**
 * Renderer for `shell` in the standard format: command line (`$ ` once finished, `cd <dir> && ` for a workdir), output
 * stripped of ANSI in `muted-foreground` and collapsed to its tail, click to expand, "Background" badge, stopped-shell
 * notice. The warning token marks a shell awaiting permission. A background shell (metadata `shellID`) polls
 * `/api/shell/{id}/output` while expanded and running, drains once after `shell.exited`, and offers Stop while expanded.
 */
export function ShellRenderer(props: ToolRendererProps) {
  const memory = useExpansion();
  const input = () => parseInput(props.view.input) ?? {};
  const command = () => {
    const c = input().command;
    return typeof c === "string" ? c : "";
  };
  const workdir = () => {
    const w = input().workdir;
    return typeof w === "string" && w !== "" ? displayPath(w) : undefined;
  };
  const status = () => props.view.status;
  const running = () => status() === "running";
  const permission = () => status() === "awaiting_permission";
  const streaming = () => status() === "streaming" || status() === "pending";
  const background = () => status() === "completed" && props.view.metadata?.status === "running";
  const stopped = () => stoppedShell(status(), props.view.error, props.view.metadata ?? {});
  const live = useLiveAccessor();
  const client = useOptionalClient();
  const shellID = () => {
    const id = props.view.metadata?.shellID;
    return background() && typeof id === "string" && id !== "" ? id : undefined;
  };
  // Shell status: a shell.* event wins, then a one-time GET (for cards loaded after the fact), then the metadata.
  const [fetched, setFetched] = createSignal<string | undefined>();
  createEffect(
    on(shellID, (id) => {
      setFetched(undefined);
      if (!id || !client || shellStatusFor(live(), id)) return;
      client.shell.get(id).then(
        (info) => shellID() === id && setFetched(info.status),
        () => shellID() === id && setFetched("gone"),
      );
    }),
  );
  const shellStatus = () => {
    const id = shellID();
    return id ? (shellStatusFor(live(), id) ?? fetched() ?? "running") : undefined;
  };
  const shellRunning = () => background() && (shellID() ? shellStatus() === "running" : true);
  const raw = () => {
    const s = stopped();
    if (s) return s.output;
    if (running()) return shellOutputFor(live() ?? { preparing: [], retry: null, compaction: null, shellOutput: {} }, props.part.id) || (props.view.output ?? "");
    return props.view.output ?? "";
  };
  const key = () => `shell:${props.part.id}`;
  const [expanded, setExpandedSignal] = createSignal(memory?.get(key()) ?? false);
  const setExpanded = (value: boolean) => {
    setExpandedSignal(value);
    memory?.set(key(), value);
  };
  const line = () => shellCommandLine(command(), workdir(), running());
  // Polling (Req 7.1-7.5): a collapsed background card makes no request; a non-background shell has no id.
  const active = () => expanded() || !background();
  const pollID = () => (shellStatus() === "gone" ? undefined : shellID());
  const polled = createShellOutput({
    id: pollID,
    running: shellRunning,
    active,
    fetch: (id, cursor) =>
      client ? client.shell.output(id, { cursor }) : Promise.reject(new Error("no client")),
  }).state;
  const full = () => {
    const shown = { status: streaming() ? "streaming" : status(), background: background(), expanded: expanded() };
    if (!pollID()) return shellOutput({ ...shown, output: raw() });
    // The "[earlier output omitted]" marker goes on after the display cap so the cap never cuts it.
    const text = shellOutput({ ...shown, output: polled().text });
    return text ? displayOutput({ ...polled(), text }) : "";
  };
  const [stopping, setStopping] = createSignal(false);
  const stop = () => {
    const id = shellID();
    if (!id || !client || stopping()) return;
    setStopping(true);
    client.shell.kill(id).then(
      () => setStopping(false),
      () => setStopping(false),
    );
  };
  let content: HTMLDivElement | undefined;
  const columns = createShellColumns(() => content);
  const collapsed = () => collapseShellOutput(line(), full(), SHELL_MAX_LINES, shellCharCap(running(), columns()));
  const expandable = () => background() || collapsed().overflow;
  const shownLine = () => (expanded() ? line() : collapsed().input);
  const shownOutput = () => (expanded() ? full() : collapsed().output);
  const failed = () => status() === "error" && !stopped();
  const color = () => (permission() ? "text-warning" : failed() || stopped() ? "text-danger" : "text-foreground");
  // A stopped shell shows its notice without a click; any other error is clickable and shows through ToolErrorCard.
  const errorState = () => errorView(status(), failed() && !isDenied(props.view.error) ? props.view.error : undefined, false);
  const busy = () => running() || streaming() || permission();
  return (
    <Collapsible
      part="tool"
      status={status()}
      memoryKey={props.part.id}
      open={running() || status() === "error"}
      header={
        <Show
          when={line()}
          fallback={
            <span data-shell-writing class={cn("flex min-w-0 items-center gap-2 font-mono text-xs", permission() ? "text-warning" : "text-muted-foreground")}>
              <Show when={busy()}>
                <IsoLoader size={12} data-shell-spinner class="shrink-0" />
              </Show>
              Writing command…
            </span>
          }
        >
          <Show when={busy()}>
            <IsoLoader size={12} data-shell-spinner class={cn("shrink-0", color())} />
          </Show>
          <span data-shell-command class={cn("min-w-0 flex-1 whitespace-pre-wrap break-words font-mono text-xs", color())}>{shownLine()}</span>
          <Show when={shellRunning()}>
            <span data-shell-background class="shrink-0 rounded-md bg-layer-2 px-1.5 py-0.5 text-xs text-muted-foreground">Background</span>
          </Show>
        </Show>
      }
    >
      <div ref={content} data-shell-content class="space-y-2">
      <Show when={shownOutput() || expandable()}>
        <Show
          when={expandable()}
          fallback={<pre data-shell-output class="whitespace-pre-wrap break-words font-mono text-xs text-muted-foreground">{shownOutput()}</pre>}
        >
          <button
            type="button"
            data-shell-expand
            aria-expanded={expanded()}
            onClick={() => setExpanded(!expanded())}
            class="block w-full rounded-md text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <pre data-shell-output class="whitespace-pre-wrap break-words font-mono text-xs text-muted-foreground">{shownOutput() || (expanded() ? "Click to hide output" : "Click to show output")}</pre>
          </button>
        </Show>
      </Show>
      <Show when={expanded() && shellRunning() && shellID() && client}>
        <button
          type="button"
          data-shell-stop
          disabled={stopping()}
          onClick={stop}
          class="rounded-md border border-border px-2 py-0.5 font-mono text-xs text-danger hover:bg-layer-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
        >
          Stop
        </button>
      </Show>
      <Show when={stopped()}>
        {(s) => <p data-shell-notice role="alert" class="font-mono text-xs text-danger">{s().notice}</p>}
      </Show>
      <Show when={failed() && errorState().clickable}>
        <ErrorToggle view={props.view} partId={props.part.id}>
          <span data-shell-error-toggle class="font-mono text-xs text-danger">Command failed</span>
        </ErrorToggle>
      </Show>
      </div>
    </Collapsible>
  );
}
