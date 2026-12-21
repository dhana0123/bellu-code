import { createOperations, createRequester, type McpStatus } from "@bellucode/client";
import {
  Button,
  cn,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Input,
  Skeleton,
  Switch,
  toast,
} from "@bellucode/ui";
import { A, useNavigate, useSearchParams } from "@solidjs/router";
import { chatWithPrompt, SETUP_PROMPTS } from "./setup-prompts";
import { Bot, Cable, Ellipsis, Puzzle, Plus, ScrollText, Search, SquareTerminal, Sparkles, Webhook, ArrowUpRight } from "lucide-solid";
import { createMemo, createResource, createSignal, For, Match, onCleanup, Show, Switch as Pick, type JSX } from "solid-js";
import { useEvents } from "../events/provider";
import { useDock } from "../shell/right-dock";
import type { Preview } from "../shell/preview-panel";
import { McpDialog } from "../settings/mcp-dialog";
import { mcpCreateBody, validateMcpForm, type McpFormValues } from "../settings/mcp";
import { describeError } from "../shell/errors";
import { buildItems, CREATABLE, filterItems, groupItems, parseTab, skillScope, TABS, type Item, type ItemKind, type Sources, type TabId } from "./model";

type Operations = ReturnType<typeof createOperations>;
/** The client operations the Customize page calls. */
export type CustomizeApi = {
  config: Pick<Operations["config"], "get" | "update">;
  skill: Pick<Operations["skill"], "list" | "update" | "create">;
  mcp: Pick<Operations["mcp"], "list" | "create" | "delete" | "connect" | "disconnect"> & { auth: Pick<Operations["mcp"]["auth"], "start"> };
  plugin: Pick<Operations["plugin"], "list">;
  agent: Pick<Operations["agent"], "list">;
  command: Pick<Operations["command"], "list">;
};
const defaultApi = (): CustomizeApi => createOperations(createRequester({ baseUrl: "" }));

/** Each source loads on its own; one that fails leaves the others shown. */
async function loadSources(api: CustomizeApi): Promise<{ sources: Sources; errors: string[] }> {
  const errors: string[] = [];
  const get = async <T,>(name: string, run: () => Promise<T>): Promise<T | undefined> => {
    try {
      return await run();
    } catch (e) {
      errors.push(`Could not load ${name}: ${describeError(e)}`);
      return undefined;
    }
  };
  const [config, skills, mcp, plugins, agents, commands] = await Promise.all([
    get("config", () => api.config.get()),
    get("skills", () => api.skill.list()),
    get("MCP servers", () => api.mcp.list()),
    get("plugins", () => api.plugin.list()),
    get("agents", () => api.agent.list()),
    get("commands", () => api.command.list({})),
  ]);
  return {
    errors,
    sources: {
      skills: skills ?? undefined,
      mcp: mcp?.data ?? undefined,
      mcpConfig: config?.mcp as Sources["mcpConfig"],
      plugins: plugins?.data ?? undefined,
      pluginConfig: config?.plugins as Sources["pluginConfig"],
      agents: agents?.data ?? undefined,
      commands: commands?.data ?? undefined,
      instructions: config?.instructions ?? undefined,
    },
  };
}

const TILE: Record<ItemKind, { icon: (p: { size: number }) => JSX.Element; tone: string }> = {
  plugins: { icon: (p) => <Puzzle {...p} />, tone: "bg-info text-info-foreground" },
  mcp: { icon: (p) => <Cable {...p} />, tone: "bg-success text-success-foreground" },
  skills: { icon: (p) => <Sparkles {...p} />, tone: "bg-warning text-warning-foreground" },
  subagents: { icon: (p) => <Bot {...p} />, tone: "bg-primary/15 text-primary" },
  rules: { icon: (p) => <ScrollText {...p} />, tone: "bg-layer-2 text-muted-foreground" },
  commands: { icon: (p) => <SquareTerminal {...p} />, tone: "bg-layer-2 text-muted-foreground" },
  hooks: { icon: (p) => <Webhook {...p} />, tone: "bg-layer-2 text-muted-foreground" },
};
const EMPTY: Record<ItemKind, string> = {
  plugins: "No plugins configured. Plugins are local programs listed under plugins in the config.",
  mcp: "No MCP servers yet. Add one to give the agent more tools.",
  skills: "No skills found. Put a SKILL.md in .bellu/skills/<name>/ or ~/.config/bellu/skills/<name>/.",
  subagents: "No subagents. Define one under agents in the config with mode subagent.",
  rules: "No extra instruction files. AGENTS.md in the project is always read; add more paths under instructions in the config.",
  commands: "No commands. Add Markdown files to .bellu/commands or commands in the config.",
  hooks: "No hooks. Hooks come from plugins or are compiled into Bellu Code.",
};

