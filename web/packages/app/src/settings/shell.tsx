import { cn } from "@bellucode/ui";
import { useLocation, useNavigate, useParams } from "@solidjs/router";
import { ArrowLeft, Blocks, Boxes, Cable, FolderGit2, KeyRound, Network, Palette, Puzzle, Search, Settings2, ShieldCheck, Sparkles } from "lucide-solid";
import { createSignal, For, Match, Switch, type Component } from "solid-js";
import type { SettingsApi } from "./api";
import { SettingsAccount } from "./account";
import { AppearancePage } from "./appearance";
import { ApprovalsPage } from "./approvals";
import { GeneralPage } from "./general";
import { KnowledgeGraphPage } from "./knowledge-graph";
import { McpPage } from "./mcp";
import { ModelsPage } from "./models";
import { PluginsPage } from "./plugins";
import { ProjectsPage } from "./projects";
import { ProvidersPage } from "./providers";
import { returnTarget } from "./return-to";
import { SkillsPage } from "./skills";

/** Settings pages in navigation order. */
export const SETTINGS_PAGES = [
  { id: "general", label: "General", icon: Settings2, keywords: "default model agent compaction codemode formatters web search" },
  { id: "appearance", label: "Appearance", icon: Palette, keywords: "theme dark light" },
  { id: "models", label: "Models", icon: Boxes, keywords: "model picker subagent" },
  { id: "providers", label: "Providers", icon: KeyRound, keywords: "api key credentials" },
  { id: "knowledge-graph", label: "Security knowledge graph", icon: Network, keywords: "bellu intel graph own server self-hosted vulnerabilities cve sign in" },
  { id: "projects", label: "Projects", icon: FolderGit2, keywords: "folders repositories workspaces" },
  { id: "mcp", label: "MCP", icon: Cable, keywords: "servers tools" },
  { id: "plugins", label: "Plugins", icon: Puzzle, keywords: "extensions hooks" },
  { id: "skills", label: "Skills", icon: Sparkles, keywords: "instructions" },
  { id: "approvals", label: "Saved approvals", icon: ShieldCheck, keywords: "permissions rules allow" },
] as const satisfies readonly { id: string; label: string; icon: Component<{ size?: number; class?: string }>; keywords: string }[];

export type SettingsPageId = (typeof SETTINGS_PAGES)[number]["id"];

export const parsePage = (value: string | undefined): SettingsPageId =>
  SETTINGS_PAGES.find((page) => page.id === value)?.id ?? "general";

/** Pages whose label or keywords contain every word of the query. */
export function filterPages(query: string) {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return SETTINGS_PAGES.filter((p) => words.every((w) => `${p.label} ${p.keywords}`.toLowerCase().includes(w)));
}

/** Sidebar of the settings screen: back to the app, a page search, and the pages. */
export function SettingsNav() {
  const navigate = useNavigate();
  const location = useLocation();
  const [query, setQuery] = createSignal("");
  const current = () => parsePage(location.pathname.split("/")[2]);
  return (
    <nav aria-label="Settings" data-settings-nav class="flex h-full w-full flex-col gap-2 px-2 py-3">
      <button
        type="button"
        onClick={() => navigate(returnTarget())}
        class="inline-flex h-7 items-center gap-2 self-start rounded-md px-2 text-[13px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground"
      >
        <ArrowLeft size={14} /> Back
      </button>
      <label class="flex h-8 items-center gap-2 rounded-md border border-hairline bg-layer-1 px-2.5 focus-within:ring-2 focus-within:ring-ring">
        <Search size={13} class="shrink-0 text-icon-muted" />
        <input
          aria-label="Search settings"
          value={query()}
          onInput={(e) => setQuery(e.currentTarget.value)}
          onKeyDown={(e) => {
            const first = filterPages(query())[0];
            if (e.key === "Enter" && first) navigate(`/settings/${first.id}`);
          }}
          placeholder="Search settings"
          class="min-w-0 flex-1 bg-transparent text-[13px] leading-5 text-foreground outline-none placeholder:text-fg-faint"
        />
      </label>
      <ul class="flex flex-col gap-0.5">
        <For each={filterPages(query())} fallback={<li class="px-2 py-1.5 text-[12px] text-muted-foreground">No setting matches.</li>}>
          {(item) => (
            <li>
              <button
                type="button"
                data-settings-page={item.id}
                aria-current={current() === item.id ? "page" : undefined}
                onClick={() => navigate(`/settings/${item.id}`)}
                class={cn(
                  "flex h-8 w-full items-center gap-2.5 rounded-md px-2 text-start text-[13px] leading-4 transition-colors duration-120 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  current() === item.id ? "bg-hover text-foreground" : "text-muted-foreground hover:bg-hover hover:text-foreground",
                )}
              >
                <item.icon size={14} class="shrink-0" />
                <span class="truncate">{item.label}</span>
              </button>
            </li>
          )}
        </For>
      </ul>
      <span class="flex-1" />
      <SettingsAccount />
      <p class="flex items-center gap-1.5 px-2 text-[11px] leading-4 text-fg-faint">
        <Blocks size={12} /> Changes are saved to the project's config file.
      </p>
    </nav>
  );
}

/** Settings screen: the page chosen by the `/settings/:page` route, in a centred column. */
export function SettingsShell(props: { api?: SettingsApi; page?: string }) {
  const params = useParams<{ page?: string }>();
  const page = () => parsePage(props.page ?? params.page);
  return (
    <div data-component="settings" class="flex justify-center px-6 py-8">
      <div class="flex w-full max-w-[640px] flex-col">
        <Switch>
          <Match when={page() === "general"}>
            <GeneralPage api={props.api} />
          </Match>
          <Match when={page() === "appearance"}>
            <AppearancePage />
          </Match>
          <Match when={page() === "models"}>
            <ModelsPage api={props.api} />
          </Match>
          <Match when={page() === "providers"}>
            <ProvidersPage api={props.api} />
          </Match>
          <Match when={page() === "knowledge-graph"}>
            <KnowledgeGraphPage />
          </Match>
          <Match when={page() === "projects"}>
            <ProjectsPage />
          </Match>
          <Match when={page() === "mcp"}>
            <McpPage api={props.api} />
          </Match>
          <Match when={page() === "plugins"}>
            <PluginsPage api={props.api} />
          </Match>
          <Match when={page() === "skills"}>
            <SkillsPage api={props.api} />
          </Match>
          <Match when={page() === "approvals"}>
            <ApprovalsPage api={props.api} />
          </Match>
        </Switch>
      </div>
    </div>
  );
}
