import { RequestError, type AgentEntry, type ModelEntry, type ModelRef, type ProviderEntry } from "@bellucode/client";
import { Button } from "@bellucode/ui";
import { createSignal, For, onMount, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";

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

/** Inline wording for a failed submit. A 409 means the session is already running a turn. */
export function describeSubmitError(error: unknown): string {
  if (error instanceof RequestError && error.kind === "conflict") {
    return "This session is already running a turn. Wait for it to finish or stop it, then send again.";
  }
  return describeError(error);
}

/** Prompt input with model and agent pickers, submit and abort. Unsent text is kept when a submit fails. */
export function Composer(props: { sessionId: string; busy: boolean; onSubmitted?: () => void }) {
  const client = useClient();
  const [text, setText] = createSignal("");
  const [agents, setAgents] = createSignal<AgentEntry[]>([]);
  const [models, setModels] = createSignal<{ provider: ProviderEntry; models: ModelEntry[] }[]>([]);
  const [agent, setAgent] = createSignal("");
  const [model, setModel] = createSignal("");
  const [sending, setSending] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);

  onMount(() => {
    // Pickers are optional: when they fail to load, the server defaults apply.
    client.agent.list().then((r) => setAgents(pickableAgents(r.data ?? [])), () => {});
    Promise.all([client.model.list(), client.provider.list()]).then(
      ([m, p]) => setModels(groupModels(m.data ?? [], p.data ?? [])),
      () => {},
    );
  });

  const submit = async () => {
    const value = text().trim();
    if (!value || sending() || props.busy) return;
    const [provider_id, ...rest] = model().split("/");
    setSending(true);
    setError(null);
    try {
      await client.session.prompt(props.sessionId, {
        text: value,
        ...(agent() ? { agent: agent() } : {}),
        ...(model() ? { model: { provider_id: provider_id!, model_id: rest.join("/") } } : {}),
      });
      setText("");
      props.onSubmitted?.();
    } catch (e) {
      // The input stays so nothing typed is lost.
      setError(describeSubmitError(e));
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
    <form
      data-component="composer"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <Show when={error()}>{(message) => <p role="alert" data-composer-error>{message()}</p>}</Show>
      <textarea
        aria-label="Prompt"
        rows={3}
        value={text()}
        onInput={(e) => setText(e.currentTarget.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
            e.preventDefault();
            void submit();
          }
        }}
      />
      <div data-composer-controls>
        <select aria-label="Agent" value={agent()} onChange={(e) => setAgent(e.currentTarget.value)}>
          <option value="">Default agent</option>
          <For each={agents()}>{(a) => <option value={a.name}>{a.name}</option>}</For>
        </select>
        <select aria-label="Model" value={model()} onChange={(e) => setModel(e.currentTarget.value)}>
          <option value="">Default model</option>
          <For each={models()}>
            {(g) => (
              <optgroup label={g.provider.name}>
                <For each={g.models}>{(m) => <option value={modelKey(m)}>{m.name}</option>}</For>
              </optgroup>
            )}
          </For>
        </select>
        <Show
          when={props.busy}
          fallback={
            <Button type="submit" variant="primary" disabled={sending() || !text().trim()}>
              Send
            </Button>
          }
        >
          <Button onClick={() => void abort()}>Stop</Button>
        </Show>
      </div>
    </form>
  );
}
