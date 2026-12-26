import { RequestError, type SessionInfo } from "@bellucode/client";
import { Alert, AlertDescription } from "@bellucode/ui";
import { A } from "@solidjs/router";
import { KeyRound, ListEnd, Zap } from "lucide-solid";
import { createEffect, createSignal, For, Index, on, onCleanup, Show } from "solid-js";
import { loadDraft, saveDraft } from "../composer/logic/draft";
import { debounce } from "./logic/debounce";
import { AgentPicker, createComposerOptions, EffortPicker, modelRef, ModelPicker } from "../composer/options";
import { PlusMenu } from "../composer/plus-menu";
import { uploadAll } from "../composer/upload";
import { ContextMeter } from "./context-meter";
import { createLocation, LocationChip, LocationNotice } from "./location-chip";
import { createWorktree, WorktreeBar, WorktreeButton } from "./worktree-panel";
import { QuoteChip } from "../composer/quote-chip";
import { PromptComposer } from "../composer/prompt-composer";
import { matchCommand, planMentions } from "../composer/send-plan";
import { createSuggest } from "../composer/suggest";
import type { MentionTarget } from "../composer/logic/mention";
import { useClient, useEvents } from "../events/provider";
import { createComposerStatus } from "./use-composer-status";
import { describeError } from "../shell/errors";
import { composeQuotes, type QuoteWithComment } from "../composer/logic/comments";
import { parseShellLine } from "../composer/logic/shell-line";
import { deliveryFor, type Delivery } from "./logic/inbox";

export { defaultModelLabel, groupModels, pickableAgents } from "../composer/options";

/** Link shown instead of the model chip when no model can be used. */
const statusTone = (severity: string) =>
  `max-w-48 truncate px-1.5 text-[12px] leading-4 ${severity === "error" ? "text-danger" : severity === "warning" ? "text-warning" : "text-muted-foreground"}`;

export function AddProviderKey(props: { class?: string }) {
  return (
    <A
      href="/settings/providers"
      data-add-provider-key
      class={
        "inline-flex h-6 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-foreground transition-colors duration-120 hover:bg-hover " +
        (props.class ?? "")
      }
    >
      <KeyRound size={12} class="text-icon-muted" /> Add a provider key
    </A>
  );
}

/**
 * Prompt input with model and agent pickers, submit and abort. Unsent text is kept when a submit fails.
 * While a turn runs, a prompt steers it (server default) or, with Mod+Enter or the queue mode, waits
 * for the next turn.
 */
