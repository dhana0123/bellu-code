import { RequestError, type AgentEntry, type DefaultModel, type ModelEntry, type ProviderEntry, type SessionInfo } from "@bellucode/client";
import { cn, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger, Popover, PopoverContent, PopoverTrigger } from "@bellucode/ui";
import { Brain, Check, ChevronUp, Search } from "lucide-solid";
import { createEffect, createMemo, createSignal, For, on, onMount, Show } from "solid-js";
import type { BelluClient } from "../events/provider";
import { AgentIcon, agentLabel } from "./agent-icon";
import {
  DEFAULT_AGENT,
  effortFor,
  effortsOf,
  initialPicks,
  loadStoredEffort,
  loadLastModel,
  loadSessionPick,
  saveEffort,
  saveLastModel,
  saveSessionPick,
  type Effort,
} from "./logic/picks";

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

/** Models whose name, id or provider contains every word of the query; groups left with no model are dropped. */
export function filterGroups(groups: readonly ModelGroup[], query: string): ModelGroup[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return [...groups];
  return groups
    .map((g) => ({
      provider: g.provider,
      models: g.models.filter((m) => {
        const text = `${m.name} ${m.model_id} ${g.provider.name} ${g.provider.id}`.toLowerCase();
        return words.every((w) => text.includes(w));
      }),
    }))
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
export function createComposerOptions(client: BelluClient, scope?: ComposerScope) {
  const [agents, setAgents] = createSignal<AgentEntry[]>([]);
  const [groups, setGroups] = createSignal<ModelGroup[]>([]);
  const start = () => {
    const id = scope?.sessionId();
    return initialPicks(id ? loadSessionPick(id) : {}, scope?.session(), loadLastModel());
  };
  const first = start();
  const [agent, setAgentRaw] = createSignal(first.agent);
  const [model, setModelRaw] = createSignal(first.model);
  // A pick is remembered for its session and, for models, as the last model for every composer.
  const setModel = (key: string) => {
    setModelRaw(key);
    saveLastModel(key);
    const id = scope?.sessionId();
    if (id) saveSessionPick(id, { model: key });
  };
  const setAgent = (name: string) => {
    setAgentRaw(name || DEFAULT_AGENT);
    const id = scope?.sessionId();
    if (id) saveSessionPick(id, { agent: name || DEFAULT_AGENT });
  };
  if (scope) {
    // Re-read the picks when the session changes, and once its info (stored model and agent) arrives.
    createEffect(
      on(
        [scope.sessionId, () => scope.session()?.id],
        () => {
          const next = start();
          setModelRaw(next.model);
          setAgentRaw(next.agent);
        },
        { defer: true },
      ),
    );
  }
  // A remembered pick the server no longer offers falls back to the defaults, without forgetting it.
  createEffect(() => {
    const list = agents();
    if (list.length > 0 && !list.some((a) => a.name === agent())) setAgentRaw(list[0]!.name);
  });
  createEffect(() => {
    const key = model();
    const all = groups();
    if (key && all.length > 0 && !all.some((g) => g.models.some((m) => modelKey(m) === key))) setModelRaw("");
  });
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
  /** The model in effect: the picked entry, or the Default_Model's entry when the pick is "". */
  const selected = createMemo<ModelEntry | undefined>(() => {
    const key = model() || (fallback() ? modelKey(fallback()!) : "");
    if (!key) return undefined;
    for (const g of groups()) for (const m of g.models) if (modelKey(m) === key) return m;
    return undefined;
  });
  const efforts = createMemo(() => effortsOf(selected()));
  const reasoningCapable = () => efforts().length > 0;
  // Bumped on every effort pick so `effort` re-reads the store; derived, so a model change shows its effort at once.
  const [effortRev, bumpEffort] = createSignal(0);
  // A stored effort the model's list lacks is shown as the list default; the stored value stays until the user picks.
  const effort = createMemo<Effort | undefined>(() => {
    effortRev();
    const m = selected();
    return effortFor(m ? loadStoredEffort(modelKey(m)) : undefined, efforts());
  });
  const setEffort = (e: Effort) => {
    const m = selected();
    if (!m) return;
    saveEffort(modelKey(m), e);
    bumpEffort((n) => n + 1);
  };
  return { agents, groups, agent, setAgent, model, setModel, fallback, noModel, modelLabel, selected, efforts, reasoningCapable, effort, setEffort };
}

export type ComposerOptions = ReturnType<typeof createComposerOptions>;

/** The session a composer belongs to; its picks are remembered per session. */
export interface ComposerScope {
  sessionId: () => string;
  session: () => SessionInfo | undefined;
}

const CHIP =
  "inline-flex h-6 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

const ITEM = "gap-2 text-[13px]";

const PICK_ROW =
  "flex h-8 w-full min-w-0 items-center gap-2 rounded-md px-2 text-start text-[13px] leading-4 text-foreground outline-none " +
  "transition-colors duration-120 hover:bg-hover focus-visible:bg-hover";

/**
 * Model chip that opens a searchable list of the usable models, grouped by provider, with the default first.
 * Typing narrows the list by name, id or provider; Enter picks the first match.
 */
export function ModelPicker(props: { options: ComposerOptions }) {
  const o = props.options;
  const [open, setOpen] = createSignal(false);
  const [query, setQuery] = createSignal("");
  const shown = createMemo(() => filterGroups(o.groups(), query()));
  const searching = () => query().trim() !== "";
  const pick = (key: string) => {
    o.setModel(key);
    setOpen(false);
  };
  return (
    <Popover
      open={open()}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setQuery("");
      }}
      placement="top-start"
      flip
      slide
      fitViewport
      gutter={8}
    >
      <PopoverTrigger data-model-chip class={cn(CHIP, "min-w-0")}>
        <span class="min-w-0 max-w-[180px] truncate">{o.modelLabel()}</span>
        <ChevronUp size={12} class="text-icon-muted" />
      </PopoverTrigger>
      <PopoverContent class="flex max-h-[min(24rem,var(--kb-popper-available-height,24rem))] w-72 max-w-[calc(100vw-2rem)] flex-col overflow-hidden rounded-lg border border-hairline bg-layer-2 p-1 text-foreground shadow-float">
        <label class="flex h-8 shrink-0 items-center gap-2 px-2">
          <Search size={13} class="shrink-0 text-icon-muted" />
          <input
            autofocus
            aria-label="Search models"
            placeholder="Search models…"
            value={query()}
            onInput={(e) => setQuery(e.currentTarget.value)}
            onKeyDown={(e) => {
              const first = shown()[0]?.models[0];
              if (e.key === "Enter" && first) {
                e.preventDefault();
                pick(modelKey(first));
              }
            }}
            class="min-w-0 flex-1 bg-transparent text-[13px] leading-4 text-foreground outline-none placeholder:text-muted-foreground"
          />
        </label>
        <div role="separator" class="mx-1 my-1 h-px shrink-0 bg-hairline" />
        <div class="min-h-0 flex-1 overflow-y-auto">
          <Show when={!searching()}>
            <button type="button" data-model-option="" class={PICK_ROW} onClick={() => pick("")}>
              <span class="min-w-0 flex-1 truncate">{defaultModelLabel(o.fallback())}</span>
              <Show when={!o.model()}>
                <Check size={13} class="text-foreground" />
              </Show>
            </button>
          </Show>
          <For each={shown()}>
            {(g) => (
              <div role="group" aria-label={g.provider.name || g.provider.id}>
                <p class="px-2 pt-2 pb-1 text-[11px] leading-4 text-muted-foreground">{g.provider.name || g.provider.id}</p>
                <For each={g.models}>
                  {(m) => (
                    <button type="button" data-model-option={modelKey(m)} class={PICK_ROW} onClick={() => pick(modelKey(m))}>
                      <span class="min-w-0 flex-1 truncate">{m.name || m.model_id}</span>
                      <Show when={o.model() === modelKey(m)}>
                        <Check size={13} class="text-foreground" />
                      </Show>
                    </button>
                  )}
                </For>
              </div>
            )}
          </For>
          <Show when={searching() && shown().length === 0}>
            <p class="px-2 py-3 text-[13px] text-muted-foreground">No model matches.</p>
          </Show>
        </div>
      </PopoverContent>
    </Popover>
  );
}

