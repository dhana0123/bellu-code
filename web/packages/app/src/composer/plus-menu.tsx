import type { McpStatus, SkillInfo } from "@bellucode/client";
import { cn, IconTile, Switch, toast } from "@bellucode/ui";
import { A } from "@solidjs/router";
import { ArrowLeft, ArrowUpRight, Cable, Check, ChevronRight, LayoutGrid, Paperclip, Puzzle, Sparkles } from "lucide-solid";
import { createMemo, createSignal, For, onMount, Show, type JSX } from "solid-js";
import type { BelluClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { AgentIcon, agentLabel } from "./agent-icon";
import type { ComposerOptions } from "./options";

/** Skills listed on the main view while the search is empty; the rest sit behind "All skills". */
const SKILLS_INLINE = 5;
/** Width (px) of the side panel with all skills, and its gap to the menu. */
const FLYOUT_WIDTH = 320;
const FLYOUT_GAP = 8;

/** One MCP server row: its config name, whether config enables it, and its live status. */
export interface McpRow {
  name: string;
  enabled: boolean;
  status?: string;
  error?: string;
}

/** Servers from the config (enabled flag) joined with the live status list. Sorted by name. */
export function mcpRows(config: Record<string, { enabled?: boolean | null }> | undefined, live: readonly McpStatus[]): McpRow[] {
  const rows = new Map<string, McpRow>();
  for (const [name, server] of Object.entries(config ?? {})) rows.set(name, { name, enabled: server?.enabled !== false });
  for (const s of live) rows.set(s.name, { ...(rows.get(s.name) ?? { name: s.name, enabled: true }), status: s.status, error: s.error });
  return [...rows.values()].sort((a, b) => a.name.localeCompare(b.name));
}

/** Case-insensitive match of a query against any of the given fields. */
export function matches(query: string, ...fields: (string | undefined)[]): boolean {
  const q = query.trim().toLowerCase();
  return q === "" || fields.some((f) => f?.toLowerCase().includes(q));
}

/** The prompt text an attached file becomes: a header line and a fenced block. */
export function attachmentText(name: string, content: string): string {
  const fence = content.includes("```") ? "~~~~" : "```";
  return `File ${name}:\n${fence}\n${content.replace(/\n$/, "")}\n${fence}`;
}

const ROW =
  "flex h-8 w-full min-w-0 items-center gap-2 rounded-md px-2 text-start text-[13px] leading-4 text-foreground outline-none " +
  "transition-colors duration-120 hover:bg-hover focus-visible:bg-hover data-[active]:bg-hover";
const SEARCH =
  "h-8 w-full min-w-0 bg-transparent px-2 text-[13px] leading-4 text-foreground outline-none placeholder:text-muted-foreground";

/** A skill's mark: a sparkle (a puzzle piece for a plugin's skill) on the neutral tile, the same for every skill. */
export function skillIcon(skill: Pick<SkillInfo, "name" | "plugin">): JSX.Element {
  return <IconTile hue="grey">{skill.plugin ? <Puzzle size={12} /> : <Sparkles size={12} />}</IconTile>;
}

function statusDot(row: McpRow) {
  const tone = !row.enabled ? "bg-fg-faint" : row.status === "connected" ? "bg-success" : row.status === "failed" ? "bg-danger" : "bg-warning";
  const label = !row.enabled ? "off" : row.status ?? "pending";
  return <span aria-label={label} title={row.error || label} class={cn("size-1.5 shrink-0 rounded-full", tone)} />;
}

/**
 * Panel behind the composer's plus button: pick an agent, use a skill, attach a text file,
 * and switch MCP servers on or off. `close` closes the surrounding popover.
 */
export function PlusMenu(props: {
  client: BelluClient;
  options: ComposerOptions;
  close: () => void;
  /** Receives the files picked with Attach; the prompt box shows them as attachment chips. */
  onFiles?: (files: File[]) => void;
  /** Puts text at the start of the prompt box, e.g. a skill request. */
  onInsert?: (text: string) => void;
}) {
  const [view, setView] = createSignal<"main" | "mcp">("main");
  // The side panel with every skill, opened from the "All skills" row.
  const [flyout, setFlyout] = createSignal(false);
  const [skillQuery, setSkillQuery] = createSignal("");
  // Where the side panel fits: beside the menu on the right, else on its left, else over the menu.
  const [side, setSide] = createSignal<"right" | "left" | "over">("right");
  let root: HTMLDivElement | undefined;
  const placeFlyout = () => {
    if (!root) return;
    const box = root.getBoundingClientRect();
    const need = FLYOUT_WIDTH + FLYOUT_GAP;
    setSide(box.right + need <= window.innerWidth - 8 ? "right" : box.left - need >= 8 ? "left" : "over");
  };
  const [query, setQuery] = createSignal("");
  const [skills, setSkills] = createSignal<SkillInfo[]>([]);
  const [servers, setServers] = createSignal<McpRow[]>([]);
  const [saving, setSaving] = createSignal<string | null>(null);
  let file: HTMLInputElement | undefined;

  const loadServers = async () => {
    const [config, live] = await Promise.all([props.client.config.get().catch(() => undefined), props.client.mcp.list().catch(() => undefined)]);
    setServers(mcpRows(config?.mcp as Record<string, { enabled?: boolean }> | undefined, live?.data ?? []));
  };
  onMount(() => {
    props.client.skill.list().then((r) => setSkills(r.skills ?? []), () => {});
    void loadServers();
  });

  const agents = createMemo(() => props.options.agents().filter((a) => matches(query(), a.name, a.description)));
  const enabledSkills = createMemo(() => skills().filter((s) => s.enabled !== false));
  const matchedSkills = createMemo(() => enabledSkills().filter((s) => matches(query(), s.name, s.description, s.plugin)));
  const flyoutSkills = createMemo(() => enabledSkills().filter((s) => matches(skillQuery(), s.name, s.description, s.plugin)));
  const skillCount = () => enabledSkills().length;
  // Searching lists every match; with no query only the first few show, so a long list cannot fill the menu.
  const shownSkills = createMemo(() => (query().trim() === "" ? matchedSkills().slice(0, SKILLS_INLINE) : matchedSkills()));
  const hiddenSkills = () => (query().trim() === "" ? Math.max(0, matchedSkills().length - SKILLS_INLINE) : 0);
  const shownServers = createMemo(() => servers().filter((s) => matches(query(), s.name)));
  const open = (next: "main" | "mcp") => {
    setQuery("");
    setSkillQuery("");
    setFlyout(false);
    setView(next);
  };

  const toggle = async (row: McpRow, enabled: boolean) => {
    if (saving()) return;
    setSaving(row.name);
    setServers((all) => all.map((s) => (s.name === row.name ? { ...s, enabled } : s)));
    try {
      await props.client.config.update({ mcp: { [row.name]: { enabled } } });
      await loadServers();
    } catch (e) {
      setServers((all) => all.map((s) => (s.name === row.name ? { ...s, enabled: !enabled } : s)));
      toast.error(describeError(e));
    } finally {
      setSaving(null);
    }
  };

  const skillRow = (s: SkillInfo) => (
    <button
      type="button"
      data-plus-skill={s.name}
      class={ROW}
      onClick={() => {
        // A leading /name runs the skill through session.skill on send.
        props.onInsert?.(`/${s.name} `);
        props.close();
      }}
    >
      {skillIcon(s)}
      <span class="shrink-0 font-medium">{s.name}</span>
      <span class="min-w-0 flex-1 truncate text-muted-foreground">{s.description}</span>
    </button>
  );

  const attach = (files: FileList | null) => {
    const picked = Array.from(files ?? []);
    if (picked.length > 0) props.onFiles?.(picked);
    if (file) file.value = "";
    props.close();
  };

  return (
    <div ref={root} data-component="plus-menu" class={cn("relative flex flex-col", view() === "mcp" && "max-h-80")}>
      <Show
        when={view() === "mcp"}
        fallback={
          <>
            <input
              autofocus
              aria-label="Search agents, skills and tools"
              placeholder="Search agents, skills and tools…"
              value={query()}
              onInput={(e) => setQuery(e.currentTarget.value)}
              class={SEARCH}
            />
            <div class="min-h-0 overflow-y-auto">
              <Show when={agents().length > 0}>
                <p class="px-2 pt-2 pb-1 text-[11px] leading-4 text-muted-foreground">Agents</p>
                <For each={agents()}>
                  {(a) => (
                    <button
                      type="button"
                      data-plus-agent={a.name}
                      class={ROW}
                      onClick={() => {
                        props.options.setAgent(props.options.agent() === a.name ? "" : a.name);
                        props.close();
                      }}
                    >
                      <AgentIcon name={a.name} />
                      <span class="shrink-0 font-medium">{agentLabel(a)}</span>
                      <span class="min-w-0 flex-1 truncate text-muted-foreground">{a.description}</span>
                      <Show when={props.options.agent() === a.name}>
                        <Check size={13} class="shrink-0 text-foreground" />
                      </Show>
                    </button>
                  )}
                </For>
              </Show>
              <Show when={shownSkills().length > 0 && props.onInsert}>
                <p class="px-2 pt-2 pb-1 text-[11px] leading-4 text-muted-foreground">Skills</p>
                <For each={shownSkills()}>{(s) => skillRow(s)}</For>
                <Show when={hiddenSkills() > 0}>
                  <button
                    type="button"
                    data-plus-all-skills
                    aria-expanded={flyout()}
                    class={cn(ROW, flyout() && "bg-hover")}
                    onClick={() => {
                      placeFlyout();
                      setFlyout(!flyout());
                    }}
                    onMouseEnter={() => {
                      placeFlyout();
                      setFlyout(true);
                    }}
                    onKeyDown={(e) => {
                      if (e.key === "ArrowRight") {
                        placeFlyout();
                        setFlyout(true);
                      }
                    }}
                  >
                    <IconTile hue="grey">
                      <LayoutGrid size={12} />
                    </IconTile>
                    <span class="flex-1">All skills</span>
                    <span class="text-[12px] text-muted-foreground">{skillCount()}</span>
                    <ChevronRight size={14} class="shrink-0 text-icon-muted" />
                  </button>
                </Show>
              </Show>
              <div role="separator" class="mx-2 my-1.5 h-px bg-hairline" />
              <Show when={props.onFiles}>
                <button type="button" data-plus-attach class={ROW} onClick={() => file?.click()}>
                  <IconTile hue="grey">
                    <Paperclip size={12} />
                  </IconTile>
                  <span class="flex-1">Attach file</span>
                </button>
                <input ref={file} type="file" multiple class="hidden" aria-hidden="true" tabindex="-1" onChange={(e) => attach(e.currentTarget.files)} />
              </Show>
              <button type="button" data-plus-mcp class={ROW} onClick={() => open("mcp")}>
                <IconTile hue="grey">
                  <Cable size={12} />
                </IconTile>
                <span class="flex-1">MCP servers</span>
                <span class="text-[12px] text-muted-foreground">{servers().filter((s) => s.enabled).length || ""}</span>
                <ChevronRight size={14} class="shrink-0 text-icon-muted" />
              </button>
              <A href="/customize?tab=plugins" data-plus-plugins class={ROW} onClick={() => props.close()}>
                <IconTile hue="grey">
                  <Puzzle size={12} />
                </IconTile>
                <span class="flex-1">Plugins</span>
                <ArrowUpRight size={12} class="shrink-0 text-icon-muted" />
              </A>
              <A href="/customize?tab=skills" data-plus-skills-settings class={ROW} onClick={() => props.close()}>
                <IconTile hue="grey">
                  <Sparkles size={12} />
                </IconTile>
                <span class="flex-1">Manage skills</span>
                <ArrowUpRight size={12} class="shrink-0 text-icon-muted" />
              </A>
            </div>
          </>
        }
      >
        <div class="flex items-center gap-1">
          <button type="button" aria-label="Back" onClick={() => open("main")} class="inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
            <ArrowLeft size={14} />
          </button>
          <input
            autofocus
            aria-label="Search MCP servers"
            placeholder="Search MCP servers…"
            value={query()}
            onInput={(e) => setQuery(e.currentTarget.value)}
            class={SEARCH}
          />
          <A
            href="/customize?tab=mcp"
            onClick={() => props.close()}
            class="inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground"
          >
            Manage <ArrowUpRight size={12} />
          </A>
        </div>
        <div class="min-h-0 overflow-y-auto pt-1">
          <Show when={shownServers().length > 0} fallback={<p class="px-2 py-3 text-[13px] text-muted-foreground">No MCP servers configured.</p>}>
            <For each={shownServers()}>
              {(row) => (
                <div data-plus-server={row.name} class="flex h-8 items-center gap-2 rounded-md px-2 text-[13px] leading-4 hover:bg-hover">
                  <IconTile hue="grey">
                    <Cable size={12} />
                  </IconTile>
                  <span class="min-w-0 flex-1 truncate text-foreground">{row.name}</span>
                  {statusDot(row)}
                  <Switch aria-label={`Use ${row.name}`} checked={row.enabled} disabled={saving() === row.name} onChange={(v) => void toggle(row, v)} />
                </div>
              )}
            </For>
          </Show>
        </div>
      </Show>
      <Show when={flyout() && hiddenSkills() > 0 && view() === "main"}>
        <div
          data-plus-skills-flyout
          role="dialog"
          aria-label="All skills"
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              e.preventDefault();
              e.stopPropagation();
              setFlyout(false);
            }
          }}
          data-side={side()}
          class={cn(
            "absolute top-0 z-10 flex flex-col rounded-lg border border-hairline bg-layer-2 p-1 text-foreground shadow-float",
            side() === "over" ? "inset-0 max-h-none" : "max-h-[min(20rem,var(--kb-popper-available-height,20rem))] w-80",
            side() === "right" && "left-full ml-2",
            side() === "left" && "right-full mr-2",
          )}
        >
          <div class="flex items-center gap-1">
            <input
              autofocus
              aria-label="Search skills"
              placeholder={`Search ${skillCount()} skills…`}
              value={skillQuery()}
              onInput={(e) => setSkillQuery(e.currentTarget.value)}
              class={SEARCH}
            />
            <Show when={side() === "over"}>
            <button
              type="button"
              aria-label="Close all skills"
              onClick={() => setFlyout(false)}
              class="inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring "
            >
              <ArrowLeft size={14} />
            </button>
            </Show>
            <A
              href="/customize?tab=skills"
              onClick={() => props.close()}
              class="inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground"
            >
              Manage <ArrowUpRight size={12} />
            </A>
          </div>
          <div role="separator" class="mx-1 my-1 h-px shrink-0 bg-hairline" />
          <div class="min-h-0 flex-1 overflow-y-auto">
            <Show when={flyoutSkills().length > 0} fallback={<p class="px-2 py-3 text-[13px] text-muted-foreground">No skill matches.</p>}>
              <For each={flyoutSkills()}>{(s) => skillRow(s)}</For>
            </Show>
          </div>
        </div>
      </Show>
    </div>
  );
}