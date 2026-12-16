import { Button, Input } from "@bellucode/ui";
import { For, Show, createSignal } from "solid-js";
import { ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

/** Models and providers: each provider with its credential state, and set or remove actions. */
export function ProvidersPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const providers = createLoader(() => api.provider.list());
  const [keys, setKeys] = createSignal<Record<string, string>>({});
  const [actionError, setActionError] = createSignal<unknown>();
  async function run(action: () => Promise<void>) {
    try {
      await action();
      setActionError(undefined);
      providers.reload();
    } catch (error) {
      setActionError(error);
    }
  }
  const setKey = (id: string) => run(async () => {
    await api.credential.set(id, { type: "key", key: keys()[id] ?? "" });
    setKeys({ ...keys(), [id]: "" });
  });
  return (
    <section data-page="providers" aria-label="Models and providers">
      <h2>Models and providers</h2>
      <ScreenError error={actionError() ?? providers.error()} onRetry={providers.reload}>
        <Show when={providers.data.loading && !providers.data()}>
          <p role="status">Loading providers</p>
        </Show>
        <ul>
          <For each={providers.data()?.data ?? []}>
            {(provider) => (
              <li data-provider={provider.id}>
                <span>{provider.name}</span>{" "}
                <span data-slot="credentials">{provider.has_credentials ? "Credentials set" : "No credentials"}</span>
                <Input
                  type="password"
                  aria-label={`API key for ${provider.name}`}
                  value={keys()[provider.id] ?? ""}
                  onInput={(event) => setKeys({ ...keys(), [provider.id]: event.currentTarget.value })}
                />
                <Button disabled={!(keys()[provider.id] ?? "")} onClick={() => void setKey(provider.id)}>
                  Set key
                </Button>
                <Show when={provider.has_credentials}>
                  <Button onClick={() => void run(() => api.credential.delete(provider.id))}>Remove</Button>
                </Show>
              </li>
            )}
          </For>
        </ul>
      </ScreenError>
    </section>
  );
}
