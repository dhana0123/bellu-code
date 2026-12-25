import type { Message, Part } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { ArrowDown, Check, Copy, GitFork, Loader2, Quote, ThumbsDown, ThumbsUp, Undo2 } from "lucide-solid";
import { compactAge } from "../shell/logic/age";
import { createEffect, createMemo, createSignal, For, on, onCleanup, onMount, Show, Switch, Match } from "solid-js";
import {
  compactionText,
  isSynthetic,
  retryText,
  syntheticLine,
  type LiveState,
  type RetryNote,
} from "./logic/deltas";
import { copyMarkdown } from "./parts";
import type { SessionFeedback } from "./feedback";
import { LiveContext } from "./live-context";
import { useCopy } from "./use-copy";
import { ToolGroup } from "./tools/tool-group";
import { ActivityRow } from "./tools/activity-row";
import { rowKey, toRows, turnRows, turnsOf, type Row, type RowContext, type Turn } from "./logic/rows";
import { withPreparing } from "./logic/preparing-part";
import { createRowKeeper } from "./logic/row-keeper";
import { timelineSettings } from "./logic/timeline-settings";
import { createExpansionMemory, ExpansionContext } from "./logic/expansion";
import { LinkTargets, Note, PartRow } from "./part-row";
import { windowedTurns, windowToReveal, WINDOW_SIZE } from "./logic/render-window";
import { createHeightCache, visibleTurns, type TurnLayout } from "./logic/turn-window";
import { QuotePopover, selectedTextWithin } from "./quote-popover";
import { FollowContext } from "./follow-context";
import { BodyQueueContext, createBodyQueue } from "./tools/body-queue";
import { createFollow } from "./use-follow";
import { fileLinkTargets } from "./logic/links";
import { dateLabel, separatorBefore } from "./logic/separators";
import { useDock } from "../shell/right-dock";
import { sessionPath } from "../shell/nav";
import { useNavigate } from "@solidjs/router";
import { agentLabel } from "../composer/agent-icon";
import { ChangedFilesRow } from "./changed-files-row";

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

/** Measured turn heights, kept per session for as long as the app runs so a revisited session starts with its spacers. */
export const turnHeights = createHeightCache();
/** Vertical gap between turns in the content column (gap-6). */
const TURN_GAP = 24;
/** Turns farther than this many viewport heights from the viewport become spacers. */
const OVERSCAN_VIEWPORTS = 1.5;

const sameSet = (a: ReadonlySet<string>, b: ReadonlySet<string>) => a.size === b.size && [...a].every((k) => b.has(k));

const arrayEqual = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((v, i) => v === b[i]);

/** A message's rows. Rows are keyed by their first part id so a row keeps its state (open groups, thoughts) while parts update. */
export function PartRows(props: { rows: Row[]; streaming?: boolean }) {
  const keeper = createRowKeeper();
  const kept = createMemo(() => keeper.keep(props.rows));
  const keys = createMemo(() => kept().keys, [], { equals: arrayEqual });
  return <For each={keys()}>{(key) => <KeyedRow rowKey={key} kept={kept} streaming={props.streaming} />}</For>;
}

/** One row, looked up by its kept key on every change so its kind and parts stay current. */
function KeyedRow(props: { rowKey: string; kept: () => { rows: Row[]; keys: string[] }; streaming?: boolean }) {
  const row = createMemo(() => {
    const { rows, keys } = props.kept();
    const index = keys.indexOf(props.rowKey);
    return index < 0 ? undefined : rows[index];
  });
  const exploration = createMemo(() => {
    const r = row();
    return r?.kind === "exploration" ? r : undefined;
  });
  const activity = createMemo(() => {
    const r = row();
    return r?.kind === "activity" ? r : undefined;
  });
  const leaf = createMemo(() => {
    const r = row();
    return r && r.kind !== "exploration" && r.kind !== "activity" ? r : undefined;
  });
  return (
    <Switch>
      <Match when={exploration()}>
        {(r) => <ToolGroup parts={r().parts} pinned={r().pinned} streaming={props.streaming} />}
      </Match>
      <Match when={activity()}>
        {(r) => {
          // Built once per activity row so the nested rows keep one keeper (and their elements) while the row updates.
          const nested = <PartRows rows={r().children} streaming={props.streaming} />;
          return <ActivityRow row={r()} streaming={props.streaming} renderRows={() => nested} />;
        }}
      </Match>
      <Match when={leaf()}>{(r) => <PartRow part={r().part} streaming={props.streaming} />}</Match>
    </Switch>
  );
}
function workedFor(message: Message, since: Message = message): string {
  if (!message.time_completed) return "";
  const sec = Math.max(0, Math.round((message.time_completed - since.time_created) / 1000));
  return sec < 60 ? `Worked for ${sec}s` : `Worked for ${Math.floor(sec / 60)}m ${sec % 60}s`;
}

