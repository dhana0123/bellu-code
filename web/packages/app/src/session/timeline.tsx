import type { Message, Part } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { AlertCircle, ArrowDown, CheckCircle2, ChevronRight, CircleDashed, Copy, GitFork, Loader2, SquareArrowOutUpRight, ThumbsDown, ThumbsUp, Undo2 } from "lucide-solid";
import { compactAge } from "../shell/logic/age";
import { sessionPath } from "../shell/nav";
import { createEffect, createSignal, For, type JSX, Match, on, onCleanup, Show, Switch } from "solid-js";
import {
  compactionText,
  isSynthetic,
  preparingFor,
  retryText,
  syntheticLine,
  type LiveState,
  type PreparingTool,
  type RetryNote,
} from "./logic/deltas";
import { MarkdownView } from "./markdown-view";
import { describePart, type PartView } from "./parts";
import { shouldFollow } from "./view-helpers";

type ToolView = Extract<PartView, { kind: "tool" }>;

/** Disclosure card: the body height animates through a grid-rows transition, the chevron rotates. */
function Collapsible(props: { open?: boolean; header: JSX.Element; aside?: JSX.Element; children: JSX.Element; part: string; status?: string }) {
  const [open, setOpen] = createSignal(props.open ?? false);
  return (
    <div data-part={props.part} data-status={props.status} data-state={open() ? "open" : "closed"} class="rounded-lg border border-hairline bg-layer-1 text-foreground">
      <div class="flex items-center">
        <button
          type="button"
          aria-expanded={open()}
          onClick={() => setOpen(!open())}
          class="flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronRight class={cn("size-4 shrink-0 transition-transform duration-150", open() && "rotate-90")} />
          {props.header}
        </button>
        {props.aside}
      </div>
      <div class={cn("grid transition-[grid-template-rows] duration-150", open() ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
        <div class="min-h-0 overflow-hidden" aria-hidden={!open()}>
          <div class="space-y-2 border-t border-hairline p-3">{props.children}</div>
        </div>
      </div>
    </div>
  );
}

function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return "";
  return ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(1)}s`;
}

function StatusIcon(props: { status: string }) {
  return (
    <Switch fallback={<CircleDashed class="size-4 text-muted-foreground" data-icon="pending" />}>
      <Match when={props.status === "completed"}>
        <CheckCircle2 class="size-4 text-success" data-icon="completed" />
      </Match>
      <Match when={props.status === "error"}>
        <AlertCircle class="size-4 text-danger" data-icon="error" />
      </Match>
      <Match when={props.status === "running"}>
        <Loader2 class="size-4 animate-spin text-muted-foreground" data-icon="running" />
      </Match>
    </Switch>
  );
}

function ToolCard(props: { view: ToolView; part: Part }) {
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
      aside={
        <Show when={props.view.childSession}>
          {(id) => (
            <a
              href={sessionPath(id())}
              data-child-session={id()}
              class="me-2 inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              Open session <SquareArrowOutUpRight size={12} />
            </a>
          )}
        </Show>
      }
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

/** A tool call whose input is still streaming: the tool name and the arguments so far. */
function PreparingRow(props: { tool: PreparingTool }) {
  return (
    <div data-part="tool" data-status="preparing" data-preparing={props.tool.partId} class="rounded-lg border border-hairline bg-layer-1 text-foreground">
      <div class="flex items-center gap-2 px-3 py-2 text-[13px]">
        <Loader2 class="size-4 shrink-0 animate-spin text-muted-foreground" data-icon="preparing" />
        <span class="font-mono text-xs">{props.tool.tool}</span>
        <span class="text-xs text-muted-foreground" data-tool-status>preparing</span>
      </div>
      <Show when={props.tool.input}>
        <pre data-tool-input class="mx-3 mb-3 max-h-40 overflow-auto rounded bg-layer-2 p-2 font-mono text-xs">{props.tool.input}</pre>
      </Show>
    </div>
  );
}

/** Small muted status line of the timeline (synthetic messages, retries, compaction). */
function Note(props: { kind: string; tone?: "danger"; title?: string; children: JSX.Element }) {
  return (
    <p
      role="status"
      data-note={props.kind}
      title={props.title}
      class={cn("w-full truncate text-[12px] leading-4", props.tone === "danger" ? "text-danger" : "text-fg-faint")}
    >
      {props.children}
    </p>
  );
}

/** The retry wait, counting down each second. */
function RetryNoteLine(props: { note: RetryNote }) {
  const [now, setNow] = createSignal(Date.now());
  const timer = setInterval(() => setNow(Date.now()), 1000);
  onCleanup(() => clearInterval(timer));
  return (
    <Note kind="retry" title={props.note.error || undefined}>
      <span class="inline-flex items-center gap-1.5">
        <Loader2 size={12} class="shrink-0 animate-spin" />
        {retryText(props.note, now())}
      </span>
    </Note>
  );
}

function PartBlock(props: { part: Part }) {
  const view = () => describePart(props.part);
  return (
    <Switch>
      <Match when={view().kind === "text" && view()}>{(v) => <MarkdownView text={(v() as Extract<PartView, { kind: "text" }>).text} />}</Match>
      <Match when={view().kind === "reasoning" && view()}>
        {(v) => (
          <Collapsible part="reasoning" header={<span class="text-xs text-muted-foreground">Reasoning</span>}>
            <MarkdownView text={(v() as Extract<PartView, { kind: "reasoning" }>).text} class="text-muted-foreground" />
          </Collapsible>
        )}
      </Match>
      <Match when={view().kind === "tool" && view()}>{(v) => <ToolCard view={v() as ToolView} part={props.part} />}</Match>
      <Match when={view().kind === "attachment" && view()}>
        {(v) => <p data-part="attachment" class="text-sm text-muted-foreground">Attachment: {(v() as Extract<PartView, { kind: "attachment" }>).name}</p>}
      </Match>
      <Match when={view().kind === "compaction" && view()}>
        {(v) => (
          <Collapsible part="compaction" header={<span class="text-xs text-muted-foreground">Conversation compacted</span>}>
            <MarkdownView text={(v() as Extract<PartView, { kind: "compaction" }>).summary} />
          </Collapsible>
        )}
      </Match>
      <Match when={view().kind === "finish" && view()}>
        {(v) => <small data-part="finish" class="text-xs text-muted-foreground">Finished: {(v() as Extract<PartView, { kind: "finish" }>).reason}</small>}
      </Match>
    </Switch>
  );
}

function workedFor(message: Message): string {
  if (!message.time_completed) return "";
  const sec = Math.max(0, Math.round((message.time_completed - message.time_created) / 1000));
  return sec < 60 ? `Worked for ${sec}s` : `Worked for ${Math.floor(sec / 60)}m ${sec % 60}s`;
}

const ACTION =
  "inline-flex size-6 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

/** Row under an assistant message: feedback, copy, fork, undo and the age. View only. */
function MessageActions(props: { message: Message; onUndo?: () => void; undoDisabled?: boolean }) {
  return (
    <div data-message-actions class="flex items-center gap-0.5 text-[12px] leading-4 text-fg-faint">
      <button type="button" aria-label="Good response" class={ACTION}><ThumbsUp size={13} /></button>
      <button type="button" aria-label="Bad response" class={ACTION}><ThumbsDown size={13} /></button>
      <button type="button" aria-label="Copy" class={ACTION}><Copy size={13} /></button>
      <button type="button" aria-label="Fork from here" class={ACTION}><GitFork size={13} /></button>
      <button
        type="button"
        aria-label="Undo to here"
        title="Undo this turn and its file changes"
        disabled={!props.onUndo || props.undoDisabled}
        onClick={() => props.onUndo?.()}
        class={cn(ACTION, "disabled:pointer-events-none disabled:opacity-50")}
      >
        <Undo2 size={13} />
      </button>
      <span class="ms-1.5">{compactAge(props.message.time_completed ?? props.message.time_created, Date.now())} ago</span>
    </div>
  );
}

/** One session's messages in `seq` order, each with its parts in `ordinal` order. */
export function Timeline(props: {
  messages: readonly Message[];
  parts: Record<string, Part[]>;
  /** When set, the screen shows its own jump button; the timeline reports whether it follows the end. */
  onFollowingChange?: (following: boolean) => void;
  /** Receives a function that scrolls to the latest message. */
  jumpRef?: (jump: () => void) => void;
  /** Undo on an assistant reply: reverts the session to the turn that produced it. */
  onUndo?: (message: Message) => void;
  /** Disables Undo, for example while a turn runs. */
  undoDisabled?: boolean;
  /** Transient state from live events: preparing tool calls, retry and compaction notes. */
  live?: LiveState;
}) {
  const known = () => new Set(props.messages.map((m) => m.id));
  // Preparing calls of a message the timeline does not hold yet go at the end.
  const orphans = () => (props.live?.preparing ?? []).filter((p) => !known().has(p.messageId));
  let scroller: HTMLDivElement | undefined;
  const [following, setFollowingSignal] = createSignal(true);
  const setFollowing = (value: boolean) => {
    setFollowingSignal(value);
    props.onFollowingChange?.(value);
  };
  const toBottom = () => scroller?.scrollTo?.({ top: scroller.scrollHeight });
  props.jumpRef?.(() => {
    setFollowing(true);
    toBottom();
  });
  const onScroll = () => scroller && setFollowing(shouldFollow(scroller));
  createEffect(
    on(
      () => [
        props.messages.length,
        props.messages.map((m) => props.parts[m.id]?.length ?? 0).join(","),
        props.live?.preparing.length ?? 0,
        props.live?.retry,
        props.live?.compaction,
      ],
      () => {
        if (following()) queueMicrotask(toBottom);
      },
    ),
  );
  return (
    <div class="relative min-h-0 flex-1">
      <div ref={scroller} onScroll={onScroll} data-timeline class="h-full overflow-y-auto">
        <div class="flex flex-col gap-6 py-4">
          <For each={props.messages}>
            {(message) => {
              const user = () => message.role === "user";
              if (isSynthetic(message)) {
                return (
                  <article data-message-id={message.id} data-role="user" data-synthetic class="flex flex-col">
                    <Note kind="synthetic" title={syntheticLine(props.parts[message.id])}>
                      {syntheticLine(props.parts[message.id])}
                    </Note>
                  </article>
                );
              }
              return (
                <article data-message-id={message.id} data-role={message.role} class={cn("flex flex-col gap-2", user() ? "items-end" : "items-start")}>
                  <span data-author class="sr-only">{user() ? "You" : message.agent || "Assistant"}</span>
                  <Show when={!user() && workedFor(message)}>
                    <p class="text-[13px] leading-5 text-muted-foreground">{workedFor(message)}</p>
                  </Show>
                  <Show when={message.outcome && message.outcome !== "completed"}>
                    <small data-outcome class="text-[12px] text-muted-foreground">{message.outcome === "interrupted" || message.outcome === "aborted" ? "Stopped" : message.outcome}</small>
                  </Show>
                  <div
                    class={cn(
                      "flex flex-col gap-3 text-[13px] leading-6",
                      user() ? "max-w-[80%] rounded-2xl bg-layer-2 px-3.5 py-2 text-foreground" : "w-full text-foreground",
                    )}
                  >
                    <For each={props.parts[message.id] ?? []}>{(part) => <PartBlock part={part} />}</For>
                    <For each={preparingFor(props.live?.preparing ?? [], message.id, props.parts[message.id])}>
                      {(tool) => <PreparingRow tool={tool} />}
                    </For>
                  </div>
                  <Show when={message.error}>
                    <p role="alert" data-message-error class="text-[13px] text-danger">This message ended with an error.</p>
                  </Show>
                  <Show when={!user() && message.time_completed}>
                    <MessageActions
                      message={message}
                      onUndo={props.onUndo ? () => props.onUndo?.(message) : undefined}
                      undoDisabled={props.undoDisabled}
                    />
                  </Show>
                </article>
              );
            }}
          </For>
          <Show when={orphans().length > 0}>
            <div class="flex w-full flex-col gap-3">
              <For each={orphans()}>{(tool) => <PreparingRow tool={tool} />}</For>
            </div>
          </Show>
          <Show when={props.live?.compaction}>
            {(note) => (
              <Note kind="compaction" tone={note().status === "failed" ? "danger" : undefined}>
                {compactionText(note())}
              </Note>
            )}
          </Show>
          <Show when={props.live?.retry}>{(note) => <RetryNoteLine note={note()} />}</Show>
        </div>
      </div>
      <Show when={!following() && !props.onFollowingChange}>
        <button
          type="button"
          aria-label="Jump to latest"
          onClick={() => {
            setFollowing(true);
            toBottom();
          }}
          class="absolute bottom-2 left-1/2 inline-flex size-7 -translate-x-1/2 items-center justify-center rounded-full border border-hairline bg-background text-icon-muted shadow-float transition-colors duration-120 hover:text-foreground"
        >
          <ArrowDown size={14} />
        </button>
      </Show>
    </div>
  );
}
