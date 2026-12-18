import { Button, Input, toast, useTheme, type Preference } from "@bellucode/ui";
import { For, Show, createEffect, createSignal } from "solid-js";
import { describeError, ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";
const THEMES: readonly { id: Preference; label: string }[] = [
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
  { id: "system", label: "System" },
];
/** General settings: theme choice, and the default model and default agent from the Bellu_Config. */
export function GeneralPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const theme = useTheme();
  const config = createLoader(() => api.config.get());
  const [model, setModel] = createSignal("");
  const [agent, setAgent] = createSignal("");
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
      toast.success("Settings saved");
      config.reload();
    } catch (error) {
      toast.error(describeError(error));
    }
  }
  return (
    <section data-page="general" aria-label="General" class="flex flex-col gap-6">
      <h2 class="text-lg font-semibold text-foreground">General</h2>
      <div role="group" aria-label="Theme" class="flex flex-col gap-2">
        <span class="text-sm font-medium text-foreground">Theme</span>
        <div class="flex gap-2">
          <For each={THEMES}>
            {(item) => (
              <Button
                type="button"
                data-theme-choice={item.id}
                variant={theme.preference() === item.id ? "primary" : "default"}
                aria-pressed={theme.preference() === item.id}
                onClick={() => theme.setPreference(item.id)}
              >
                {item.label}
              </Button>
            )}
          </For>
        </div>
      </div>
      <ScreenError error={config.error()} onRetry={config.reload}>
        <Show when={config.data.loading && !config.data()}>
          <p role="status" class="text-sm text-muted-foreground">
            Loading settings
          </p>
        </Show>
        <form onSubmit={(event) => void save(event)} class="flex max-w-md flex-col gap-4">
          <label class="flex flex-col gap-1 text-sm font-medium text-foreground">
            Default model
            <Input value={model()} onInput={(event) => setModel(event.currentTarget.value)} />
          </label>
          <label class="flex flex-col gap-1 text-sm font-medium text-foreground">
            Default agent
            <Input value={agent()} onInput={(event) => setAgent(event.currentTarget.value)} />
          </label>
          <Button type="submit" variant="primary" class="self-start">
            Save
          </Button>
        </form>
      </ScreenError>
    </section>
  );
}
