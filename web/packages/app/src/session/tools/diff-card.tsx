import { Button } from "@bellucode/ui";
import { createSignal, Show } from "solid-js";
import { describeError } from "../../shell/errors";
import { useClient } from "../../events/provider";
import { DiffView } from "../diff-view";
import { type DiffLine, patchToViewLines } from "../logic/diff";
import type { ReviewComment } from "../logic/review";
import { timelineSettings } from "../logic/timeline-settings";
import { reviewStoreFor } from "../review-store";
import { Collapsible, StatusIcon } from "./collapsible";

/** Lines shown before "Show N more". */
export const DIFF_CARD_LINE_CAP = 40;

export type DiffCardReviewProps = {
  reviewMode?: boolean;
  comments?: readonly ReviewComment[];
  onComment?: (next: ReviewComment[]) => void;
};

export type DiffCardProps = DiffCardReviewProps & {
  tool: string;
  path: string;
  lines: readonly DiffLine[];
  status: string;
  sessionId?: string;
  /** Message the tool part belongs to; scopes the full-file diff request. */
  messageId?: string;
  /** Key of the card's open state in the session view's expansion memory. */
  memoryKey?: string;
};

type Full = { state: "idle" } | { state: "loading" } | { state: "ready"; lines: DiffLine[] } | { state: "unavailable" };

function safeClient() {
  try {
    return useClient();
  } catch {
    return undefined;
  }
}

/** Inline diff of one file change: capped preview, +/- counts and an on-demand full-file diff. */
export function DiffCard(props: DiffCardProps) {
  const client = safeClient();
  // Share the session-level review store with the Changes panel unless the caller overrides it.
  const store = () => (props.sessionId ? reviewStoreFor(props.sessionId) : undefined);
  const reviewMode = () => props.reviewMode ?? store()?.reviewMode();
  const comments = () => props.comments ?? store()?.comments();
  const onComment = (next: ReviewComment[]) => (props.onComment ?? store()?.setComments)?.(next);
  const [expanded, setExpanded] = createSignal(false);
  const [full, setFull] = createSignal<Full>({ state: "idle" });
  const [error, setError] = createSignal<string | null>(null);
  const added = () => props.lines.filter((l) => l.kind === "add").length;
  const removed = () => props.lines.filter((l) => l.kind === "del").length;
  const hidden = () => Math.max(0, props.lines.length - DIFF_CARD_LINE_CAP);
  const shown = () => (expanded() ? props.lines : props.lines.slice(0, DIFF_CARD_LINE_CAP));
  const loadFull = async () => {
    if (!client || !props.sessionId) return setFull({ state: "unavailable" });
    setFull({ state: "loading" });
    setError(null);
    try {
      const res = await client.session.diff(props.sessionId, { ...(props.messageId ? { message_id: props.messageId } : {}), patch: true });
      const file = res.mode === "disabled" ? undefined : (res.files ?? []).find((f) => f.path === props.path && f.patch);
      setFull(file?.patch ? { state: "ready", lines: patchToViewLines(file.patch) } : { state: "unavailable" });
    } catch (e) {
      setFull({ state: "idle" });
      setError(describeError(e));
    }
  };
  const fullState = () => full();
  return (
    <Collapsible
      part="diff"
      status={props.status}
      memoryKey={props.memoryKey}
      open={props.status === "error" || timelineSettings().detail.edit.details === "expanded"}
      header={
        <>
          <StatusIcon status={props.status} />
          <span class="font-mono text-xs">{props.tool}</span>
          <span class="min-w-0 truncate font-mono text-xs text-muted-foreground" data-diff-path>
            {props.path}
          </span>
          <span class="ml-auto shrink-0 font-mono text-xs text-success" data-diff-added>
            +{added()}
          </span>
          <span class="shrink-0 font-mono text-xs text-danger" data-diff-removed>
            -{removed()}
          </span>
        </>
      }
    >
      <Show
        when={fullState().state === "ready" ? (fullState() as Extract<Full, { state: "ready" }>) : undefined}
        fallback={
          <>
            <DiffView lines={shown()} path={props.path} />
            <Show when={hidden() > 0 && !expanded()}>
              <Button variant="ghost" size="sm" data-diff-more onClick={() => setExpanded(true)}>
                Show {hidden()} more
              </Button>
            </Show>
          </>
        }
      >
        {(f) => <DiffView lines={f().lines} path={props.path} reviewMode={reviewMode()} comments={comments()} onComment={onComment} />}
      </Show>
      <div class="flex items-center gap-2">
        <Show when={fullState().state !== "ready"}>
          <Button variant="ghost" size="sm" data-diff-full disabled={fullState().state === "loading"} onClick={() => void loadFull()}>
            Full file diff
          </Button>
        </Show>
        <Show when={fullState().state === "unavailable"}>
          <span class="text-xs text-muted-foreground" data-diff-unavailable>
            Full diff not available
          </span>
        </Show>
        <Show when={error()}>
          <span role="alert" class="text-xs text-danger" data-diff-error>
            {error()}
          </span>
        </Show>
      </div>
    </Collapsible>
  );
}