export const MAX_QUOTES = 5;
export function Composer(props: {
  sessionId: string;
  /** The session's info; its stored model and agent seed the pickers when this session has no own pick. */
  session?: SessionInfo;
  busy: boolean;
  /** Called after a send is accepted. `turn` is false for a `!command`, which runs without a model turn. */
  onSubmitted?: (sent: { turn: boolean }) => void;
  /** Called after an interrupt request succeeds. */
  onStopped?: () => void;
  /** Receives a function that puts text in the prompt box. */
  draftRef?: (set: (text: string) => void) => void;
  /** Receives a function that adds a quote. The sixth quote evicts the oldest. */
  quoteRef?: (add: (text: string) => void) => void;
}) {
  const client = useClient();
  const options = createComposerOptions(client, { sessionId: () => props.sessionId, session: () => props.session });
  const location = createLocation(client, () => props.sessionId, () => props.busy);
  const worktree = createWorktree({ get session() { return props.session; }, get busy() { return props.busy; } });
  const status = createComposerStatus(client, useEvents(), () => props.sessionId, () => location.info()?.directory);
  const [sending, setSending] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  // Delivery used by Enter while busy; Mod+Enter always queues.
  const [shellLine, setShellLine] = createSignal(false);
  const [mode, setMode] = createSignal<Delivery>("steer");
  const { agent, model, noModel } = options;
  const [quotes, setQuotes] = createSignal<QuoteWithComment[]>([]);
  props.quoteRef?.((text) => {
    if (text.trim() === "") return;
    setQuotes((q) => [...q, { text, comment: "" }].slice(-MAX_QUOTES));
  });
  createEffect(on(() => props.sessionId, () => setQuotes([]), { defer: true }));
  // Drafts: saved 300 ms after the last change, flushed on session switch and unmount, cleared on send.
  let setBox: ((text: string) => void) | undefined;
  let pending: { id: string; text: string } | undefined;
  const saveSoon = debounce(() => flushDraft(), 300);
  const flushDraft = () => {
    saveSoon.cancel();
    if (pending) saveDraft(pending.id, pending.text);
    pending = undefined;
  };
  createEffect(
    on(
      () => props.sessionId,
      (id) => {
        flushDraft();
        setBox?.(loadDraft(id) ?? "");
      },
    ),
  );
  onCleanup(flushDraft);
  const suggest = createSuggest(client, props.sessionId);
  // Targets picked from the popup; mentions in the sent text resolve against them.
  const picked: MentionTarget[] = [];
  const suggestWithPicks = { ...suggest, picked: (t: MentionTarget) => void picked.push(t) };
  const submit = async (value: string, opts: { queue: boolean; files?: File[] }): Promise<boolean> => {
    if (!value || sending()) return false;
    if (value.trimStart().startsWith("!")) {
      const command = parseShellLine(value);
      if (!command) {
        setError("Enter a command after ! to run it in the shell.");
        return false;
      }
      setSending(true);
      setError(null);
      try {
        await client.session.shell(props.sessionId, { command });
        setShellLine(false);
        // The command already ran and no turn starts, so no session.idle event will follow.
        props.onSubmitted?.({ turn: false });
        return true;
      } catch (e) {
        const status = e instanceof RequestError ? e.status : undefined;
        setError(status === 409 ? "Wait for the current turn to finish before running a shell command." : describeError(e));
        return false;
      } finally {
        setSending(false);
      }
    }
    if (noModel()) return false;
    const ref = modelRef(model());
    const delivery = deliveryFor(props.busy, opts.queue || mode() === "queue");
    // Only reasoning models get an effort; for others the field is left out (Req 2.1, 2.2).
    const reasoning = (() => {
      const e = options.effort();
      return options.reasoningCapable() && e ? { reasoning_effort: e } : {};
    })();
    setSending(true);
    setError(null);
    try {
      // Upload first: if an upload fails nothing is sent and the box keeps its text and files.
      const files = opts.files?.length ? await uploadAll(client, props.sessionId, opts.files) : [];
      const slash = value.startsWith("/") && !files.length ? matchCommand(value, (await suggest.commands()).commands) : undefined;
      if (slash?.command.source === "skill") {
        await client.session.skill(props.sessionId, {
          name: slash.command.name,
          ...(slash.args ? { arguments: slash.args } : {}),
          ...(delivery ? { delivery } : {}),
          ...reasoning,
        });
        props.onSubmitted?.({ turn: true });
        return true;
      }
      if (slash) {
        await client.session.command(props.sessionId, {
          name: slash.command.name,
          ...(slash.args ? { arguments: slash.args } : {}),
          ...(agent() ? { agent: agent() } : {}),
          ...(delivery ? { delivery } : {}),
          ...(ref ? { model: ref } : {}),
          ...reasoning,
        });
        props.onSubmitted?.({ turn: true });
        return true;
      }
      const plan = planMentions(value, picked);
      await client.session.prompt(props.sessionId, {
        text: composeQuotes(quotes(), plan.text),
        ...(files.length || plan.files.length ? { files: [...files, ...plan.files] } : {}),
        ...(plan.agents.length ? { agents: plan.agents } : {}),
        ...(agent() ? { agent: agent() } : {}),
        ...(delivery ? { delivery } : {}),
        ...(ref ? { model: ref } : {}),
        ...reasoning,
      });
      setQuotes([]);
      props.onSubmitted?.({ turn: true });
      return true;
    } catch (e) {
      // The input stays so nothing typed is lost. A 409 means another process runs this session.
      setError(describeError(e));
      return false;
    } finally {
      setSending(false);
    }
  };

  const abort = async () => {
    try {
      await client.session.interrupt(props.sessionId);
      setError(null);
      props.onStopped?.();
    } catch (e) {
      setError(describeError(e));
    }
  };

  return (
    <div
      data-component="composer"
      class="flex flex-col gap-1.5"
      onInput={(e) => {
        if (e.target instanceof HTMLTextAreaElement) setShellLine(e.target.value.trimStart().startsWith("!"));
      }}
    >
      <Show when={error()}>
        {(message) => (
          <Alert variant="destructive" data-composer-error>
            <AlertDescription>{message()}</AlertDescription>
          </Alert>
        )}
      </Show>
      <Show when={quotes().length > 0}>
        <div data-quote-chips class="flex flex-col gap-1">
          {/* Index, not For: typing replaces the quote object, and For would remount the chip and drop input focus. */}
          <Index each={quotes()}>
            {(q, i) => (
              <QuoteChip
                text={q().text}
                comment={q().comment}
                onComment={(c) => setQuotes((all) => all.map((x, j) => (j === i ? { ...x, comment: c } : x)))}
                onRemove={() => setQuotes((all) => all.filter((_, j) => j !== i))}
              />
            )}
          </Index>
        </div>
      </Show>
      <Show when={shellLine()}>
        <span data-shell-hint class="px-1 text-[12px] leading-4 text-muted-foreground">
          Runs as a shell command, no model turn
        </span>
      </Show>
      <LocationNotice state={location} />
      <WorktreeBar wt={worktree} />
      <PromptComposer
        placeholder="Send follow-up"
        compact
        menu={(close, insert, attach) => (
          <PlusMenu
            client={client}
            options={options}
            close={close}
            onInsert={insert}
            onFiles={attach}
          />
        )}
        hideModel
        agentSlot={<AgentPicker options={options} />}
        sendDisabled={noModel()}
        busy={props.busy}
        onStop={() => void abort()}
        onSubmit={async (value, opts) => {
          const id = props.sessionId;
          const ok = await submit(value, opts);
          if (ok) {
            if (pending?.id === id) {
              saveSoon.cancel();
              pending = undefined;
            }
            saveDraft(id, "");
          }
          return ok;
        }}
        draftRef={(set) => {
          setBox = set;
          props.draftRef?.(set);
        }}
        onTextChange={(text) => {
          pending = { id: props.sessionId, text };
          saveSoon();
        }}
        suggest={suggestWithPicks}
      />
      <div class="flex min-w-0 flex-nowrap items-center overflow-hidden gap-1 px-1">
        <LocationChip state={location} />
        <WorktreeButton wt={worktree} />
        <For each={status()}>
          {(item) => (
            <span data-composer-status={item.severity} title={item.plugin} class={statusTone(item.severity)}>
              {item.text}
            </span>
          )}
        </For>
        <span class="flex-1" />
        <Show when={!noModel()} fallback={<AddProviderKey />}>
          <ModelPicker options={options} />
          <Show when={options.reasoningCapable()}>
            <EffortPicker options={options} />
          </Show>
        </Show>
        <Show when={props.busy}>
          <button
            type="button"
            data-delivery-toggle={mode()}
            aria-pressed={mode() === "queue"}
            title={mode() === "queue" ? "Enter queues after this turn; click to steer instead" : "Enter steers this turn; Mod+Enter or click to queue"}
            onClick={() => setMode((m) => (m === "queue" ? "steer" : "queue"))}
            class="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <Show when={mode() === "queue"} fallback={<><Zap size={12} /> Steer</>}>
              <ListEnd size={12} /> Queue
            </Show>
          </button>
        </Show>
        <ContextMeter sessionId={props.sessionId} busy={props.busy} />
      </div>
    </div>
  );
}
