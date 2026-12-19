import type { AgentEntry, CommandInfo, McpStatus, PluginStatus, SkillInfo } from "@bellucode/client";

/** The filter chips of the Customize page, in display order. */
export const TABS = [
  { id: "all", label: "All" },
  { id: "plugins", label: "Plugins" },
  { id: "mcp", label: "MCPs" },
  { id: "skills", label: "Skills" },
  { id: "subagents", label: "Subagents" },
  { id: "rules", label: "Rules" },
  { id: "commands", label: "Commands" },
  { id: "hooks", label: "Hooks" },
] as const;
export type TabId = (typeof TABS)[number]["id"];
export type ItemKind = Exclude<TabId, "all">;
export const parseTab = (value: string | undefined): TabId => TABS.find((t) => t.id === value)?.id ?? "all";
const KIND_LABEL: Record<ItemKind, string> = {
  plugins: "Plugins",
  mcp: "MCP servers",
  skills: "Skills",
  subagents: "Subagents",
  rules: "Rules",
  commands: "Commands",
  hooks: "Hooks",
};

/** One row of the Customize page. */
export interface Item {
  kind: ItemKind;
  /** Unique within the page */
  key: string;
  name: string;
  description?: string;
  /** Shown in place of the description, in the danger colour */
  error?: string;
  /** Where the item is defined, e.g. User, Project, Built-in */
  scope: string;
  /** Present when the item can be switched on and off */
  enabled?: boolean;
  /** Live state such as connected, failed or running */
  status?: string;
  skill?: SkillInfo;
  mcp?: McpStatus;
  plugin?: PluginStatus;
}

export interface Sources {
  skills?: { skills: SkillInfo[] | null; warnings: { path: string; message: string }[] | null };
  mcp?: McpStatus[];
  /** The `mcp` map of the config: enabled flags and servers that have no live status yet */
  mcpConfig?: Record<string, { enabled?: boolean | null } | undefined>;
  plugins?: PluginStatus[];
  pluginConfig?: Record<string, { enabled?: boolean | null } | undefined>;
  agents?: AgentEntry[];
  commands?: CommandInfo[];
  instructions?: string[];
}

const SKILL_SCOPE: Record<string, string> = {
  builtin: "Built-in",
  cache: "Installed",
  global: "User",
  project: "Project",
  config: "Config folders",
};
/** Scope of a skill: its folder kind, or the plugin that declared it. */
export function skillScope(s: Pick<SkillInfo, "source" | "plugin">): string {
  if (s.source === "plugin") return s.plugin ? `Plugin · ${s.plugin}` : "Plugin";
  return SKILL_SCOPE[s.source] ?? s.source;
}
/** The folder name a skill file belongs to: the parent of SKILL.md, or a loose file's base name. */
export function skillFileName(path: string): string {
  const parts = path.split(/[\\/]/).filter(Boolean);
  const file = parts.at(-1) ?? path;
  return file === "SKILL.md" ? (parts.at(-2) ?? file) : file.replace(/\.md$/, "");
}
const COMMAND_SCOPE: Record<string, string> = { builtin: "Built-in", file: "Command files", config: "Config" };

