import type { AgentEntry, Config, ModelEntry, ProviderEntry } from "@bellucode/client";
import { Skeleton, Switch } from "@bellucode/ui";
import { RotateCw, Search } from "lucide-solid";
import { createMemo, createSignal, For, onMount, Show } from "solid-js";
import { modelKey } from "../composer/options";
import { describeError, ScreenError } from "../shell/errors";
import { defaultSettingsApi, type SettingsApi } from "./api";
import { createConfigEditor } from "./config-patch";
import { modelOptions } from "./general";
import { SettingSelect, SettingsGroup, SettingsPage, SettingsRow } from "./ui";
import { agentLabel } from "../composer/agent-icon";

export interface ModelRow {
  provider_id: string;
  model_id: string;
  name: string;
  provider: string;
  enabled: boolean;
}

/**
 * Every model of the usable providers: the enabled ones the server lists, and the ones the config
 * disables (the server leaves those out), sorted by provider then name.
 */
export function modelRows(models: readonly ModelEntry[], providers: readonly ProviderEntry[], config: Config | undefined): ModelRow[] {
  const usable = new Map(providers.filter((p) => p.usable || p.has_credentials).map((p) => [p.id, p.name || p.id]));
  const rows = new Map<string, ModelRow>();
  for (const m of models) {
    if (!usable.has(m.provider_id)) continue;
    rows.set(modelKey(m), { provider_id: m.provider_id, model_id: m.model_id, name: m.name || m.model_id, provider: usable.get(m.provider_id)!, enabled: true });
  }
  for (const [pid, p] of Object.entries(config?.providers ?? {})) {
    if (!usable.has(pid)) continue;
    for (const [mid, o] of Object.entries(p.models ?? {})) {
      if (o.disabled) rows.set(`${pid}/${mid}`, { provider_id: pid, model_id: mid, name: o.name || mid, provider: usable.get(pid)!, enabled: false });
    }
  }
  return [...rows.values()].sort((a, b) => a.provider.localeCompare(b.provider) || a.name.localeCompare(b.name));
}

/** The config patch that shows (enabled) or hides a model in the model picker. */
export function modelTogglePatch(row: Pick<ModelRow, "provider_id" | "model_id">, enabled: boolean): Record<string, unknown> {
  return { providers: { [row.provider_id]: { models: { [row.model_id]: { disabled: enabled ? null : true } } } } };
}

/** Models: the models of subagents, and which models appear in the model picker. */
export function ModelsPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const { config, loader, patch } = createConfigEditor(api);
  const [models, setModels] = createSignal<ModelEntry[]>([]);
  const [providers, setProviders] = createSignal<ProviderEntry[]>([]);
  const [agents, setAgents] = createSignal<AgentEntry[]>([]);
  const [query, setQuery] = createSignal("");
  const [error, setError] = createSignal<unknown>(null);
  const [overrides, setOverrides] = createSignal<Record<string, boolean>>({});
  const load = async () => {
    try {
      const [m, p] = await Promise.all([api.model.list(), api.provider.list()]);
      setModels(m.data ?? []);
      setProviders(p.data ?? []);
      setOverrides({});
      setError(null);
    } catch (e) {
      setError(e);
    }
  };
  onMount(() => {
    void load();
    api.agent.list().then((r) => setAgents(r.data ?? []), () => {});
  });
  const rows = createMemo(() =>
    modelRows(models(), providers(), config()).map((r) => ({ ...r, enabled: overrides()[modelKey(r)] ?? r.enabled })),
  );
  const shown = () => {
    const q = query().trim().toLowerCase();
    return q ? rows().filter((r) => `${r.name} ${r.model_id} ${r.provider}`.toLowerCase().includes(q)) : rows();
  };
  const choices = () => modelOptions(rows().filter((r) => r.enabled).map((r) => ({ provider_id: r.provider_id, model_id: r.model_id, name: r.name }) as ModelEntry), "Default");
  const subagents = () => agents().filter((a) => a.mode === "subagent" && !a.hidden);
  const toggle = async (row: ModelRow, enabled: boolean) => {
    setOverrides({ ...overrides(), [modelKey(row)]: enabled });
    if (!(await patch(modelTogglePatch(row, enabled)))) {
      const next = { ...overrides() };
      delete next[modelKey(row)];
      setOverrides(next);
    }
  };
  return (
    <SettingsPage id="models" title="Models" description="Choose the models of subagents and which models appear in the model picker.">
      <ScreenError error={loader.error() ?? error()} onRetry={() => (loader.reload(), void load())}>
        <Show when={subagents().length > 0}>
          <SettingsGroup label="Task models">
            <For each={subagents()}>
              {(a) => (
                <SettingsRow
                  id={`agents.${a.name}.model`}
                  title={`${agentLabel(a)} subagent model`}
                  description={a.description || "Choose a model, or let the subagent use the parent session's model."}
                  control={
                    <SettingSelect
                      label={`${a.name} subagent model`}
                      value={config()?.agents?.[a.name]?.model ?? ""}
                      options={choices()}
                      onChange={(v) =>
                        void patch({ agents: { [a.name]: { model: v || null } } }, (c) => ({
                          ...c,
                          agents: { ...c.agents, [a.name]: { ...c.agents?.[a.name], model: v || undefined } },
                        }))
                      }
                    />
                  }
                />
              )}
            </For>
          </SettingsGroup>
        </Show>
        <div class="flex flex-col overflow-hidden rounded-lg border border-hairline bg-layer-1">
          <div class="flex items-center gap-2 border-b border-hairline px-3 py-2">
            <label class="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-md border border-hairline bg-background px-2.5 focus-within:ring-2 focus-within:ring-ring">
              <Search size={13} class="shrink-0 text-icon-muted" />
              <input
                aria-label="Search models"
                value={query()}
                onInput={(e) => setQuery(e.currentTarget.value)}
                placeholder="Search models"
                class="min-w-0 flex-1 bg-transparent text-[13px] leading-5 text-foreground outline-none placeholder:text-fg-faint"
              />
            </label>
            <button
              type="button"
              aria-label="Reload models"
              onClick={() => void load()}
              class="inline-flex size-8 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground"
            >
              <RotateCw size={14} />
            </button>
          </div>
          <Show when={models().length > 0 || error()} fallback={<Skeleton role="status" aria-label="Loading models" class="m-3 h-24" />}>
            <Show
              when={shown().length > 0}
              fallback={
                <p class="px-4 py-6 text-[13px] text-muted-foreground">
                  {rows().length === 0 ? "No usable provider yet. Add a provider key under Providers." : "No model matches."}
                </p>
              }
            >
              <ul class="flex max-h-[60vh] flex-col divide-y divide-hairline overflow-y-auto">
                <For each={shown()}>
                  {(r) => (
                    <li data-model-row={modelKey(r)} class="flex items-center gap-3 px-4 py-2.5">
                      <span class="flex min-w-0 flex-1 flex-col">
                        <span class="truncate text-[13px] leading-5 text-foreground">{r.name}</span>
                        <span class="truncate font-mono text-[11px] leading-4 text-fg-faint">
                          {r.provider} · {r.model_id}
                        </span>
                      </span>
                      <Switch aria-label={`Show ${r.name}`} checked={r.enabled} onChange={(v) => void toggle(r, v)} />
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          </Show>
        </div>
        <Show when={error()}>
          <p role="alert" class="text-[12px] text-danger">{describeError(error())}</p>
        </Show>
      </ScreenError>
    </SettingsPage>
  );
}