function statusTone(status: string | undefined): string {
  if (status === "connected" || status === "running") return "bg-success";
  if (status === "failed") return "bg-danger";
  if (status === "disabled") return "bg-fg-faint";
  return "bg-warning";
}

/** Plugins, MCP servers, skills, subagents, rules, commands and hooks in one searchable list. */
export function CustomizePage(props: { api?: CustomizeApi }) {
  const api = props.api ?? defaultApi();
  const [params, setParams] = useSearchParams<{ tab?: string }>();
  const tab = () => parseTab(params.tab);
  const [query, setQuery] = createSignal("");
  const [data, { refetch }] = createResource(() => loadSources(api));
  const reload = () => void refetch();
  // Switch values the user set that the reloaded list may not show yet.
  const [overrides, setOverrides] = createSignal<Record<string, boolean>>({});
  const [busy, setBusy] = createSignal<string | null>(null);
  const [viewing, setViewing] = createSignal<Item | null>(null);
  const [mcpOpen, setMcpOpen] = createSignal<string | null>(null);
  const [removing, setRemoving] = createSignal<Item | null>(null);
  const [creating, setCreating] = createSignal<ItemKind | null>(null);

  try {
    const events = useEvents();
    onCleanup(events.listen((e) => (e.type === "mcp.status" ? reload() : undefined)));
  } catch {
    // Rendered without an event stream.
  }

  const dock = useDock();
  const navigate = useNavigate();
  /** Opens a new chat whose prompt asks Bellu Code to set an item of this kind up with the user. */
  const createWithAgent = (kind: ItemKind) => {
    const setup = SETUP_PROMPTS[kind];
    if (setup) navigate(chatWithPrompt(setup.prompt));
  };
  const NewActions = (p: { kind: ItemKind }) => (
    <>
      <Show when={SETUP_PROMPTS[p.kind]}>
        {(setup) => (
          <button
            type="button"
            data-new-agent={p.kind}
            title="Opens a new chat where Bellu Code asks what you need and sets it up"
            onClick={() => createWithAgent(p.kind)}
            class="inline-flex h-7 items-center gap-1 rounded-md border border-hairline px-2 text-[12px] text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <Sparkles size={13} class="text-primary" /> {setup().label}
          </button>
        )}
      </Show>
      <Show when={CREATABLE.has(p.kind)}>
        <button
          type="button"
          data-new={p.kind}
          onClick={() => setCreating(p.kind)}
          class="inline-flex h-7 items-center gap-1 rounded-md border border-hairline px-2 text-[12px] text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Plus size={13} /> New
        </button>
      </Show>
    </>
  );
  const [selected, setSelected] = createSignal<string | null>(null);
  /** Shows an item in the right dock; without a dock (tests, embeds) a dialog is used. */
  const show = (item: Item, focus = false) => {
    if (item.kind === "mcp") return setMcpOpen(item.name);
    if (!dock) return setViewing(item);
    setSelected(item.key);
    dock.openPreview({ ...previewOf(item), onSaved: reload, focus });
  };
  const isSelected = (item: Item) => selected() === item.key && dock?.open() && dock.tool() === "preview";
  const items = createMemo(() => buildItems(data()?.sources ?? {}));
  const shown = createMemo(() => filterItems(items(), tab(), query()));
  const groups = createMemo(() => groupItems(shown(), tab()));
  const count = (id: TabId) => (id === "all" ? items().length : items().filter((i) => i.kind === id).length);
  const enabledOf = (i: Item) => overrides()[i.key] ?? i.enabled;

  const run = async (key: string, action: () => Promise<unknown>, done?: string) => {
    setBusy(key);
    try {
      await action();
      if (done) toast.success(done);
      reload();
      return true;
    } catch (e) {
      toast.error(describeError(e));
      return false;
    } finally {
      setBusy(null);
    }
  };
  const toggle = async (i: Item, on: boolean) => {
    setOverrides((o) => ({ ...o, [i.key]: on }));
    const ok = await run(i.key, () => {
      if (i.kind === "skills") return api.skill.update(i.name, { enabled: on });
      if (i.kind === "mcp") return api.config.update({ mcp: { [i.name]: { enabled: on } } } as never);
      return api.config.update({ plugins: { [i.name]: { enabled: on } } } as never);
    });
    setOverrides((o) => {
      const next = { ...o };
      delete next[i.key];
      return next;
    });
    if (!ok) reload();
  };
  const signIn = async (name: string) => {
    try {
      const res = await api.mcp.auth.start(name);
      window.open(res.url, "_blank", "noopener,noreferrer");
    } catch (e) {
      toast.error(describeError(e));
    }
  };
  const remove = async (i: Item) => {
    const ok = await run(
      i.key,
      () => (i.kind === "mcp" ? api.mcp.delete(i.name) : api.config.update({ plugins: { [i.name]: null } } as never)),
      `Removed ${i.name}`,
    );
    if (ok) setRemoving(null);
  };
  const copy = (text: string) =>
    navigator.clipboard.writeText(text).then(
      () => toast.success("Copied"),
      () => toast.error("Could not copy"),
    );

  const mcpServer = (): McpStatus | undefined => {
    const name = mcpOpen();
    return name ? (data()?.sources.mcp ?? []).find((m) => m.name === name) : undefined;
  };

  return (
    <div data-page="customize" data-self-scroll class="h-full overflow-y-auto">
      <div class="mx-auto flex w-full max-w-3xl flex-col gap-4 px-6 py-8">
        <div class="flex items-center gap-2">
          <label class="flex h-9 min-w-0 flex-1 items-center gap-2 rounded-lg border border-hairline-strong bg-layer-2/60 px-3 transition-colors duration-120 focus-within:bg-layer-2">
            <Search size={15} class="shrink-0 text-icon-muted" aria-hidden="true" />
            <input
              aria-label="Search plugins, skills and MCPs"
              placeholder="Search plugins, skills, MCPs…"
              value={query()}
              onInput={(e) => setQuery(e.currentTarget.value)}
              class="h-full min-w-0 flex-1 bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
            />
          </label>
          <A
            href="/settings/skills"
            class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg bg-foreground px-3 text-[13px] font-medium text-background transition-opacity duration-120 hover:opacity-90"
          >
            Browse skill index <ArrowUpRight size={13} />
          </A>
        </div>

        <div role="tablist" aria-label="Filter" class="-mx-1 flex items-center gap-1.5 overflow-x-auto whitespace-nowrap px-1 pb-0.5 [scrollbar-width:none]">
          <For each={TABS}>
            {(t) => (
              <button
                type="button"
                role="tab"
                data-tab={t.id}
                aria-selected={tab() === t.id}
                onClick={() => setParams({ tab: t.id === "all" ? undefined : t.id })}
                class={cn(
                  "inline-flex h-7 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-[12px] leading-4 transition-colors duration-120 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  tab() === t.id ? "border-hairline-strong bg-layer-3 text-foreground" : "border-hairline text-muted-foreground hover:bg-hover hover:text-foreground",
                )}
              >
                {t.label}
                <Show when={data() && count(t.id) > 0}>
                  <span class="tabular-nums text-muted-foreground">{count(t.id)}</span>
                </Show>
              </button>
            )}
          </For>
        </div>

        <For each={data()?.errors ?? []}>
          {(message) => (
            <p role="alert" class="text-[12px] text-danger">
              {message}
            </p>
          )}
        </For>

        <Show when={!data.loading || data()} fallback={<Skeleton role="status" aria-label="Loading" class="h-40 w-full" />}>
          <Show
            when={groups().length > 0}
            fallback={
              <div data-customize-empty class="flex flex-col items-start gap-3 rounded-lg border border-hairline px-4 py-6">
                <p class="text-[13px] text-muted-foreground">
                  {query().trim() ? "Nothing matches your search." : tab() === "all" ? "Nothing configured yet." : EMPTY[tab() as ItemKind]}
                </p>
                <Show when={!query().trim() && tab() !== "all"}>
                  <div class="flex items-center gap-2">
                    <NewActions kind={tab() as ItemKind} />
                  </div>
                </Show>
              </div>
            }
          >
            <For each={groups()}>
              {(group, gi) => (
                <section data-group={group.title} aria-label={group.title} class="flex flex-col gap-1.5">
                  <div class="flex h-8 items-center gap-2 px-1">
                    <h2 class="text-[13px] font-semibold text-foreground">{group.title}</h2>
                    <span class="text-[12px] tabular-nums text-muted-foreground">{group.items.length}</span>
                    <span class="flex-1" />
                    <Show when={groups().findIndex((g) => g.kind === group.kind) === gi()}>
                      <NewActions kind={group.kind} />
                    </Show>
                  </div>
                  <ul class="flex flex-col overflow-hidden rounded-lg border border-hairline bg-layer-1">
                    <For each={group.items}>
                      {(item) => (
                        <li
                          data-item={item.key}
                          data-selected={isSelected(item) ? "" : undefined}
                          class={cn(
                            "group flex min-h-14 items-center gap-3 border-b border-hairline px-3 py-2 last:border-b-0 hover:bg-hover/50",
                            isSelected(item) && "bg-hover",
                          )}
                        >
                          <span class={cn("flex size-8 shrink-0 items-center justify-center rounded-md border border-hairline", TILE[item.kind].tone)}>
                            {TILE[item.kind].icon({ size: 15 })}
                          </span>
                          <button
                            type="button"
                            class="flex min-w-0 flex-1 flex-col items-start text-start focus-visible:outline-none"
                            onClick={() => show(item)}
                          >
                            <span class="max-w-full truncate text-[13px] font-medium text-foreground">{item.name}</span>
                            <Show
                              when={item.error}
                              fallback={
                                <Show when={item.description}>
                                  <span class="max-w-full truncate text-[12px] text-muted-foreground">{item.description}</span>
                                </Show>
                              }
                            >
                              <span data-item-error class="max-w-full truncate text-[12px] text-danger">
                                {item.error}
                              </span>
                            </Show>
                          </button>
                          <Show when={item.status && item.kind !== "skills"}>
                            <span class="flex shrink-0 items-center gap-1.5 text-[12px] text-muted-foreground">
                              <span class={cn("size-1.5 rounded-full", statusTone(item.status))} aria-hidden="true" />
                              {item.status}
                            </span>
                          </Show>
                          <Show when={item.mcp?.auth === "required"}>
                            <Button variant="outline" size="sm" onClick={() => void signIn(item.name)}>
                              Sign in
                            </Button>
                          </Show>
                          <Show when={item.enabled !== undefined}>
                            <Switch
                              aria-label={`Enable ${item.name}`}
                              checked={enabledOf(item)}
                              disabled={busy() === item.key}
                              onChange={(on) => void toggle(item, on)}
                            />
                          </Show>
                          <DropdownMenu>
                            <DropdownMenuTrigger
                              aria-label={`More actions for ${item.name}`}
                              class="inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                            >
                              <Ellipsis size={15} />
                            </DropdownMenuTrigger>
                            <DropdownMenuContent class="w-48">
                              <DropdownMenuItem onSelect={() => show(item)}>Details</DropdownMenuItem>
                              <Show when={item.skill?.path}>
                                <DropdownMenuItem onSelect={() => void copy(item.skill!.path)}>Copy path</DropdownMenuItem>
                              </Show>
                              <Show when={item.kind === "mcp" && item.enabled}>
                                <Show
                                  when={item.status === "connected"}
                                  fallback={<DropdownMenuItem onSelect={() => void run(item.key, () => api.mcp.connect(item.name))}>Connect</DropdownMenuItem>}
                                >
                                  <DropdownMenuItem onSelect={() => void run(item.key, () => api.mcp.disconnect(item.name))}>Disconnect</DropdownMenuItem>
                                </Show>
                              </Show>
                              <Show when={item.kind === "mcp" || item.kind === "plugins"}>
                                <DropdownMenuSeparator />
                                <DropdownMenuItem class="text-danger" onSelect={() => setRemoving(item)}>
                                  Remove
                                </DropdownMenuItem>
                              </Show>
                            </DropdownMenuContent>
                          </DropdownMenu>
                        </li>
                      )}
                    </For>
                  </ul>
                </section>
              )}
            </For>
          </Show>
        </Show>
      </div>

      <ItemDialog item={viewing()} onClose={() => setViewing(null)} />
      <McpDialog
        server={mcpServer()}
        onClose={() => setMcpOpen(null)}
        onRetry={async (name) => {
          await api.mcp.connect(name);
          reload();
        }}
      />
      <Dialog open={removing() !== null} onOpenChange={(open) => !open && setRemoving(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Remove {removing()?.name}?</DialogTitle>
            <DialogDescription>
              {removing()?.kind === "mcp" ? "The server is stopped and removed from the config." : "The plugin is stopped and removed from the config."}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setRemoving(null)}>
              Cancel
            </Button>
            <Button variant="destructive" disabled={busy() !== null} onClick={() => removing() && void remove(removing()!)}>
              Remove
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <NewDialog
        kind={creating()}
        onClose={() => setCreating(null)}
        onCreateSkill={async (name, scope) => {
          const info = await api.skill.create({ name, scope });
          toast.success(`Created ${info.name}`);
          setCreating(null);
          setParams({ tab: "skills" });
          reload();
          show({ kind: "skills", key: `skill:${info.name}`, name: info.name, description: info.description, scope: skillScope(info), enabled: info.enabled, skill: info }, true);
        }}
        onCreateMcp={async (values) => {
          await api.mcp.create(mcpCreateBody(values));
          toast.success(`Added ${values.name.trim()}`);
          setCreating(null);
          reload();
        }}
      />
    </div>
  );
}

const list = (xs: readonly string[] | null | undefined) => (xs?.length ? xs.map((x) => `\`${x}\``).join(", ") : "none");
/** What the dock shows for an item: a skill's body, or a short markdown summary of the others. */
export function previewOf(item: Item): Preview {
  if (item.skill) return { title: item.name, path: item.skill.path, body: item.skill.content || item.skill.description, skill: item.skill.name };
  if (item.error && item.kind === "skills") return { title: item.name, path: item.description, body: item.error, plain: true };
  const p = item.plugin;
  const lines = [`# ${item.name}`, "", `**${item.scope}**`];
  if (item.description) lines.push("", item.description);
  if (item.error) lines.push("", `> ${item.error}`);
  if (p) {
    lines.push("", `- Status: ${p.status}`, `- Tools: ${list(p.tools)}`, `- Hooks: ${list(p.hooks)}`, `- Model providers: ${list(p.providers)}`, `- Restarts: ${p.restarts}`);
  }
  return { title: item.name, path: item.kind === "rules" ? item.name : undefined, body: lines.join("\n") };
}

/** Read-only details of a non-MCP item; skill bodies are shown as text. */
function ItemDialog(props: { item: Item | null; onClose: () => void }) {
  const i = () => props.item;
  return (
    <Dialog open={i() !== null} onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent class="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{i()?.name}</DialogTitle>
          <DialogDescription>{i()?.scope}</DialogDescription>
        </DialogHeader>
        <div class="flex max-h-[60vh] flex-col gap-3 overflow-y-auto text-[13px]">
          <Show when={i()?.error}>
            <p role="alert" class="text-danger">
              {i()?.error}
            </p>
          </Show>
          <Show when={i()?.description}>
            <p class="text-muted-foreground">{i()?.description}</p>
          </Show>
          <Show when={i()?.skill?.path}>
            <p class="break-all font-mono text-[12px] text-muted-foreground">{i()?.skill?.path}</p>
          </Show>
          <Show when={i()?.skill?.content}>
            <pre class="whitespace-pre-wrap break-words rounded-md border border-hairline bg-layer-2 p-3 font-mono text-[12px] text-foreground">
              {i()?.skill?.content}
            </pre>
          </Show>
          <Show when={i()?.plugin}>
            {(p) => (
              <dl class="grid grid-cols-[8rem_1fr] gap-x-3 gap-y-1.5">
                <dt class="text-muted-foreground">Status</dt>
                <dd class="text-foreground">{p().status}</dd>
                <dt class="text-muted-foreground">Tools</dt>
                <dd class="font-mono text-foreground">{(p().tools ?? []).join(", ") || "none"}</dd>
                <dt class="text-muted-foreground">Hooks</dt>
                <dd class="font-mono text-foreground">{(p().hooks ?? []).join(", ") || "none"}</dd>
                <dt class="text-muted-foreground">Model providers</dt>
                <dd class="font-mono text-foreground">{(p().providers ?? []).join(", ") || "none"}</dd>
                <dt class="text-muted-foreground">Restarts</dt>
                <dd class="text-foreground">{p().restarts}</dd>
              </dl>
            )}
          </Show>
        </div>
      </DialogContent>
    </Dialog>
  );
}

const PLUGIN_TEMPLATE = `{
  "plugins": {
    "my-plugin": { "command": ["node", "plugin.js"] }
  }
}`;
const COMMAND_TEMPLATE = `---
description: What the command does
---
Do this with $ARGUMENTS.
`;

/** New item: a form for MCP servers, file templates for the kinds that live in files. */
const SKILL_NAME = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

/** Name and folder of a new skill; the dock opens it for editing once created. */
function NewSkillForm(props: { onClose: () => void; onCreate: (name: string, scope: "user" | "project") => Promise<void> }) {
  const [name, setName] = createSignal("");
  const [scope, setScope] = createSignal<"user" | "project">("user");
  const [error, setError] = createSignal<string>();
  const [saving, setSaving] = createSignal(false);
  const submit = async () => {
    const n = name().trim();
    if (!SKILL_NAME.test(n)) return setError("Use letters, digits, dots, dashes or underscores, at most 64 characters.");
    setError(undefined);
    setSaving(true);
    try {
      await props.onCreate(n, scope());
      setName("");
    } catch (e) {
      setError(describeError(e));
    } finally {
      setSaving(false);
    }
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>New skill</DialogTitle>
        <DialogDescription>The skill opens in the panel on the right so you can write it.</DialogDescription>
      </DialogHeader>
      <form
        class="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <Input aria-label="Skill name" placeholder="my-skill" autofocus value={name()} onInput={(e) => setName(e.currentTarget.value)} />
        <div role="radiogroup" aria-label="Save in" class="flex flex-col gap-1.5">
          <For each={[{ id: "user", label: "User", hint: "~/.config/bellu/skills, for every project" }, { id: "project", label: "Project", hint: ".bellu/skills, for this project only" }] as const}>
            {(o) => (
              <button
                type="button"
                role="radio"
                aria-checked={scope() === o.id}
                onClick={() => setScope(o.id)}
                class={cn(
                  "flex items-center gap-2 rounded-md border px-2.5 py-1.5 text-start text-[13px] transition-colors duration-120",
                  scope() === o.id ? "border-hairline-strong bg-layer-3 text-foreground" : "border-hairline text-muted-foreground hover:bg-hover",
                )}
              >
                <span class="font-medium">{o.label}</span>
                <span class="min-w-0 truncate font-mono text-[12px] text-muted-foreground">{o.hint}</span>
              </button>
            )}
          </For>
        </div>
        <Show when={error()}>
          <p role="alert" class="text-[12px] text-danger">
            {error()}
          </p>
        </Show>
        <DialogFooter>
          <A href="/settings/skills" class="me-auto inline-flex h-8 items-center gap-1 rounded-md px-2 text-[13px] text-muted-foreground hover:bg-hover hover:text-foreground">
            Install from a skill index <ArrowUpRight size={13} />
          </A>
          <Button type="button" variant="outline" onClick={() => props.onClose()}>
            Cancel
          </Button>
          <Button type="submit" disabled={saving()}>
            Create skill
          </Button>
        </DialogFooter>
      </form>
    </>
  );
}

function NewDialog(props: {
  kind: ItemKind | null;
  onClose: () => void;
  onCreateMcp: (values: McpFormValues) => Promise<void>;
  onCreateSkill: (name: string, scope: "user" | "project") => Promise<void>;
}) {
  const [values, setValues] = createSignal<McpFormValues>({ name: "", type: "local", command: "", url: "" });
  const [error, setError] = createSignal<string>();
  const [saving, setSaving] = createSignal(false);
  const set = (k: keyof McpFormValues, v: string) => setValues((x) => ({ ...x, [k]: v }));
  const submit = async () => {
    const bad = validateMcpForm(values());
    setError(bad);
    if (bad) return;
    setSaving(true);
    try {
      await props.onCreateMcp(values());
      setValues({ name: "", type: "local", command: "", url: "" });
    } catch (e) {
      setError(describeError(e));
    } finally {
      setSaving(false);
    }
  };
  const Template = (p: { path: string; text: string }) => (
    <div class="flex flex-col gap-1.5">
      <p class="font-mono text-[12px] text-muted-foreground">{p.path}</p>
      <pre class="whitespace-pre-wrap rounded-md border border-hairline bg-layer-2 p-3 font-mono text-[12px] text-foreground">{p.text}</pre>
    </div>
  );
  return (
    <Dialog open={props.kind !== null} onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent>
        <Pick>
          <Match when={props.kind === "mcp"}>
            <DialogHeader>
              <DialogTitle>Add MCP server</DialogTitle>
              <DialogDescription>A local server runs a command; a remote server is reached by URL.</DialogDescription>
            </DialogHeader>
            <form
              class="flex flex-col gap-3"
              onSubmit={(e) => {
                e.preventDefault();
                void submit();
              }}
            >
              <Input aria-label="Name" placeholder="Name" value={values().name} onInput={(e) => set("name", e.currentTarget.value)} />
              <div role="radiogroup" aria-label="Type" class="flex gap-1.5">
                <For each={["local", "remote"]}>
                  {(t) => (
                    <button
                      type="button"
                      role="radio"
                      aria-checked={values().type === t}
                      onClick={() => set("type", t)}
                      class={cn(
                        "h-7 rounded-md border px-2.5 text-[12px] capitalize transition-colors duration-120",
                        values().type === t ? "border-hairline-strong bg-layer-3 text-foreground" : "border-hairline text-muted-foreground hover:bg-hover",
                      )}
                    >
                      {t}
                    </button>
                  )}
                </For>
              </div>
              <Show
                when={values().type === "local"}
                fallback={<Input aria-label="URL" placeholder="https://example.com/mcp" value={values().url} onInput={(e) => set("url", e.currentTarget.value)} />}
              >
                <Input aria-label="Command" placeholder="npx -y @scope/server" value={values().command} onInput={(e) => set("command", e.currentTarget.value)} />
              </Show>
              <Show when={error()}>
                <p role="alert" class="text-[12px] text-danger">
                  {error()}
                </p>
              </Show>
              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => props.onClose()}>
                  Cancel
                </Button>
                <Button type="submit" disabled={saving()}>
                  Add server
                </Button>
              </DialogFooter>
            </form>
          </Match>
          <Match when={props.kind === "skills"}>
            <NewSkillForm onClose={props.onClose} onCreate={props.onCreateSkill} />
          </Match>
          <Match when={props.kind === "plugins"}>
            <DialogHeader>
              <DialogTitle>New plugin</DialogTitle>
              <DialogDescription>Add the program that runs the plugin to the config.</DialogDescription>
            </DialogHeader>
            <Template path=".bellu/bellu.jsonc" text={PLUGIN_TEMPLATE} />
          </Match>
          <Match when={props.kind === "commands"}>
            <DialogHeader>
              <DialogTitle>New command</DialogTitle>
              <DialogDescription>The file name is the command name; run it with /my-command in the composer.</DialogDescription>
            </DialogHeader>
            <Template path=".bellu/commands/my-command.md" text={COMMAND_TEMPLATE} />
          </Match>
        </Pick>
      </DialogContent>
    </Dialog>
  );
}
