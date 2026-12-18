import type { FileChange, SessionDiff } from "@bellucode/client";
import { Button, Switch, cn } from "@bellucode/ui";
import { ChevronRight, FileText, Loader2, RotateCw, Send } from "lucide-solid";
import { createSignal, For, onCleanup, onMount, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { describeError } from "../shell/errors";
import { DiffView } from "./diff-view";
import { diffTotals, patchToViewLines, statusMark } from "./logic/diff";
import { formatReviewPrompt, reconcileOutdated, type ReviewComment } from "./logic/review";
import { reviewStoreFor } from "./review-store";

function FileRow(props: {
  file: FileChange;
  reviewMode: boolean;
  comments: ReviewComment[];
  onComment: (next: ReviewComment[]) => void;
}) {
  const [open, setOpen] = createSignal(false);
  return (
    <li data-change={props.file.path} class="border-b border-hairline last:border-b-0">
      <button
        type="button"
        aria-expanded={open()}
        onClick={() => setOpen(!open())}
        class="flex h-8 w-full min-w-0 items-center gap-2 px-3 text-start text-[13px] leading-4 transition-colors duration-120 hover:bg-hover focus-visible:bg-hover focus-visible:outline-none"
      >
        <ChevronRight size={13} class={cn("shrink-0 text-icon-muted transition-transform duration-150", open() && "rotate-90")} />
        <span data-change-status class="w-3 shrink-0 font-mono text-[11px] text-fg-faint">{statusMark(props.file.status)}</span>
        <span class="min-w-0 flex-1 truncate font-mono text-[12px] text-foreground">{props.file.path}</span>
        <span class="shrink-0 font-mono text-[11px] text-success">+{props.file.additions}</span>
        <span class="shrink-0 font-mono text-[11px] text-danger">−{props.file.deletions}</span>
      </button>
      <Show when={open()}>
        <Show
          when={props.file.patch}
          fallback={<p class="px-9 pb-2 text-[12px] text-fg-faint">{props.file.binary ? "Binary file" : "No text changes"}</p>}
        >
          {(patch) => (
            <DiffView
              lines={patchToViewLines(patch())}
              path={props.file.path}
              comments={props.comments}
              onComment={props.onComment}
              reviewMode={props.reviewMode}
            />
          )}
        </Show>
      </Show>
    </li>
  );
}

/** Files the agent changed in a session, with a unified diff per file. Refreshes on session.diff. */
export function ChangesPanel(props: { sessionId: string; busy?: () => boolean }) {
  const client = useClient();
  const events = useEvents();
  const [diff, setDiff] = createSignal<SessionDiff | null>(null);
  const [error, setError] = createSignal<string | null>(null);
  const review = reviewStoreFor(props.sessionId);
  const [sending, setSending] = createSignal(false);
  const load = async () => {
    try {
      const next = await client.session.diff(props.sessionId, { patch: true });
      setDiff(next);
      // Comments whose line is gone from the refreshed diff are marked outdated, never dropped.
      const current = review.comments();
      const reconciled = reconcileOutdated(current, next);
      if (reconciled.some((c, i) => c !== current[i])) review.setComments(reconciled);
      setError(null);
    } catch (e) {
      setError(describeError(e));
    }
  };
  onMount(() => {
    void load();
    const off = events.listen((event) => {
      if (event.type === "session.diff" && event.data.session_id === props.sessionId) void load();
      else if (event.type === "session.updated" && event.data.session.id === props.sessionId) void load();
    });
    onCleanup(off);
  });
  const totals = () => diffTotals(diff()?.files ?? []);
  const [summary, setSummary] = createSignal<string | null>(null);
  const [summarizing, setSummarizing] = createSignal(false);
  // A pull-request style summary of what the session changed, written by the session's model.
  const summarize = async () => {
    setSummarizing(true);
    try {
      setSummary((await client.session.summary(props.sessionId)).summary);
      setError(null);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setSummarizing(false);
    }
  };
  // One prompt carries every comment. A running turn takes it as a steer; otherwise it is queued behind the turn.
  const sendComments = async () => {
    const comments = review.comments();
    if (comments.length === 0 || sending()) return;
    setSending(true);
    try {
      await client.session.prompt(props.sessionId, {
        text: formatReviewPrompt(comments),
        delivery: props.busy?.() ? "queue" : "steer",
      });
      review.setComments([]);
      review.setReviewMode(false);
      setError(null);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setSending(false);
    }
  };
  return (
    <section data-component="changes-panel" aria-label="Changes" class="flex min-h-0 flex-1 flex-col">
      <div class="flex h-9 shrink-0 items-center gap-2 border-b border-hairline px-3 text-[12px] leading-4 text-muted-foreground">
        <span class="min-w-0 flex-1 truncate">
          {totals().files} {totals().files === 1 ? "file" : "files"} changed
          <span class="ms-2 text-success">+{totals().additions}</span>
          <span class="ms-1 text-danger">−{totals().deletions}</span>
        </span>
        <label class="inline-flex shrink-0 items-center gap-1.5">
          <Switch aria-label="Review mode" checked={review.reviewMode()} onChange={review.setReviewMode} />
          <span>Review mode</span>
        </label>
        <Show when={review.comments().length > 0}>
          <span data-comment-count class="shrink-0 text-[11px] text-fg-faint">
            {review.comments().length} {review.comments().length === 1 ? "comment" : "comments"}
          </span>
        </Show>
        <Button
          type="button"
          size="sm"
          data-send-comments
          disabled={review.comments().length === 0 || sending()}
          onClick={() => void sendComments()}
        >
          <Show when={sending()} fallback={<Send size={12} />}>
            <Loader2 size={12} class="animate-spin" />
          </Show>
          Send comments ({review.comments().length})
        </Button>
        <button
          type="button"
          data-summarize
          disabled={summarizing()}
          onClick={() => void summarize()}
          class="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground disabled:opacity-50"
        >
          <Show when={summarizing()} fallback={<FileText size={12} />}>
            <Loader2 size={12} class="animate-spin" />
          </Show>
          Summarize
        </button>
        <button
          type="button"
          aria-label="Refresh changes"
          onClick={() => void load()}
          class="inline-flex size-6 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground"
        >
          <RotateCw size={12} />
        </button>
      </div>
      <Show when={error()}>{(m) => <p role="alert" class="px-3 py-2 text-[13px] text-danger">{m()}</p>}</Show>
      <Show when={summary()}>
        {(text) => (
          <div data-summary class="flex flex-col gap-1 border-b border-hairline bg-layer-1 px-3 py-2.5">
            <span class="text-[11px] leading-4 font-medium text-muted-foreground">Summary</span>
            <p class="text-[13px] leading-5 text-foreground">{text()}</p>
          </div>
        )}
      </Show>
      <Show when={diff()?.mode === "disabled"}>
        <p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">
          Change tracking is off: the project is not a git repository, or snapshots are disabled.
        </p>
      </Show>
      <Show when={diff()?.mode === "git" && (diff()?.files ?? []).length === 0}>
        <p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">No changes yet.</p>
      </Show>
      <ul class="min-h-0 flex-1 overflow-y-auto">
        <For each={diff()?.files ?? []}>{(f) => (
            <FileRow file={f} reviewMode={review.reviewMode()} comments={review.comments()} onComment={review.setComments} />
          )}</For>
      </ul>
    </section>
  );
}
