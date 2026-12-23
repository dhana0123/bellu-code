import { useNavigate, useParams } from "@solidjs/router";
import type { Message } from "@bellucode/client";
import { ArrowDown, Diff, Files, Redo2, SquareTerminal } from "lucide-solid";
import { createEffect, createMemo, createSignal, For, on, onCleanup, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { describeError, ScreenError } from "../shell/errors";
import { HeaderContent } from "../shell/header-slot";
import { useDock } from "../shell/right-dock";
import { useShellData } from "../shell/shell-data";
import { SessionTitleChip } from "./title-chip";
import { createSessionsStore } from "../state/sessions";
import { createSessionActions, messageText, turnStart } from "./actions";
import { revertSummary } from "./logic/diff";
import { AddProviderKey, Composer } from "./composer";
import { createSessionInbox } from "./inbox-strip";
import { StatusStrip } from "./status-strip";
import { queueParked } from "./logic/inbox";
import { timelineSettings } from "./logic/timeline-settings";
import { QueuePanel } from "./queue-panel";
import { PermissionDock, requestsForSession } from "./permission-dock";
import { createSessionQuestions, QuestionDock } from "./question-dock";
import { createSessionLive } from "./live";
import { forkMessageId } from "./logic/fork";
import { createSessionFeedback } from "./feedback";
import { Timeline } from "./timeline";
import { Navigator } from "./navigator";
import { SessionSearch } from "./search";
import { UsageWarning } from "./usage-warning";

/** Session screen: header and the live timeline. */
export function SessionScreen() {
  const params = useParams<{ id: string }>();
  const navigate = useNavigate();
  const client = useClient();
  const events = useEvents();
  const store = createSessionsStore();
  const [error, setError] = createSignal<unknown>(null);
  const [loaded, setLoaded] = createSignal(false);
  // Set when a prompt is accepted; the session.idle and session.error events clear it.
  const [running, setRunning] = createSignal(false);
  // A turn that failed because no model could be used (kind no_model or model_unavailable).
  const [modelProblem, setModelProblem] = createSignal<string | null>(null);
  const [actionError, setActionError] = createSignal<string | null>(null);
  const [reverting, setReverting] = createSignal(false);
  const [resuming, setResuming] = createSignal(false);
  const [forking, setForking] = createSignal(false);
  const inbox = createSessionInbox(() => params.id);
  const questions = createSessionQuestions(() => params.id);
  const live = createSessionLive(() => params.id);
  const feedback = createSessionFeedback(() => params.id);
  // Tool calls waiting on the user show in the timeline even when their category is hidden (Req 10.11).
  // Permission requests carry a call id only when the server sends one; questions always may.
  const openCallIds = createMemo(() => {
    const ids = new Set<string>();
    for (const q of questions.items()) if (q.call_id) ids.add(q.call_id);
    for (const r of requestsForSession(store.state.permissions, params.id)) {
      const id = (r as { call_id?: unknown }).call_id;
      if (typeof id === "string" && id) ids.add(id);
    }
    return ids;
  });
  const actions = createSessionActions(client);
  let setDraft: ((text: string) => void) | undefined;
  // Adds a quote to the composer; the Quote action and selection popover call it.
  let addQuote: ((text: string) => void) | undefined;

  const load = async (id: string) => {
    try {
      const [info, list] = await Promise.all([client.session.get(id), client.message.list(id)]);
      if (id !== params.id) return;
      store.loadSessions([info]);
      store.loadMessages(id, list.data ?? []);
      // Pending permission requests are not part of the message list; fetch them so a reload shows the dock.
      const pending = await client.permission.list({ session: id }).catch(() => null);
      if (pending && id === params.id) store.loadPermissions(pending.data ?? []);
      setError(null);
    } catch (e) {
      // Keep what is already shown; add the error indication.
      setError(e);
    } finally {
      setLoaded(true);
    }
  };

  const off = events.listen((event) => {
    if (event.type === "server.resync") void load(params.id);
    else {
      const before = event.type === "session.updated" ? store.state.sessions[event.data.session.id]?.revert?.message_id : undefined;
      store.dispatch(event);
      if (event.type === "session.updated" && event.data.session.id === params.id && event.data.session.revert?.message_id !== before) {
        void load(params.id);
      }
      if ((event.type === "session.idle" || event.type === "session.error") && event.data.session_id === params.id) setRunning(false);
      if (event.type === "session.error" && event.data.session_id === params.id) {
        const err = event.data.error as { kind?: string; message?: string } | null;
        if (err?.kind === "no_model" || err?.kind === "model_unavailable") setModelProblem(err.message ?? "No model is available.");
      }
    }
  });
  onCleanup(off);
  createEffect(
    on(
      () => params.id,
      (id) => {
        setRunning(false);
        setModelProblem(null);
        setActionError(null);
        void load(id);
      },
    ),
  );

  const session = () => store.state.sessions[params.id];
  const messages = createMemo(() => (store.state.messages[params.id] ?? []).slice());

  const busy = () => running() || (session()?.busy ?? false);

  // Undo on a reply: hide its turn, restore the files, and put the turn's prompt back in the box.
  const undo = async (message: Message) => {
    const start = turnStart(messages(), message);
    if (!start || reverting()) return;
    const text = messageText(store.state.parts[start.id]);
    setReverting(true);
    try {
      await actions.revert(params.id, start.id);
      setActionError(null);
      setDraft?.(text);
      await load(params.id);
    } catch (e) {
      setActionError(describeError(e));
    } finally {
      setReverting(false);
    }
  };
  // Fork copies the history up to and including the reply, then opens the new session.
  const fork = async (message: Message) => {
    if (forking()) return;
    setForking(true);
    try {
      const created = await actions.fork(params.id, forkMessageId(messages(), message));
      setActionError(null);
      navigate(`/session/${created.id}`);
    } catch (e) {
      setActionError(describeError(e));
    } finally {
      setForking(false);
    }
  };
  const redo = async () => {
    if (reverting()) return;
    setReverting(true);
    try {
      await actions.unrevert(params.id);
      setActionError(null);
      setDraft?.("");
      await load(params.id);
    } catch (e) {
      setActionError(describeError(e));
    } finally {
      setReverting(false);
    }
  };
  // Resume delivers parked inbox items, or continues the stopped turn without a new message.
  const resume = async () => {
    if (resuming() || busy()) return;
    setResuming(true);
    try {
      await client.session.resume(params.id, {});
      setActionError(null);
      setModelProblem(null);
      setRunning(true);
    } catch (e) {
      setActionError(describeError(e));
    } finally {
      setResuming(false);
    }
  };
  const dock = useDock();
  const data = useShellData();
  // Looking at a session counts as seeing its project, including updates that arrive while it is open.
  createEffect(() => {
    const s = session();
    if (s) {
      void s.time_updated;
      data.markSeen(s.project_id);
    }
  });
  const projectName = () =>
    data.projectIndex().get(session()?.project_id ?? "")?.name ?? session()?.directory?.split("/").filter(Boolean).at(-1) ?? "This computer";
  const [following, setFollowing] = createSignal(true);
  let jump: (() => void) | undefined;
  let reveal: ((id: string) => boolean) | undefined;
  let screenEl: HTMLElement | undefined;
  const [searching, setSearching] = createSignal(false);
  // The last turn ended without completing (stopped or interrupted): offer to resume it.
  // Pending inbox items with no turn running are parked as well.
  const stopped = () => {
    const last = messages().at(-1);
    return !busy() && last?.role === "assistant" && !!last.outcome && last.outcome !== "completed";
  };
  const canResume = () => stopped() || queueParked(inbox.items(), busy());
  return (
    <section ref={screenEl} data-screen="Session" class="relative flex h-full min-h-0">
      <HeaderContent>
        <SessionTitleChip
          title={session()?.title?.trim() || "Untitled"}
          location={projectName()}
          project={(() => {
            const p = data.projectIndex().get(session()?.project_id ?? "");
            return p ? { name: p.name, hue: p.hue } : undefined;
          })()}
        />
      </HeaderContent>

      <div class="flex min-h-0 min-w-0 flex-1 flex-col">
        <div class="mx-auto w-full max-w-[640px] px-6 empty:hidden">
          <ScreenError error={error()} onRetry={() => void load(params.id)} />
        </div>
        {/* The timeline spans the pane, so its scrollbar sits at the pane edge; the messages stay centred. */}
        <div class="flex min-h-0 w-full flex-1 flex-col">
          <div class="relative flex min-h-0 flex-1 flex-col">
          <Show
            when={messages().length > 0}
            fallback={
              <Show when={loaded()}>
                <p data-empty class="flex-1 p-6 text-center text-[13px] text-muted-foreground">No messages yet</p>
              </Show>
            }
          >
            <Timeline
              contentClass="mx-auto w-full max-w-(--container-session) px-6 lg:pe-12"
              messages={messages()}
              parts={store.state.parts}
              onFollowingChange={setFollowing}
              jumpRef={(fn) => (jump = fn)}
              revealRef={(r) => (reveal = r)}
              pauseFollow={searching()}
              onUndo={(m) => void undo(m)}
              undoDisabled={busy() || reverting()}
              onFork={(m) => void fork(m)}
              forking={forking()}
              feedback={feedback}
              onQuote={(text) => addQuote?.(text)}
              live={live()}
              openCallIds={openCallIds()}
              busy={busy()}
            />
          </Show>
          {/* Prompt strips float over the timeline's right side, so its scrollbar sits after them at the pane edge. */}
          <Navigator
            messages={messages()}
            parts={store.state.parts}
            reveal={(id) => reveal?.(id) ?? false}
            class="pointer-events-none absolute inset-y-0 right-3 z-10 [&_button]:pointer-events-auto"
          />
          </div>
          <div class="relative mx-auto flex w-full max-w-(--container-session) flex-col gap-2 px-6 pt-2 pb-3">
            {/* Floats centred just above the column, over the end of the timeline. */}
            <Show when={!following()}>
              <button
                type="button"
                aria-label="Jump to latest"
                data-jump-latest
                onClick={() => jump?.()}
                class="absolute -top-10 left-1/2 z-10 inline-flex size-8 -translate-x-1/2 items-center justify-center rounded-full border border-hairline bg-layer-1 text-icon-muted shadow-float transition-colors duration-120 hover:bg-layer-2 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <ArrowDown size={15} />
              </button>
            </Show>
            <Show when={canResume()}>
              <div class="flex items-center gap-1.5">
                <button
                  type="button"
                  data-resume
                  disabled={resuming()}
                  onClick={() => void resume()}
                  class="inline-flex h-7 items-center rounded-full border border-hairline bg-layer-1 px-3 text-[12px] leading-4 text-foreground transition-colors duration-120 hover:bg-layer-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50"
                >
                  Resume
                </button>
              </div>
            </Show>
            <Show when={session()?.revert}>
              {(revert) => (
                <div
                  role="status"
                  data-revert-banner
                  class="flex items-center gap-2 rounded-lg border border-hairline bg-layer-1 px-3 py-2 text-[13px] leading-5 text-foreground"
                >
                  <span class="min-w-0 flex-1 text-muted-foreground">{revertSummary(revert())}</span>
                  <button
                    type="button"
                    disabled={reverting() || busy()}
                    onClick={() => void redo()}
                    class="inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50"
                  >
                    <Redo2 size={13} /> Redo
                  </button>
                </div>
              )}
            </Show>
            <Show when={actionError() ?? feedback.error()}>
              {(message) => <p role="alert" data-action-error class="px-1 text-[13px] text-danger">{message()}</p>}
            </Show>
            <Show when={modelProblem()}>
              {(message) => (
                <div
                  role="alert"
                  data-model-problem
                  class="flex items-center gap-2 rounded-lg border border-hairline bg-layer-1 px-3 py-2 text-[13px] leading-5 text-foreground"
                >
                  <span class="min-w-0 flex-1">{message()}</span>
                  <AddProviderKey />
                </div>
              )}
            </Show>
            <StatusStrip
              sessionId={params.id}
              parts={messages().flatMap((m) => store.state.parts[m.id] ?? [])}
              live={live()}
              busy={busy()}
              align={timelineSettings().backgroundActivity}
            />
            <QueuePanel sessionId={params.id} inbox={inbox} />
            <PermissionDock sessionId={params.id} requests={requestsForSession(store.state.permissions, params.id)} />
            <QuestionDock sessionId={params.id} questions={questions} />
            <UsageWarning sessionId={params.id} />
            <Composer
              sessionId={params.id}
              session={session()}
              busy={busy()}
              draftRef={(set) => (setDraft = set)}
              quoteRef={(add) => (addQuote = add)}
              onSubmitted={(sent) => {
                setModelProblem(null);
                if (sent.turn) setRunning(true);
              }}
              // The server's session.busy flag still shows a turn that is winding down; this clears
              // only the local flag, so Stop never leaves the screen stuck when no turn was running.
              onStopped={() => setRunning(false)}
            />
          </div>
        </div>
      </div>

      <Show when={!dock?.open()}>
        <SidePanel project={projectName()} />
      </Show>
      <SessionSearch
        root={() => screenEl}
        messages={messages()}
        parts={store.state.parts}
        reveal={(id) => reveal?.(id) ?? false}
        onOpenChange={setSearching}
      />
    </section>
  );
}

const PANEL_ITEMS = [
  { label: "Files", icon: Files, tool: "file" },
  { label: "Changes", icon: Diff, tool: "changes" },
  { label: "Terminal", icon: SquareTerminal, tool: "terminal" },
];

/** Right panel with the session's tools; each item opens the right dock. */
function SidePanel(props: { project: string }) {
  const dock = useDock();
  return (
    <aside aria-label="Session tools" class="hidden w-[180px] shrink-0 flex-col gap-0.5 pe-3 pt-1 xl:flex">
      <h2 class="flex h-7 min-w-0 items-center px-2 text-[12px] leading-4 text-muted-foreground"><span class="truncate">On {props.project}</span></h2>
      <For each={PANEL_ITEMS}>
        {(item) => (
          <button
            type="button"
            onClick={() => dock?.openTool(item.tool)}
            class="group flex h-7 w-full items-center gap-2 rounded-md px-2 text-start text-[13px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:bg-hover focus-visible:outline-none"
          >
            <item.icon size={14} class="shrink-0 text-icon-muted group-hover:text-foreground" />
            <span class="min-w-0 truncate">{item.label}</span>
          </button>
        )}
      </For>
    </aside>
  );
}
