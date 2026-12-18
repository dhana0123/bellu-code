import { Alert, AlertDescription } from "@bellucode/ui";
import { A } from "@solidjs/router";
import { ChevronDown, KeyRound, Laptop, ListEnd, Loader2, RotateCw, Zap } from "lucide-solid";
import { createEffect, createSignal, For, on, Show } from "solid-js";
import { AgentPicker, createComposerOptions, modelRef, ModelPicker } from "../composer/options";
import { QuoteChip } from "../composer/quote-chip";
import { PromptComposer } from "../composer/prompt-composer";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { composePrompt } from "./logic/quote";
import { deliveryFor, type Delivery } from "./logic/inbox";

export { defaultModelLabel, groupModels, pickableAgents } from "../composer/options";

/** Link shown instead of the model chip when no model can be used. */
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
  busy: boolean;
  onSubmitted?: () => void;
  /** Receives a function that puts text in the prompt box. */
  draftRef?: (set: (text: string) => void) => void;
  /** Receives a function that adds a quote. The sixth quote evicts the oldest. */
  quoteRef?: (add: (text: string) => void) => void;
}) {
  const client = useClient();
  const options = createComposerOptions(client);
  const [sending, setSending] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  // Delivery used by Enter while busy; Mod+Enter always queues.
  const [mode, setMode] = createSignal<Delivery>("steer");
  const { agent, model, noModel } = options;
  const [quotes, setQuotes] = createSignal<string[]>([]);
  props.quoteRef?.((text) => {
    if (text.trim() === "") return;
    setQuotes((q) => [...q, text].slice(-MAX_QUOTES));
  });
  createEffect(on(() => props.sessionId, () => setQuotes([]), { defer: true }));
  const submit = async (value: string, opts: { queue: boolean }): Promise<boolean> => {
    if (!value || sending() || noModel()) return false;
    const ref = modelRef(model());
    const delivery = deliveryFor(props.busy, opts.queue || mode() === "queue");
    setSending(true);
    setError(null);
    try {
      await client.session.prompt(props.sessionId, {
        text: composePrompt(quotes(), value),
        ...(agent() ? { agent: agent() } : {}),
        ...(delivery ? { delivery } : {}),
        ...(ref ? { model: ref } : {}),
      });
      setQuotes([]);
      props.onSubmitted?.();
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
    } catch (e) {
      setError(describeError(e));
    }
  };

  return (
    <div data-component="composer" class="flex flex-col gap-1.5">
      <Show when={error()}>
        {(message) => (
          <Alert variant="destructive" data-composer-error>
            <AlertDescription>{message()}</AlertDescription>
          </Alert>
        )}
      </Show>
      <Show when={quotes().length > 0}>
        <div data-quote-chips class="flex flex-col gap-1">
          <For each={quotes()}>
            {(q, i) => <QuoteChip text={q} onRemove={() => setQuotes((all) => all.filter((_, j) => j !== i()))} />}
          </For>
        </div>
      </Show>
      <PromptComposer
        placeholder="Send follow-up"
        modelSlot={noModel() ? <AddProviderKey /> : <ModelPicker options={options} />}
        agentSlot={<AgentPicker options={options} />}
        sendDisabled={noModel()}
        busy={props.busy}
        onStop={() => void abort()}
        onSubmit={submit}
        draftRef={props.draftRef}
      />
      <div class="flex items-center gap-1 px-1">
        <button
          type="button"
          class="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground"
        >
          <Laptop size={12} /> This computer <ChevronDown size={12} />
        </button>
        <span class="flex-1" />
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
        <span class="flex size-6 items-center justify-center text-icon-muted" aria-hidden="true">
          <Show when={props.busy} fallback={<RotateCw size={13} />}>
            <Loader2 size={13} class="animate-spin" />
          </Show>
        </span>
      </div>
    </div>
  );
}
