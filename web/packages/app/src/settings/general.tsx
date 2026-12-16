import { Button, Input } from "@bellucode/ui";
import { Show, createEffect, createSignal } from "solid-js";
import { ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

/** General settings: the default model and default agent from the Bellu_Config. */
export function GeneralPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const config = createLoader(() => api.config.get());
  const [model, setModel] = createSignal("");
  const [agent, setAgent] = createSignal("");
  const [saveError, setSaveError] = createSignal<unknown>();
  createEffect(() => {
    const current = config.data();
    if (!current) return;
    setModel(current.model ?? "");
    setAgent(current.default_agent ?? "");
  });
  async function save(event: SubmitEvent) {
    event.preventDefault();
    try {
      await api.config.update({ model: model(), default_agent: agent() });
      setSaveError(undefined);
      config.reload();
    } catch (error) {
      setSaveError(error);
    }
  }
  return (
    <section data-page="general" aria-label="General">
      <h2>General</h2>
      <ScreenError error={saveError() ?? config.error()} onRetry={config.reload}>
        <Show when={config.data.loading && !config.data()}>
          <p role="status">Loading settings</p>
        </Show>
        <form onSubmit={(event) => void save(event)}>
          <label>
            Default model
            <Input value={model()} onInput={(event) => setModel(event.currentTarget.value)} />
          </label>
          <label>
            Default agent
            <Input value={agent()} onInput={(event) => setAgent(event.currentTarget.value)} />
          </label>
          <Button type="submit" variant="primary">
            Save
          </Button>
        </form>
      </ScreenError>
    </section>
  );
}