/** Every item the sources describe. Skills and MCP prompts are listed under Skills and MCP, not again under Commands. */
export function buildItems(src: Sources): Item[] {
  const items: Item[] = [];
  for (const s of src.skills?.skills ?? []) {
    items.push({ kind: "skills", key: `skill:${s.name}`, name: s.name, description: s.description, scope: skillScope(s), enabled: s.enabled, skill: s });
  }
  for (const w of src.skills?.warnings ?? []) {
    items.push({ kind: "skills", key: `skill-error:${w.path}`, name: skillFileName(w.path), error: `Error parsing skill: ${w.message}`, scope: "Needs attention", description: w.path });
  }
  const live = new Map((src.mcp ?? []).map((m) => [m.name, m]));
  const mcpNames = new Set([...Object.keys(src.mcpConfig ?? {}), ...live.keys()]);
  for (const name of mcpNames) {
    const m = live.get(name);
    const enabled = src.mcpConfig?.[name]?.enabled !== false;
    items.push({
      kind: "mcp",
      key: `mcp:${name}`,
      name,
      description: m ? `${m.tools} ${m.tools === 1 ? "tool" : "tools"}` : undefined,
      error: enabled && m?.status === "failed" ? (m.error ?? "Failed to connect") : undefined,
      scope: "Servers",
      enabled,
      status: enabled ? (m?.status ?? "pending") : "disabled",
      mcp: m,
    });
  }
  const plugins = new Map((src.plugins ?? []).map((p) => [p.name, p]));
  const pluginNames = new Set([...Object.keys(src.pluginConfig ?? {}), ...plugins.keys()]);
  for (const name of pluginNames) {
    const p = plugins.get(name);
    const adds = [
      ...(p?.tools?.length ? [`${p.tools.length} ${p.tools.length === 1 ? "tool" : "tools"}`] : []),
      ...(p?.hooks?.length ? [`${p.hooks.length} ${p.hooks.length === 1 ? "hook" : "hooks"}`] : []),
    ];
    items.push({
      kind: "plugins",
      key: `plugin:${name}`,
      name,
      description: adds.join(" · ") || undefined,
      error: p?.status === "failed" ? (p.error ?? "Failed to start") : undefined,
      scope: "Configured",
      enabled: src.pluginConfig?.[name]?.enabled !== false && p?.status !== "disabled",
      status: p?.status,
      plugin: p,
    });
    for (const hook of p?.hooks ?? []) {
      items.push({ kind: "hooks", key: `hook:${name}:${hook}`, name: hook, description: `From plugin ${name}`, scope: `Plugin · ${name}` });
    }
  }
  for (const a of src.agents ?? []) {
    if (a.hidden || (a.mode !== "subagent" && a.mode !== "all")) continue;
    items.push({ kind: "subagents", key: `agent:${a.name}`, name: a.name, description: a.description, scope: a.builtin ? "Built-in" : "User" });
  }
  for (const c of src.commands ?? []) {
    if (c.source === "skill" || c.source === "mcp") continue;
    items.push({
      kind: "commands",
      key: `command:${c.name}`,
      name: `/${c.name}`,
      description: [c.description, c.hint].filter(Boolean).join(" · ") || undefined,
      scope: COMMAND_SCOPE[c.source] ?? c.source,
    });
  }
  for (const path of src.instructions ?? []) {
    items.push({ kind: "rules", key: `rule:${path}`, name: path, description: "Instruction file from the config", scope: "Config" });
  }
  return items;
}

/** Items of a tab whose name, description, error or scope contains the query (case-insensitive). */
export function filterItems(items: readonly Item[], tab: TabId, query: string): Item[] {
  const q = query.trim().toLowerCase();
  return items.filter(
    (i) => (tab === "all" || i.kind === tab) && (q === "" || [i.name, i.description, i.error, i.scope].some((f) => f?.toLowerCase().includes(q))),
  );
}

const KIND_ORDER: ItemKind[] = ["plugins", "mcp", "skills", "subagents", "rules", "commands", "hooks"];
const SCOPE_ORDER = ["Needs attention", "Project", "User", "Installed", "Config folders", "Configured", "Servers", "Config", "Command files", "Built-in"];
const scopeRank = (s: string) => {
  const i = SCOPE_ORDER.indexOf(s);
  return i < 0 ? SCOPE_ORDER.length - 1 : i; // plugin scopes sit just before Built-in
};

export interface Group {
  /** Heading, e.g. "User" in a single-kind tab or "Skills · User" under All */
  title: string;
  kind: ItemKind;
  items: Item[];
}
/** Groups items by kind and scope, kinds in tab order, items sorted by name within a group. */
export function groupItems(items: readonly Item[], tab: TabId): Group[] {
  const groups = new Map<string, Group>();
  for (const i of items) {
    const id = `${i.kind}\u0000${i.scope}`;
    let g = groups.get(id);
    if (!g) groups.set(id, (g = { title: tab === "all" ? `${KIND_LABEL[i.kind]} · ${i.scope}` : i.scope, kind: i.kind, items: [] }));
    g.items.push(i);
  }
  const scopeOf = (g: Group) => g.items[0]!.scope;
  return [...groups.values()]
    .map((g) => ({ ...g, items: [...g.items].sort((a, b) => a.name.localeCompare(b.name)) }))
    .sort(
      (a, b) =>
        KIND_ORDER.indexOf(a.kind) - KIND_ORDER.indexOf(b.kind) || scopeRank(scopeOf(a)) - scopeRank(scopeOf(b)) || scopeOf(a).localeCompare(scopeOf(b)),
    );
}

/** Kinds whose section offers a New action. */
export const CREATABLE: ReadonlySet<ItemKind> = new Set(["mcp", "skills", "plugins", "commands"]);
