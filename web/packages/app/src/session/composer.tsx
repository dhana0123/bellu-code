import { RequestError, type AgentEntry, type DefaultModel, type ModelEntry, type ModelRef, type ProviderEntry } from "@bellucode/client";
import { Alert, AlertDescription } from "@bellucode/ui";
import { A } from "@solidjs/router";
import { ChevronDown, KeyRound, Laptop, ListEnd, Loader2, RotateCw, Zap } from "lucide-solid";
import { createSignal, onMount, Show } from "solid-js";
import { PromptComposer } from "../composer/prompt-composer";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { deliveryFor, type Delivery } from "./logic/inbox";

const modelKey = (m: ModelRef) => `${m.provider_id}/${m.model_id}`;

/** Agents offered in the picker: visible ones, with build and plan first. */
export function pickableAgents(list: readonly AgentEntry[]): AgentEntry[] {
  const rank = (a: AgentEntry) => (a.name === "build" ? 0 : a.name === "plan" ? 1 : 2);
  return list.filter((a) => !a.hidden && a.mode !== "subagent").sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
}

/** Models grouped under their provider name; providers without credentials are left out. */
export function groupModels(
  models: readonly ModelEntry[],
  providers: readonly ProviderEntry[],
): { provider: ProviderEntry; models: ModelEntry[] }[] {
  return providers
    .filter((p) => p.has_credentials)
    .map((provider) => ({ provider, models: models.filter((m) => m.provider_id === provider.id) }))
    .filter((g) => g.models.length > 0);
}

/** The default model's chip label: "Default · <name>", or "Default model" while unknown. */
export function defaultModelLabel(d: DefaultModel | null | undefined): string {
  return d ? `Default · ${d.name || d.model_id}` : "Default model";
}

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
export function Composer(props: {
  sessionId: string;
  busy: boolean;
  onSubmitted?: () => void;
  /** Receives a function that puts text in the prompt box. */
  draftRef?: (set: (text: string) => void) => void;
}) {
  const client = useClient();
  const [text, setText] = createSignal("");
  const [agents, setAgents] = createSignal<AgentEntry[]>([]);
  const [models, setModels] = createSignal<{ provider: ProviderEntry; models: ModelEntry[] }[]>([]);
  const [agent, setAgent] = createSignal("");
  const [model, setModel] = createSignal("");
  const [sending, setSending] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  // Delivery used by Enter while busy; Mod+Enter always queues.
  const [mode, setMode] = createSignal<Delivery>("steer");
  // undefined: loading; null: no usable provider (404); else the Default_Model.
  const [fallback, setFallback] = createSignal<DefaultModel | null | undefined>(undefined);

  onMount(() => {
    client.model.default().then(setFallback, (e) => {
      if (e instanceof RequestError && e.kind === "not_found") setFallback(null);
    });
    // Pickers are optional: when they fail to load, the server defaults apply.
    client.agent.list().then((r) => setAgents(pickableAgents(r.data ?? [])), () => {});
    Promise.all([client.model.list(), client.provider.list()]).then(
      ([m, p]) => setModels(groupModels(m.data ?? [], p.data ?? [])),
      () => {},
    );
  });

  // Without a chosen model and without a usable provider nothing can run.
  const noModel = () => !model() && fallback() === null;
  const submit = async (value: string, options: { queue: boolean }): Promise<boolean> => {
    if (!value || sending() || noModel()) return false;
    const [provider_id, ...rest] = model().split("/");
    const delivery = deliveryFor(props.busy, options.queue || mode() === "queue");
    setSending(true);
    setError(null);
    try {
      await client.session.prompt(props.sessionId, {
        text: value,
        ...(agent() ? { agent: agent() } : {}),
        ...(delivery ? { delivery } : {}),
        ...(model() ? { model: { provider_id: provider_id!, model_id: rest.join("/") } } : {}),
      });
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

  const modelLabel = () => {
    const key = model();
    if (!key) return defaultModelLabel(fallback());
    for (const g of models()) for (const m of g.models) if (modelKey(m) === key) return m.name;
    return key;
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
      <PromptComposer
        placeholder="Send follow-up"
        modelLabel={modelLabel()}
        modelSlot={noModel() ? <AddProviderKey /> : undefined}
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
