import type { Message, SessionInfo } from "@bellucode/client";
import { Badge, Button, cn, Input, Tooltip, TooltipContent, TooltipTrigger } from "@bellucode/ui";
import { GitFork, Undo2 } from "lucide-solid";
import { useNavigate } from "@solidjs/router";
import { createSignal, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { createSessionActions, lastUserMessage, renameProblem } from "./actions";

type Mode = "idle" | "rename" | "confirm-revert" | "confirm-delete";

/**
 * Rename, fork, revert and delete for one session. Used in the session header and in each list row.
 * Revert and delete ask for confirmation first. Failures are shown inline and leave the session as it was.
 */
export function SessionActionsBar(props: {
  session: Pick<SessionInfo, "id" | "title">;
  /** Messages of the session; enables revert (to the last user message). Omit in the list. */
  messages?: readonly Message[];
  busy?: boolean;
  /** Called after the session was deleted. */
  onDeleted?: () => void;
  /** Called after a revert so the screen can reload the messages. */
  onReverted?: () => void;
}) {
  const client = useClient();
  const navigate = useNavigate();
  const actions = createSessionActions(client);
  const [mode, setMode] = createSignal<Mode>("idle");
  const [title, setTitle] = createSignal("");
  const [working, setWorking] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);

  const run = async (fn: () => Promise<void>) => {
    if (working()) return;
    setWorking(true);
    setError(null);
    try {
      await fn();
      setMode("idle");
    } catch (e) {
      setError(describeError(e));
    } finally {
      setWorking(false);
    }
  };
  const target = () => (props.messages ? lastUserMessage(props.messages) : undefined);
  const startRename = () => {
    setTitle(props.session.title);
    setError(null);
    setMode("rename");
  };
  const submitRename = (e: Event) => {
    e.preventDefault();
    if (renameProblem(title())) return;
    void run(async () => void (await actions.rename(props.session.id, title())));
  };
  const fork = () =>
    run(async () => {
      const created = await actions.fork(props.session.id);
      navigate(`/session/${created.id}`);
    });
  const revert = () =>
    run(async () => {
      const m = target();
      if (!m) return;
      await actions.revert(props.session.id, m.id);
      props.onReverted?.();
    });
  const remove = () =>
    run(async () => {
      await actions.remove(props.session.id);
      props.onDeleted?.();
    });

  return (
    <div data-component="session-actions" class="flex flex-wrap items-center gap-2">
      <Show
        when={mode() === "rename"}
        fallback={
          <>
            <Button variant="ghost" size="sm" disabled={working()} onClick={startRename}>Rename</Button>
            <Tooltip>
              <TooltipTrigger as={Button} variant="outline" size="sm" disabled={working()} onClick={() => void fork()}>
                <GitFork class="mr-1 size-4" />Fork
              </TooltipTrigger>
              <TooltipContent>Continue in a new session</TooltipContent>
            </Tooltip>
            <Show when={props.messages}>
              <Tooltip>
                <TooltipTrigger as={Button} variant="outline" size="sm" disabled={working() || props.busy || !target()} onClick={() => setMode("confirm-revert")}>
                  <Undo2 class="mr-1 size-4" />Revert
                </TooltipTrigger>
                <TooltipContent>Undo back to your last message</TooltipContent>
              </Tooltip>
            </Show>
            <Button variant="destructive" size="sm" disabled={working()} onClick={() => setMode("confirm-delete")}>Delete</Button>
          </>
        }
      >
        <form data-session-rename class="flex items-center gap-2" onSubmit={submitRename}>
          <Input aria-label="Session title" value={title()} onInput={(e) => setTitle(e.currentTarget.value)} />
          <Button type="submit" size="sm" disabled={working() || renameProblem(title()) !== null}>Save</Button>
          <Button type="button" variant="ghost" size="sm" onClick={() => setMode("idle")}>Cancel</Button>
          <Show when={title() !== "" && renameProblem(title())}>{(p) => <small data-rename-problem class="text-danger">{p()}</small>}</Show>
        </form>
      </Show>
      <Show when={mode() === "confirm-revert"}>
        <div role="alertdialog" aria-label="Confirm revert" data-confirm="revert" class="flex items-center gap-2 text-sm">
          <span>Revert to your last message? Later changes are removed.</span>
          <Button size="sm" disabled={working()} onClick={() => void revert()}>Revert</Button>
          <Button variant="ghost" size="sm" onClick={() => setMode("idle")}>Cancel</Button>
        </div>
      </Show>
      <Show when={mode() === "confirm-delete"}>
        <div role="alertdialog" aria-label="Confirm delete" data-confirm="delete" class="flex items-center gap-2 text-sm">
          <span>Delete this session and its messages?</span>
          <Button variant="destructive" size="sm" disabled={working()} onClick={() => void remove()}>Delete session</Button>
          <Button variant="ghost" size="sm" onClick={() => setMode("idle")}>Cancel</Button>
        </div>
      </Show>
      <Show when={error()}>{(m) => <p role="alert" data-actions-error class="text-sm text-danger">{m()}</p>}</Show>
    </div>
  );
}
/** Session header: the title and the actions. */
export function SessionHeader(props: { session?: SessionInfo; messages: readonly Message[]; busy: boolean; onReverted?: () => void }) {
  const navigate = useNavigate();
  return (
    <header data-session-header class="flex flex-wrap items-center gap-3 border-b border-border px-4 py-3">
      <h1 class="min-w-0 flex-1 truncate text-lg font-semibold">{props.session?.title ?? "Session"}</h1>
      <Badge data-session-status variant={props.busy ? "info" : "secondary"}>
        <span class={cn(props.busy && "text-shimmer")}>{props.busy ? "Running" : "Idle"}</span>
      </Badge>
      <Show when={props.session}>
        {(s) => <SessionActionsBar session={s()} messages={props.messages} busy={props.busy} onReverted={props.onReverted} onDeleted={() => navigate("/")} />}
      </Show>
    </header>
  );
}