/** Agent chip that opens a menu of the primary agents. It always names an agent; Secure Build by default. */
export function AgentPicker(props: { options: ComposerOptions; class?: string }) {
  const o = props.options;
  const label = () => (o.agent() ? agentLabel(o.agent(), o.agents()) : "Agent");
  return (
    <Show when={o.agents().length > 1}>
      <DropdownMenu>
        <DropdownMenuTrigger data-agent-chip data-agent={o.agent() || undefined} class={cn(CHIP, "gap-1.5 capitalize", props.class)}>
          <Show when={o.agent()}>{(name) => <AgentIcon name={name()} size="sm" />}</Show>
          {label()}
          <ChevronUp size={12} class="text-icon-muted" />
        </DropdownMenuTrigger>
        <DropdownMenuContent class="w-56">
          <For each={o.agents()}>
            {(a) => (
              <DropdownMenuItem data-agent-option={a.name} class={ITEM} onSelect={() => o.setAgent(a.name)}>
                <AgentIcon name={a.name} />
                <span class="flex min-w-0 flex-1 flex-col">
                  <span class="truncate text-foreground">{agentLabel(a)}</span>
                  <Show when={a.description}>
                    <span class="truncate text-[11px] text-muted-foreground">{a.description}</span>
                  </Show>
                </span>
                <Show when={o.agent() === a.name}>
                  <Check size={13} class="text-foreground" />
                </Show>
              </DropdownMenuItem>
            )}
          </For>
        </DropdownMenuContent>
      </DropdownMenu>
    </Show>
  );
}
const EFFORT_LABEL: Record<Effort, string> = {
  off: "Off",
  none: "None",
  minimal: "Minimal",
  low: "Low",
  medium: "Medium",
  high: "High",
  xhigh: "Extra high",
  max: "Max",
};
/** A list of exactly off and medium is a toggle: shown as Off and On. */
const isToggle = (list: readonly Effort[]) => list.length === 2 && list[0] === "off" && list[1] === "medium";
export const effortLabel = (e: Effort, list: readonly Effort[]) => (isToggle(list) && e === "medium" ? "On" : EFFORT_LABEL[e]);
/** Reasoning effort chip for the selected model: exactly the model's effort list, with the current one checked. */
export function EffortPicker(props: { options: ComposerOptions; class?: string }) {
  const o = props.options;
  return (
    <Show when={o.efforts().length > 0 && o.effort()}>
      {(current) => (
        <DropdownMenu>
          <DropdownMenuTrigger
            data-effort-chip
            data-effort={current()}
            aria-label={`Reasoning effort: ${effortLabel(current(), o.efforts())}`}
            title="Reasoning effort"
            class={cn(CHIP, props.class)}
          >
            <Brain size={12} class="text-icon-muted" />
            {effortLabel(current(), o.efforts())}
            <ChevronUp size={12} class="text-icon-muted" />
          </DropdownMenuTrigger>
          <DropdownMenuContent class="w-40">
            <For each={o.efforts()}>
              {(e) => (
                <DropdownMenuItem data-effort-option={e} class={ITEM} onSelect={() => o.setEffort(e)}>
                  <span class="min-w-0 flex-1 truncate text-foreground">{effortLabel(e, o.efforts())}</span>
                  <Show when={current() === e}>
                    <Check size={13} class="text-foreground" />
                  </Show>
                </DropdownMenuItem>
              )}
            </For>
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </Show>
  );
}
