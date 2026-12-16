import type { Message, SessionInfo } from "@bellucode/client";
import { Button } from "@bellucode/ui";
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
    <div data-component="session-actions">
      <Show
        when={mode() === "rename"}
        fallback={
          <>
            <Button disabled={working()} onClick={startRename}>Rename</Button>
            <Button disabled={working()} onClick={() => void fork()}>Fork</Button>
            <Show when={props.messages}>
              <Button disabled={working() || props.busy || !target()} onClick={() => setMode("confirm-revert")}>Revert</Button>
            </Show>
            <Button disabled={working()} onClick={() => setMode("confirm-delete")}>Delete</Button>
          </>
        }
      >
        <form data-session-rename onSubmit={submitRename}>
          <input aria-label="Session title" value={title()} onInput={(e) => setTitle(e.currentTarget.value)} />
          <Button type="submit" variant="primary" disabled={working() || renameProblem(title()) !== null}>Save</Button>
          <Button type="button" onClick={() => setMode("idle")}>Cancel</Button>
          <Show when={title() !== "" && renameProblem(title())}>{(p) => <small data-rename-problem>{p()}</small>}</Show>
        </form>
      </Show>
      <Show when={mode() === "confirm-revert"}>
        <div role="alertdialog" aria-label="Confirm revert" data-confirm="revert">
          <span>Revert to your last message? Later changes are removed.</span>
          <Button disabled={working()} onClick={() => void revert()}>Revert</Button>
          <Button onClick={() => setMode("idle")}>Cancel</Button>
        </div>
      </Show>
      <Show when={mode() === "confirm-delete"}>
        <div role="alertdialog" aria-label="Confirm delete" data-confirm="delete">
          <span>Delete this session and its messages?</span>
          <Button disabled={working()} onClick={() => void remove()}>Delete session</Button>
          <Button onClick={() => setMode("idle")}>Cancel</Button>
        </div>
      </Show>
      <Show when={error()}>{(m) => <p role="alert" data-actions-error>{m()}</p>}</Show>
    </div>
  );
}

/** Session header: the title and the actions. */
export function SessionHeader(props: { session?: SessionInfo; messages: readonly Message[]; busy: boolean; onReverted?: () => void }) {
  const navigate = useNavigate();
  return (
    <header data-session-header style={{ display: "flex", "align-items": "center", gap: "12px", "flex-wrap": "wrap" }}>
      <h1 style={{ flex: "1" }}>{props.session?.title ?? "Session"}</h1>
      <Show when={props.session}>
        {(s) => <SessionActionsBar session={s()} messages={props.messages} busy={props.busy} onReverted={props.onReverted} onDeleted={() => navigate("/")} />}
      </Show>
    </header>
  );
}