const ACTION =
  "inline-flex size-6 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

/** Row under an assistant message: feedback, copy, fork, undo and the age. View only. */
function MessageActions(props: {
  message: Message;
  parts?: Part[];
  onUndo?: () => void;
  undoDisabled?: boolean;
  onFork?: () => void;
  forking?: boolean;
  feedback?: SessionFeedback;
  onQuote?: (text: string) => void;
}) {
  const clip = useCopy();
  // Quotes the selection inside this message, or the whole message when nothing is selected there.
  const quote = (e: MouseEvent) => {
    const article = (e.currentTarget as HTMLElement).closest("article");
    const text = (selectedTextWithin(article) || copyMarkdown(props.parts ?? [])).trim();
    if (text) props.onQuote?.(text);
  };
  return (
    <div data-message-actions class="flex items-center gap-0.5 text-[12px] leading-4 text-fg-faint">
      <button
        type="button"
        aria-label="Good response"
        aria-pressed={props.feedback?.value(props.message.id) === "good"}
        disabled={!props.feedback}
        onClick={() => void (props.feedback?.value(props.message.id) === "good" ? props.feedback.clear(props.message.id) : props.feedback?.set(props.message.id, "good"))}
        class={cn(ACTION, "aria-pressed:text-foreground disabled:pointer-events-none disabled:opacity-50")}
      >
        <ThumbsUp size={13} />
      </button>
      <button
        type="button"
        aria-label="Bad response"
        aria-pressed={props.feedback?.value(props.message.id) === "bad"}
        disabled={!props.feedback}
        onClick={() => void (props.feedback?.value(props.message.id) === "bad" ? props.feedback.clear(props.message.id) : props.feedback?.set(props.message.id, "bad"))}
        class={cn(ACTION, "aria-pressed:text-foreground disabled:pointer-events-none disabled:opacity-50")}
      >
        <ThumbsDown size={13} />
      </button>
      <button
        type="button"
        aria-label="Copy"
        title={clip.state() === "failed" ? "Copy failed" : "Copy"}
        data-copy-state={clip.state()}
        class={ACTION}
        onClick={() => void clip.copy(copyMarkdown(props.parts ?? []))}
      >
        {clip.state() === "copied" ? <Check size={13} /> : <Copy size={13} />}
      </button>
      <span role="status" aria-live="polite" class={clip.state() === "idle" ? "sr-only" : "ms-1 text-[12px]"}>{clip.message()}</span>
      <button
        type="button"
        aria-label="Quote"
        title="Quote in composer"
        disabled={!props.onQuote}
        onMouseDown={(e) => e.preventDefault()}
        onClick={quote}
        class={cn(ACTION, "disabled:pointer-events-none disabled:opacity-50")}
      >
        <Quote size={13} />
      </button>
      <button
        type="button"
        aria-label="Fork from here"
        title="Fork from here"
        aria-busy={props.forking ? "true" : undefined}
        disabled={!props.onFork || props.forking}
        onClick={() => props.onFork?.()}
        class={cn(ACTION, "disabled:pointer-events-none disabled:opacity-50")}
      >
        {props.forking ? <Loader2 size={13} class="animate-spin" /> : <GitFork size={13} />}
      </button>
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
  /** Receives a function that mounts the turn of a message (growing the render window) and reports whether it is mounted. */
  revealRef?: (reveal: (messageId: string) => boolean) => void;
  /** Stops the follow-the-end behaviour (for example while search is open). */
  pauseFollow?: boolean;
  /** Undo on an assistant reply: reverts the session to the turn that produced it. */
  onUndo?: (message: Message) => void;
  /** Disables Undo, for example while a turn runs. */
  undoDisabled?: boolean;
  /** Fork on an assistant reply: the screen forks the session at this message. */
  onFork?: (message: Message) => void;
  /** True while a fork request is pending; the Fork button is busy and disabled. */
  forking?: boolean;
  /** Thumbs feedback state for the session's assistant messages. */
  feedback?: SessionFeedback;
  /** Quote action and selection popover: adds the text to the composer. */
  onQuote?: (text: string) => void;
  /** Transient state from live events: preparing tool calls, retry and compaction notes. */
  live?: LiveState;
  /**
   * Classes of the content column. The scroll area itself fills its container, so a screen can make the timeline
   * full width (scrollbar at the pane edge) and centre the messages with this.
   */
  contentClass?: string;
  /**
   * Call ids of tool parts with an open permission request or open question. Such parts show as their own row even
   * when their category is hidden or grouped (Req 10.11).
   */
  openCallIds?: ReadonlySet<string>;
  /** True while a turn runs; the last assistant turn gets no changed-files row until it ends (Req 12.4). */
  busy?: boolean;
}) {
  const known = () => new Set(props.messages.map((m) => m.id));
  // Preparing calls of a message the timeline does not hold yet go at the end.
  const orphans = () => (props.live?.preparing ?? []).filter((p) => !known().has(p.messageId));
  const linkTargets = createMemo(() => fileLinkTargets([...props.messages], props.parts));
  const rowOptions = () => {
    const { grouping, verbosity } = timelineSettings();
    return { grouping, verbosity };
  };
  const noOpenCalls: ReadonlySet<string> = new Set();
  // Preparing calls stay visible rows of their own, so their streamed input shows while they prepare.
  const rowContext = (): RowContext => ({
    openCallIds: props.openCallIds ?? noOpenCalls,
    ownRowIds: new Set((props.live?.preparing ?? []).map((t) => t.partId)),
  });
  const orphanRows = createMemo(() => {
    const first = props.messages[0]?.session_id ?? "";
    return toRows(withPreparing([], orphans(), first), rowOptions(), rowContext());
  });
  // Open/closed choices the user made for rows of this session view (Req 10.14); a new session starts fresh.
  const expansion = createExpansionMemory();
  // One queue per Timeline; only used where animation frames exist, otherwise bodies mount immediately.
  const bodyQueue = typeof requestAnimationFrame === "function" ? createBodyQueue() : undefined;
  createEffect(on(() => props.messages[0]?.session_id, () => expansion.clear(), { defer: true }));
  const dock = useDock();
  let navigate: ((to: string) => void) | undefined;
  try {
    navigate = useNavigate();
  } catch {
    navigate = undefined; // no router context (tests)
  }
  const activate = (e: Event) => {
    const el = (e.target as HTMLElement | null)?.closest?.("[data-file-path],[data-session-id]") as HTMLElement | null;
    if (!el) return;
    const path = el.getAttribute("data-file-path");
    const sid = el.getAttribute("data-session-id");
    if (path) {
      const line = el.getAttribute("data-line");
      dock?.openFile(path, line ? Number(line) : undefined);
    } else if (sid) navigate?.(sessionPath(sid));
    else return;
    e.preventDefault();
  };
  const onLinkKey = (e: KeyboardEvent) => {
    if (e.key === "Enter" || e.key === " ") activate(e);
  };
  let scroller: HTMLDivElement | undefined;
  let frame: HTMLDivElement | undefined;
  let content: HTMLDivElement | undefined;
  const follow = createFollow({
    scroller: () => scroller,
    content: () => content,
    paused: () => !!props.pauseFollow,
    streaming: () => {
      if (props.busy) return true;
      const last = props.messages[props.messages.length - 1];
      return !!last && last.role === "assistant" && !last.time_completed;
    },
    onFollowingChange: (value) => props.onFollowingChange?.(value),
  });
  const following = follow.following;
  props.jumpRef?.(() => follow.jump());
  onMount(() => follow.attach());
  // True once the reader has scrolled down from the top; shows the top fade.
  const [scrolled, setScrolled] = createSignal(false);
  const onScroll = () => {
    if (!scroller) return;
    follow.onScroll();
    setScrolled(scroller.scrollTop > 0);
    schedule(true);
  };
  // Render window: only the latest turns are mounted; earlier ones come back in steps of WINDOW_SIZE.
  const turns = createMemo(() => turnsOf(props.messages));
  const [size, setSize] = createSignal(WINDOW_SIZE);
  const win = createMemo(() => windowedTurns(turns(), size()));
  const turnKey = (turn: Turn): string => (turn.kind === "user" ? turn.message.id : turn.messages[0]!.id);
  const keys = createMemo(() => win().shown.map(turnKey));
  // `now` moves to the next local midnight so "Today"/"Yesterday" labels stay right.
  const [now, setNow] = createSignal(Date.now());
  let midnight: ReturnType<typeof setTimeout> | undefined;
  const armMidnight = () => {
    const d = new Date();
    const next = new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1).getTime();
    midnight = setTimeout(() => {
      setNow(Date.now());
      armMidnight();
    }, Math.max(1000, next - d.getTime() + 50));
  };
  armMidnight();
  onCleanup(() => clearTimeout(midnight));
  /** The separator before a user turn, computed against the real previous message (not just the windowed ones). */
  const separatorFor = (turn: Turn): { kind: "date" | "turn"; label: string } | null => {
    if (turn.kind !== "user") return null;
    const all = props.messages;
    const index = all.findIndex((m) => m.id === turn.message.id);
    if (index < 0) return null;
    const prev = index > 0 ? all[index - 1]! : null;
    let hadTools = false;
    for (let i = index - 1; i >= 0 && all[i]!.role !== "user" && !hadTools; i--) hadTools = (props.parts[all[i]!.id] ?? []).some((p) => p.type === "tool");
    const kind = separatorBefore(prev, turn.message, hadTools, now());
    if (!kind) return null;
    return { kind, label: kind === "date" ? dateLabel(turn.message.time_created, now(), typeof navigator === "undefined" ? "" : navigator.language) : "" };
  };
  const sessionId = () => props.messages[0]?.session_id ?? "";
  // Turn window: turns far from the viewport render as spacers of their measured height. A turn without a
  // measured height is always mounted, so without layout (no ResizeObserver) every turn renders.
  const [view, setView] = createSignal({ top: 0, viewport: 0, tail: true });
  const [rev, setRev] = createSignal(0);
  const [forced, setForced] = createSignal<ReadonlySet<string>>(new Set());
  const layouts = (): TurnLayout[] =>
    keys().map((key) => {
      const h = turnHeights.get(sessionId(), key);
      return { key, height: h === undefined ? undefined : h + TURN_GAP };
    });
  const natural = createMemo(() => {
    rev();
    const v = view();
    const all = layouts();
    const viewport = v.viewport || (typeof window === "undefined" ? 0 : window.innerHeight) || 800;
    // First mount: the window sits at the end, where follow will scroll to.
    const top = v.tail ? Math.max(0, all.reduce((sum, l) => sum + (l.height ?? 0), 0) - viewport) : v.top;
    return visibleTurns(all, top, viewport, viewport * OVERSCAN_VIEWPORTS);
  });
  const mounted = createMemo<ReadonlySet<string>>(
    () => {
      const set = new Set(natural().mounted);
      for (const key of forced()) set.add(key);
      return set;
    },
    new Set(),
    { equals: sameSet },
  );
  const spacerHeight = (key: string): number | undefined => {
    if (mounted().has(key)) return undefined;
    const h = natural().spacer.get(key);
    return h === undefined ? undefined : Math.max(0, h - TURN_GAP);
  };
  /** Top offset of a turn from the cached heights; turns without a height count as 0. */
  const offsetOf = (key: string): number => {
    let offset = 0;
    for (const l of layouts()) {
      if (l.key === key) return offset;
      offset += l.height ?? 0;
    }
    return offset;
  };
  /** Runs `change`, then moves scrollTop by the height that turns above the viewport added or removed. */
  const keepPosition = (change: () => void) => {
    const before = mounted();
    const heightBefore = scroller?.scrollHeight ?? 0;
    const top = scroller?.scrollTop ?? 0;
    change();
    const after = mounted();
    if (!scroller || heightBefore <= 0) return;
    const above = [...after].some((k) => !before.has(k) && offsetOf(k) < top) || [...before].some((k) => !after.has(k) && offsetOf(k) < top);
    if (!above) return;
    const delta = scroller.scrollHeight - heightBefore;
    if (delta === 0) return;
    scroller.scrollTop = top + delta;
    follow.markProgrammatic();
  };
  const recompute = (fromScroll: boolean) => {
    if (!scroller) return;
    const top = scroller.scrollTop;
    const viewport = scroller.clientHeight;
    keepPosition(() => {
      setView((v) => ({ top, viewport, tail: fromScroll ? false : v.tail }));
      setRev((n) => n + 1);
      // A revealed turn stays mounted only until the window reaches it by itself.
      const keep = [...forced()].filter((k) => !natural().mounted.has(k));
      if (keep.length !== forced().size) setForced(new Set<string>(keep));
    });
  };
  // At most one recompute per frame.
  let framePending = false;
  let frameFromScroll = false;
  let frameId: number | undefined;
  const schedule = (fromScroll: boolean) => {
    frameFromScroll ||= fromScroll;
    if (framePending) return;
    framePending = true;
    const run = () => {
      framePending = false;
      const fs = frameFromScroll;
      frameFromScroll = false;
      recompute(fs);
    };
    if (typeof requestAnimationFrame === "function") frameId = requestAnimationFrame(run);
    else frameId = setTimeout(run, 16) as unknown as number;
  };
  onCleanup(() => {
    if (frameId === undefined) return;
    if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(frameId);
    clearTimeout(frameId);
  });
  // One observer for every mounted turn; it writes the height cache.
  const heightObserver =
    typeof ResizeObserver === "undefined"
      ? undefined
      : new ResizeObserver((entries) => {
          let changed = false;
          for (const entry of entries) {
            const el = entry.target as HTMLElement;
            const key = el.dataset.turnKey;
            const h = entry.contentRect?.height ?? el.offsetHeight;
            if (!key || !(h > 0) || turnHeights.get(sessionId(), key) === h) continue;
            turnHeights.set(sessionId(), key, h);
            changed = true;
          }
          if (changed) schedule(false);
        });
  onCleanup(() => heightObserver?.disconnect());
  const observeTurn = (el: HTMLElement) => {
    heightObserver?.observe(el);
    onCleanup(() => heightObserver?.unobserve(el));
  };
  // A new session starts at its tail again.
  createEffect(
    on(sessionId, () => {
      setForced(new Set<string>());
      setView((v) => ({ ...v, tail: true }));
    }, { defer: true }),
  );
  // New turns change the layout list.
  createEffect(on(keys, () => schedule(false), { defer: true }));
  const turnFor = (key: string) => win().shown.find((t) => turnKey(t) === key);
  /** Grows the window and keeps what the reader sees in place: scrollTop moves by the height the earlier turns added. */
  const growTo = (next: number) => {
    if (next <= size()) return;
    const before = scroller?.scrollHeight ?? 0;
    setSize(next);
    if (scroller && before > 0) {
      scroller.scrollTop += scroller.scrollHeight - before;
      follow.markProgrammatic();
    }
  };
  const reveal = (messageId: string): boolean => {
    const index = turns().findIndex((t) => (t.kind === "user" ? t.message.id === messageId : t.messages.some((m) => m.id === messageId)));
    if (index < 0) return false;
    growTo(windowToReveal(turns().length, index, size()));
    const target = turns()[index];
    const key = target ? turnKey(target) : "";
    if (key && !mounted().has(key)) keepPosition(() => setForced((f) => new Set<string>(f).add(key)));
    return !key || mounted().has(key);
  };
  props.revealRef?.(reveal);
  /**
   * Where a changed-files row goes after an assistant turn (Req 12.2, 12.4): the turn's messages are all completed,
   * it is not the running turn, and no later message carries the same turn id (a steer splits one turn in two).
   * The diff is scoped by the turn's user message, or by the turn's first message when there is none.
   */
  const changedFilesFor = (turn: Extract<Turn, { kind: "assistant" }>): { sessionId: string; userMessageId: string; ids: string[] } | undefined => {
    if (!timelineSettings().showTurnDiffs) return undefined;
    const first = turn.messages[0];
    const lastMsg = turn.messages[turn.messages.length - 1];
    if (!first || !lastMsg || turn.messages.some((m) => !m.time_completed)) return undefined;
    const all = props.messages;
    const end = all.findIndex((m) => m.id === lastMsg.id);
    const later = all.slice(end + 1);
    if (props.busy && !later.some((m) => m.role === "assistant")) return undefined;
    const turnId = first.turn_id;
    if (turnId && later.some((m) => m.turn_id === turnId)) return undefined;
    const user = turnId ? all.find((m) => m.role === "user" && m.turn_id === turnId) : undefined;
    return { sessionId: first.session_id, userMessageId: user?.id ?? first.id, ids: all.filter((m) => (turnId ? m.turn_id === turnId : m.id === first.id)).map((m) => m.id) };
  };
  /** One message as an article. For an assistant turn, rows are built over the whole turn (so tool groups span steps); a row sits in the article of its first part, and only the last message carries the actions. */
  const MessageArticle = (p: { message: Message; messages: readonly Message[] }) => {
    const message = p.message;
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
    const inTurn = () => (p.messages.length > 0 ? p.messages : [message]);
    const last = () => inTurn()[inTurn().length - 1]!;
    const isLast = () => last().id === message.id;
    // Each message's parts followed by its preparing calls as pending parts, so they go through the same row builder.
    const merged = (): Record<string, readonly Part[]> => {
      const out: Record<string, readonly Part[]> = {};
      for (const m of inTurn()) out[m.id] = withPreparing(props.parts[m.id] ?? [], (props.live?.preparing ?? []).filter((t) => t.messageId === m.id), m.session_id);
      return out;
    };
    const rows = createMemo(() => {
      const all = merged();
      if (p.messages.length === 0) return turnRows([message], all, rowOptions(), rowContext());
      const owner = new Map<string, string>();
      for (const m of p.messages) for (const part of all[m.id] ?? []) owner.set(part.id, m.id);
      return turnRows(p.messages, all, rowOptions(), rowContext()).filter((r) => owner.get(rowKey(r)) === message.id);
    });
    const empty = () => !isLast() && rows().length === 0 && !message.error;
    return (
      <article data-message-id={message.id} data-role={message.role} tabindex="-1" class={cn("flex flex-col gap-2 focus-visible:outline-none", user() ? "items-end" : "items-start", empty() && "hidden")}>
        <span data-author class="sr-only">{user() ? "You" : message.agent ? agentLabel(message.agent) : "Assistant"}</span>
        <Show when={!user() && isLast() && workedFor(message, inTurn()[0])}>
          <p class="text-[13px] leading-5 text-muted-foreground">{workedFor(message, inTurn()[0])}</p>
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
          <PartRows rows={rows()} streaming={!user() && !message.time_completed} />
        </div>
        <Show when={message.error}>
          <p role="alert" data-message-error class="text-[13px] text-danger">This message ended with an error.</p>
        </Show>
        <Show when={!user() && isLast() && message.time_completed}>
          <MessageActions
            message={message}
            parts={inTurn().flatMap((m) => props.parts[m.id] ?? [])}
            onUndo={props.onUndo ? () => props.onUndo?.(message) : undefined}
            undoDisabled={props.undoDisabled}
            onFork={props.onFork ? () => props.onFork?.(message) : undefined}
            forking={props.forking}
            feedback={props.feedback}
            onQuote={props.onQuote}
          />
        </Show>
      </article>
    );
  };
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
        // Without ResizeObserver nothing else sees the content grow.
        if (typeof ResizeObserver === "undefined") follow.nudge();
      },
    ),
  );
  return (
    <LiveContext.Provider value={() => props.live}>
    <ExpansionContext.Provider value={expansion}>
    <LinkTargets.Provider value={linkTargets}>
    <BodyQueueContext.Provider value={bodyQueue}>
    <FollowContext.Provider value={follow.anchor}>
    <div ref={frame} class="relative min-h-0 flex-1">
      <Show when={props.onQuote}>
        <QuotePopover root={() => frame} onQuote={(text) => props.onQuote?.(text)} />
      </Show>
      <div ref={scroller} onScroll={onScroll} onClick={activate} onKeyDown={onLinkKey} data-timeline class="relative h-full overflow-y-auto">
        <div ref={content} class={cn("flex flex-col gap-6 py-4", props.contentClass)}>
          <Show when={win().hidden > 0}>
            <button
              type="button"
              data-show-earlier
              onClick={() => growTo(size() + WINDOW_SIZE)}
              class="self-center rounded-md border border-hairline px-3 py-1 text-[12px] text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              Show earlier ({win().hidden})
            </button>
          </Show>
          <For each={keys()}>
            {(key) => (
              <Show
                when={spacerHeight(key) === undefined}
                fallback={<div
                    data-turn-spacer={key}
                    aria-hidden="true"
                    ref={(el) => createEffect(() => { el.style.height = `${spacerHeight(key) ?? 0}px`; })}
                  />}
              >
              <Show when={turnFor(key)}>
                {(turn) => (
                  <div data-turn data-turn-key={key} ref={observeTurn} class="flex flex-col gap-6">
                    <Show when={separatorFor(turn())}>
                      {(sep) => (
                        <Show
                          when={sep().kind === "date"}
                          fallback={<div role="separator" data-separator="turn" aria-orientation="horizontal" class="h-px w-full bg-hairline" />}
                        >
                          <div role="separator" data-separator="date" aria-label={sep().label} class="flex items-center gap-3 text-[12px] leading-4 text-fg-faint">
                            <span class="h-px flex-1 bg-hairline" />
                            <span>{sep().label}</span>
                            <span class="h-px flex-1 bg-hairline" />
                          </div>
                        </Show>
                      )}
                    </Show>
                    <Show
                      when={turn().kind === "assistant" && (turn() as Extract<Turn, { kind: "assistant" }>)}
                      fallback={<MessageArticle message={(turn() as Extract<Turn, { kind: "user" }>).message} messages={[]} />}
                    >
                      {(assistant) => (
                        <>
                          <For each={assistant().messages}>{(message) => <MessageArticle message={message} messages={assistant().messages} />}</For>
                          <Show when={changedFilesFor(assistant())}>
                            {(c) => <ChangedFilesRow sessionId={c().sessionId} userMessageId={c().userMessageId} turnMessageIds={c().ids} />}
                          </Show>
                        </>
                      )}
                    </Show>
                  </div>
                )}
              </Show>
              </Show>
            )}
          </For>
          <Show when={orphans().length > 0}>
            <div class="flex w-full flex-col gap-3">
              <PartRows rows={orphanRows()} streaming />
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
      {/* Fades where text passes under the header and the composer, so content does not end in a hard cut. */}
      <div
        aria-hidden="true"
        data-timeline-fade="top"
        class={cn("pointer-events-none absolute inset-x-0 top-0 h-6 bg-gradient-to-b from-background to-transparent transition-opacity duration-150", scrolled() ? "opacity-100" : "opacity-0")}
      />
      <div
        aria-hidden="true"
        data-timeline-fade="bottom"
        class={cn("pointer-events-none absolute inset-x-0 bottom-0 h-16 bg-gradient-to-t from-background to-transparent transition-opacity duration-150", following() ? "opacity-0" : "opacity-100")}
      />
      <Show when={!following() && !props.onFollowingChange}>
        <button
          type="button"
          aria-label="Jump to latest"
          onClick={() => {
            follow.jump();
          }}
          class="absolute bottom-2 left-1/2 inline-flex size-7 -translate-x-1/2 items-center justify-center rounded-full border border-hairline bg-background text-icon-muted shadow-float transition-colors duration-120 hover:text-foreground"
        >
          <ArrowDown size={14} />
        </button>
      </Show>
    </div>
    </FollowContext.Provider>
    </BodyQueueContext.Provider>
    </LinkTargets.Provider>
    </ExpansionContext.Provider>
    </LiveContext.Provider>
  );
}
