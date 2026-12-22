import type { AgentEntry, Config, ModelEntry } from "@bellucode/client";
import { Button, Skeleton, Switch } from "@bellucode/ui";
import { createSignal, onMount, Show } from "solid-js";
import { groupModels, modelKey, pickableAgents } from "../composer/options";
import { ScreenError } from "../shell/errors";
import { defaultSettingsApi, type SettingsApi } from "./api";
import { createConfigEditor, webSearchChoice, webSearchPatch } from "./config-patch";
import { SettingSelect, SettingsGroup, SettingsPage, SettingsRow, type SelectOption } from "./ui";
import { desktop } from "../desktop";
import { statusText, updates as desktopUpdates } from "../shell/logic/updates";

/** Options of a model select: automatic first, then the usable models. */
export function modelOptions(models: readonly ModelEntry[], automatic: string): SelectOption[] {
  return [{ value: "", label: automatic }, ...models.map((m) => ({ value: modelKey(m), label: m.name || m.model_id, detail: m.provider_id }))];
}

/** Booleans with a default: a key that is unset shows its default. */
const on = (v: boolean | undefined, dflt: boolean) => (v === undefined ? dflt : v);

/** General settings: default model and agent, conversation behaviour and web search. Changes save at once. */
export function GeneralPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const { config, loader, patch } = createConfigEditor(api);
  const updates = desktopUpdates();
  const [models, setModels] = createSignal<ModelEntry[]>([]);
  const [agents, setAgents] = createSignal<AgentEntry[]>([]);
  onMount(() => {
    Promise.all([api.model.list(), api.provider.list()]).then(
      ([m, p]) => setModels(groupModels(m.data ?? [], p.data ?? []).flatMap((g) => g.models)),
      () => {},
    );
    api.agent.list().then((r) => setAgents(pickableAgents(r.data ?? [])), () => {});
  });
  const agentOptions = (): SelectOption[] => {
    const list = agents().map((a) => ({ value: a.name, label: a.name, detail: a.description }));
    return [{ value: "", label: "build (default)" }, ...list.filter((a) => a.value !== "build")];
  };
  const toggle = (id: string, label: string, get: (c: Config) => boolean, path: (v: boolean) => Record<string, unknown>) => (
    <Switch
      aria-label={label}
      checked={config() ? get(config()!) : false}
      onChange={(v) => void patch(path(v), (c) => ({ ...c, ...path(v) }) as Config)}
      data-toggle={id}
    />
  );
  return (
    <SettingsPage id="general" title="General">
      <ScreenError error={loader.error()} onRetry={loader.reload}>
        <Show when={config()} fallback={<Skeleton role="status" aria-label="Loading settings" class="h-40 w-full" />}>
          <SettingsGroup label="Defaults">
            <SettingsRow
              id="model"
              title="Default model"
              description="Used when a session does not name one. Automatic picks the newest usable model."
              control={
                <SettingSelect
                  label="Default model"
                  value={config()?.model ?? ""}
                  options={modelOptions(models(), "Automatic")}
                  onChange={(v) => void patch({ model: v || null }, (c) => ({ ...c, model: v || undefined }))}
                />
              }
            />
            <SettingsRow
              id="small_model"
              title="Title model"
              description="Writes session titles. Automatic uses a small model of the session's provider."
              control={
                <SettingSelect
                  label="Title model"
                  value={config()?.small_model ?? ""}
                  options={modelOptions(models(), "Automatic")}
                  onChange={(v) => void patch({ small_model: v || null }, (c) => ({ ...c, small_model: v || undefined }))}
                />
              }
            />
            <SettingsRow
              id="default_agent"
              title="Default agent"
              description="The agent new sessions start with."
              control={
                <SettingSelect
                  label="Default agent"
                  value={config()?.default_agent ?? ""}
                  options={agentOptions()}
                  onChange={(v) => void patch({ default_agent: v || null }, (c) => ({ ...c, default_agent: v || undefined }))}
                />
              }
            />
          </SettingsGroup>

          <SettingsGroup label="Conversation">
            <SettingsRow
              id="compaction.auto"
              title="Automatic compaction"
              description="Summarise older messages when the context window is nearly full."
              control={toggle("compaction.auto", "Automatic compaction", (c) => on(c.compaction?.auto, true), (v) => ({ compaction: { auto: v } }))}
            />
            <SettingsRow
              id="compaction.precompute"
              title="Background summaries"
              description="Write the summary ahead of time so compaction does not pause the turn."
              control={toggle("compaction.precompute", "Background summaries", (c) => on(c.compaction?.precompute, false), (v) => ({ compaction: { precompute: v } }))}
            />
            <SettingsRow
              id="snapshot.enabled"
              title="Change tracking"
              description="Record the work tree at each step so changes can be shown and undone."
              control={toggle("snapshot.enabled", "Change tracking", (c) => on(c.snapshot?.enabled, true), (v) => ({ snapshot: { enabled: v } }))}
            />
            <SettingsRow
              id="codemode.enabled"
              title="Codemode"
              description="Let the model chain many tool calls in one short program."
              control={toggle("codemode.enabled", "Codemode", (c) => on(c.codemode?.enabled, true), (v) => ({ codemode: { enabled: v } }))}
            />
            <SettingsRow
              id="formatters"
              title="Format files after edits"
              description={
                typeof config()?.formatters === "object"
                  ? "Set up with custom formatters in the config file."
                  : "Run the project's formatters on files the agent changes."
              }
              control={
                <Switch
                  aria-label="Format files after edits"
                  checked={config()?.formatters === true || typeof config()?.formatters === "object"}
                  disabled={typeof config()?.formatters === "object"}
                  onChange={(v) => void patch({ formatters: v }, (c) => ({ ...c, formatters: v }))}
                />
              }
            />
          </SettingsGroup>

          <SettingsGroup label="Vulnerabilities">
            <SettingsRow
              id="vuln.online_lookups"
              title="Online vulnerability lookups"
              description="Checks your project's packages against a vulnerability database. Only package names, versions and ecosystems are sent; source code and file paths are never sent."
              control={toggle("vuln.online_lookups", "Online vulnerability lookups", (c) => on(c.vuln?.online_lookups, true), (v) => ({ vuln: { online_lookups: v } }))}
            />
            <SettingsRow
              id="vuln.knowledge_graph"
              title="Security knowledge graph"
              description="Bellu Intel and your own Bellu Graph server."
              control={
                <a
                  href="/settings/knowledge-graph"
                  class="inline-flex h-7 items-center rounded-md border border-hairline px-2.5 text-[12px] font-medium text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  Open
                </a>
              }
            />
          </SettingsGroup>
          <SettingsGroup label="Web search">
            <SettingsRow
              id="websearch"
              title="Search backend"
              description="Which service the websearch tool uses. Ask lets you choose on first use."
              control={
                <SettingSelect
                  label="Search backend"
                  value={webSearchChoice(config())}
                  options={[
                    { value: "ask", label: "Ask on first use" },
                    { value: "exa", label: "Exa" },
                    { value: "tavily", label: "Tavily" },
                    { value: "off", label: "Off" },
                  ]}
                  onChange={(v) => void patch(webSearchPatch(v))}
                />
              }
            />
          </SettingsGroup>
          <Show when={updates.canCheck()}>
            <SettingsGroup label="Updates">
              <SettingsRow
                id="updates"
                title={`Bellu Code ${desktop()?.version ?? ""}`}
                description={statusText(updates.status()) || "Checks for a new version at start and every six hours."}
                control={
                  <Button size="sm" variant="outline" onClick={updates.check} disabled={updates.status()?.state === "checking"}>
                    Check for updates
                  </Button>
                }
              />
            </SettingsGroup>
          </Show>
        </Show>
      </ScreenError>
    </SettingsPage>
  );
}
