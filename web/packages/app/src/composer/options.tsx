import { RequestError, type AgentEntry, type DefaultModel, type ModelEntry, type ProviderEntry } from "@bellucode/client";
import { cn, DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@bellucode/ui";
import { Check, ChevronUp } from "lucide-solid";
import { createSignal, For, onMount, Show } from "solid-js";
import type { BelluClient } from "../events/provider";

export interface ModelGroup {
  provider: ProviderEntry;
  models: ModelEntry[];
}

/** "provider/model" of a model entry. */
export const modelKey = (m: { provider_id: string; model_id: string }) => `${m.provider_id}/${m.model_id}`;

/** Agents offered in the picker: visible primary agents, with build and plan first. */
export function pickableAgents(list: readonly AgentEntry[]): AgentEntry[] {
  const rank = (a: AgentEntry) => (a.name === "build" ? 0 : a.name === "plan" ? 1 : 2);
  return list.filter((a) => !a.hidden && a.mode !== "subagent").sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
}

/** Models of the usable providers, grouped under their provider; providers with no models are left out. */
export function groupModels(models: readonly ModelEntry[], providers: readonly ProviderEntry[]): ModelGroup[] {
  return providers
    .filter((p) => p.usable || p.has_credentials)
    .map((provider) => ({ provider, models: models.filter((m) => m.provider_id === provider.id) }))
    .filter((g) => g.models.length > 0);
}

/** The default model's chip label: "Default · <name>", or "Default model" while unknown. */
export function defaultModelLabel(d: DefaultModel | null | undefined): string {
  return d ? `Default · ${d.name || d.model_id}` : "Default model";
}

/** Splits "provider/model" into a model reference; undefined for "". */
export function modelRef(key: string): { provider_id: string; model_id: string } | undefined {
  if (!key) return undefined;
  const [provider_id, ...rest] = key.split("/");
  return { provider_id: provider_id!, model_id: rest.join("/") };
}

/**
 * The model and agent choices of a composer: the lists to pick from, the current picks ("" means the
 * server default) and the Default_Model. Lists that fail to load stay empty; the server defaults apply.
 */
export function createComposerOptions(client: BelluClient) {
  const [agents, setAgents] = createSignal<AgentEntry[]>([]);
  const [groups, setGroups] = createSignal<ModelGroup[]>([]);
  const [agent, setAgent] = createSignal("");
  const [model, setModel] = createSignal("");
  // undefined: loading; null: no usable model (404); else the Default_Model.
  const [fallback, setFallback] = createSignal<DefaultModel | null | undefined>(undefined);
  onMount(() => {
    client.model.default().then(setFallback, (e) => {
      if (e instanceof RequestError && e.kind === "not_found") setFallback(null);
    });
    client.agent.list().then((r) => setAgents(pickableAgents(r.data ?? [])), () => {});
    Promise.all([client.model.list(), client.provider.list()]).then(
      ([m, p]) => setGroups(groupModels(m.data ?? [], p.data ?? [])),
      () => {},
    );
  });
  const noModel = () => !model() && fallback() === null;
  const modelLabel = () => {
    const key = model();
    if (!key) return defaultModelLabel(fallback());
    for (const g of groups()) for (const m of g.models) if (modelKey(m) === key) return m.name || m.model_id;
    return key;
  };
  return { agents, groups, agent, setAgent, model, setModel, fallback, noModel, modelLabel };
}

export type ComposerOptions = ReturnType<typeof createComposerOptions>;

const CHIP =
  "inline-flex h-6 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

const ITEM = "gap-2 text-[13px]";

/** Model chip that opens a menu of the usable models, grouped by provider, with the default first. */
export function ModelPicker(props: { options: ComposerOptions }) {
  const o = props.options;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger data-model-chip class={CHIP}>
        <span class="max-w-[180px] truncate">{o.modelLabel()}</span>
        <ChevronUp size={12} class="text-icon-muted" />
      </DropdownMenuTrigger>
      <DropdownMenuContent class="max-h-80 w-64 overflow-y-auto">
        <DropdownMenuItem class={ITEM} onSelect={() => o.setModel("")}>
          <span class="min-w-0 flex-1 truncate">{defaultModelLabel(o.fallback())}</span>
          <Show when={!o.model()}>
            <Check size={13} class="text-primary" />
          </Show>
        </DropdownMenuItem>
        <For each={o.groups()}>
          {(g) => (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuGroup>
                <DropdownMenuLabel class="text-[11px] text-muted-foreground">{g.provider.name || g.provider.id}</DropdownMenuLabel>
                <For each={g.models}>
                  {(m) => (
                    <DropdownMenuItem data-model-option={modelKey(m)} class={ITEM} onSelect={() => o.setModel(modelKey(m))}>
                      <span class="min-w-0 flex-1 truncate">{m.name || m.model_id}</span>
                      <Show when={o.model() === modelKey(m)}>
                        <Check size={13} class="text-primary" />
                      </Show>
                    </DropdownMenuItem>
                  )}
                </For>
              </DropdownMenuGroup>
            </>
          )}
        </For>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Agent chip that opens a menu of the primary agents; empty uses the session's agent. */
export function AgentPicker(props: { options: ComposerOptions; class?: string }) {
  const o = props.options;
  const label = () => o.agent() || "Agent";
  return (
    <Show when={o.agents().length > 1}>
      <DropdownMenu>
        <DropdownMenuTrigger data-agent-chip class={cn(CHIP, "capitalize", props.class)}>
          {label()}
          <ChevronUp size={12} class="text-icon-muted" />
        </DropdownMenuTrigger>
        <DropdownMenuContent class="w-56">
          <For each={o.agents()}>
            {(a) => (
              <DropdownMenuItem data-agent-option={a.name} class={ITEM} onSelect={() => o.setAgent(o.agent() === a.name ? "" : a.name)}>
                <span class="flex min-w-0 flex-1 flex-col">
                  <span class="truncate capitalize text-foreground">{a.name}</span>
                  <Show when={a.description}>
                    <span class="truncate text-[11px] text-muted-foreground">{a.description}</span>
                  </Show>
                </span>
                <Show when={o.agent() === a.name}>
                  <Check size={13} class="text-primary" />
                </Show>
              </DropdownMenuItem>
            )}
          </For>
        </DropdownMenuContent>
      </DropdownMenu>
    </Show>
  );
}
