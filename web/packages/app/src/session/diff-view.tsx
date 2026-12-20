import { Button, Textarea, cn } from "@bellucode/ui";
import { MessageSquarePlus } from "lucide-solid";
import { For, Show, createSignal } from "solid-js";
import type { DiffLine } from "./logic/diff";
import { MAX_COMMENT_LENGTH, clampCommentText, type ReviewComment } from "./logic/review";

const LINE: Record<string, string> = {
  add: "bg-success/10 text-foreground",
  del: "bg-danger/10 text-foreground",
  hunk: "bg-layer-2/60 text-[11px] text-fg-faint",
  meta: "text-fg-faint",
  ctx: "text-muted-foreground",
};

/** File header lines of a patch (`diff --git`, `index`, `---`, `+++`); the file row already names the file. */
export const isFileHeader = (l: DiffLine) =>
  l.kind === "meta" && (l.text.startsWith("--- ") || l.text.startsWith("+++ ") || l.text.startsWith("diff ") || l.text.startsWith("index "));
const PREFIX: Record<string, string> = { add: "+", del: "-", ctx: " " };

type Side = "old" | "new";
type Target = { side: Side; line: number };
/** The commentable position of a diff line: deletions use the old side, everything else the new side. */
function target(l: DiffLine): Target | undefined {
  if (l.kind === "del" && l.oldLine !== undefined) return { side: "old", line: l.oldLine };
  if ((l.kind === "add" || l.kind === "ctx") && l.newLine !== undefined) return { side: "new", line: l.newLine };
  return undefined;
}
const same = (c: ReviewComment, t: Target) => c.side === t.side && c.line === t.line;
/**
 * Unified diff body with old/new line-number gutters. Add/delete/context lines carry a `+`/`-`/space
 * text prefix so they are readable without colour. `text` of add/del/ctx lines is the content without
 * the marker.
 *
 * Review mode (`reviewMode`): every add/del/context line gets a keyboard-reachable comment button.
 * Activating it opens a focused textarea under the line (Enter saves, Shift+Enter inserts a newline,
 * Escape cancels). Existing `comments` for `path` render under their line, with an "outdated" mark when
 * flagged, and have Edit and Delete buttons. Saving, editing and deleting call
 * `onComment(next)` where `next` is the full `comments` array with the change applied (add appends,
 * edit replaces the text in place, delete removes). Empty text is never saved; text is trimmed and
 * capped at MAX_COMMENT_LENGTH (2000). `lineText` is stored without the diff marker.
 */
export function DiffView(props: {
  lines: readonly DiffLine[];
  /** File path the comments belong to. */
  path?: string;
  comments?: readonly ReviewComment[];
  onComment?: (next: ReviewComment[]) => void;
  reviewMode?: boolean;
}) {
  const [editing, setEditing] = createSignal<(Target & { lineText: string }) | undefined>();
  const [draft, setDraft] = createSignal("");
  const all = () => props.comments ?? [];
  const mine = (t: Target) => all().filter((c) => (props.path === undefined || c.path === props.path) && same(c, t));
  const open = (t: Target, lineText: string, text = "") => {
    setDraft(text);
    setEditing({ ...t, lineText });
  };
  const save = () => {
    const e = editing();
    const text = clampCommentText(draft());
    if (!e || !text) return;
    const existing = mine(e)[0];
    if (existing) props.onComment?.(all().map((c) => (c === existing ? { ...c, text } : c)));
    else props.onComment?.([...all(), { path: props.path ?? "", side: e.side, line: e.line, lineText: e.lineText, text }]);
    setEditing(undefined);
  };
  const remove = (c: ReviewComment) => props.onComment?.(all().filter((x) => x !== c));
  return (
    <pre data-diff-view data-change-patch class="overflow-x-auto bg-layer-1 py-1 font-mono text-[12px] leading-5">
      <For each={props.lines.filter((l) => !isFileHeader(l))}>
        {(l) => {
          const t = target(l);
          const existing = () => (t ? mine(t) : []);
          return (
            <>
              <div data-diff-line={l.kind} class={cn("flex px-3", LINE[l.kind])}>
                <span data-gutter="old" aria-hidden="true" class="w-8 shrink-0 select-none pe-2 text-end text-fg-faint">
                  {l.oldLine ?? ""}
                </span>
                <span data-gutter="new" aria-hidden="true" class="w-8 shrink-0 select-none pe-2 text-end text-fg-faint">
                  {l.newLine ?? ""}
                </span>
                <span data-diff-text class="min-w-0 whitespace-pre">
                  {PREFIX[l.kind] ?? ""}
                  {l.text || " "}
                </span>
                <Show when={props.reviewMode && t}>
                  <Button
                    variant="ghost"
                    size="icon"
                    data-comment-add
                    class="ms-auto h-5 w-5 shrink-0 rounded-md"
                    aria-label={`Comment on ${t!.side} line ${t!.line}`}
                    onClick={() => open(t!, l.text, existing()[0]?.text)}
                  >
                    <MessageSquarePlus class="h-3 w-3" aria-hidden="true" />
                  </Button>
                </Show>
              </div>
              <For each={existing()}>
                {(c) => (
                  <div data-review-comment class="mx-3 my-1 flex flex-col gap-1 rounded-lg border border-border bg-background px-3 py-2 font-sans text-sm text-foreground">
                    <Show when={c.outdated}>
                      <span data-outdated class="text-xs text-warning">
                        outdated
                      </span>
                    </Show>
                    <p class="whitespace-pre-wrap break-words">{c.text}</p>
                    <Show when={props.reviewMode}>
                      <div class="flex gap-2">
                        <Button variant="ghost" size="sm" data-comment-edit onClick={() => open(c, c.lineText, c.text)}>
                          Edit
                        </Button>
                        <Button variant="ghost" size="sm" data-comment-delete onClick={() => remove(c)}>
                          Delete
                        </Button>
                      </div>
                    </Show>
                  </div>
                )}
              </For>
              <Show when={props.reviewMode && t && editing() && same({ ...editing()!, path: "", lineText: "", text: "" }, t)}>
                <div data-comment-editor class="mx-3 my-1 flex flex-col gap-2 rounded-lg border border-border bg-background p-2 font-sans">
                  <Textarea
                    ref={(el) => queueMicrotask(() => el.focus())}
                    aria-label="Review comment"
                    maxLength={MAX_COMMENT_LENGTH}
                    value={draft()}
                    onInput={(e) => setDraft(e.currentTarget.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Escape") setEditing(undefined);
                      else if (e.key === "Enter" && !e.shiftKey) {
                        e.preventDefault();
                        save();
                      }
                    }}
                  />
                  <div class="flex justify-end gap-2">
                    <Button variant="ghost" size="sm" data-comment-cancel onClick={() => setEditing(undefined)}>
                      Cancel
                    </Button>
                    <Button size="sm" data-comment-save disabled={!clampCommentText(draft())} onClick={save}>
                      Save
                    </Button>
                  </div>
                </div>
              </Show>
            </>
          );
        }}
      </For>
    </pre>
  );
}
