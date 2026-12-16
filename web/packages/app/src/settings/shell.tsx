import { A, useParams } from "@solidjs/router";
import { For, Match, Switch } from "solid-js";
import type { SettingsApi } from "./api";
import { GeneralPage } from "./general";
import { McpPage } from "./mcp";
import { ProvidersPage } from "./providers";
import { SkillsPage } from "./skills";

/** Settings pages in navigation order. */
export const SETTINGS_PAGES = [
  { id: "general", label: "General" },
  { id: "providers", label: "Models and providers" },
  { id: "mcp", label: "MCP servers" },
  { id: "skills", label: "Skills" },
] as const;
export type SettingsPageId = (typeof SETTINGS_PAGES)[number]["id"];

export const parsePage = (value: string | undefined): SettingsPageId =>
  SETTINGS_PAGES.find((page) => page.id === value)?.id ?? "general";

/** Settings screen: a page list and the selected page, chosen by the `/settings/:page` route. */
export function SettingsShell(props: { api?: SettingsApi; page?: string }) {
  const params = useParams<{ page?: string }>();
  const page = () => parsePage(props.page ?? params.page);
  return (
    <div data-component="settings">
      <nav aria-label="Settings">
        <For each={SETTINGS_PAGES}>
          {(item) => (
            <A href={`/settings/${item.id}`} activeClass="active" data-settings-page={item.id}>
              {item.label}
            </A>
          )}
        </For>
      </nav>
      <Switch>
        <Match when={page() === "general"}>
          <GeneralPage api={props.api} />
        </Match>
        <Match when={page() === "providers"}>
          <ProvidersPage api={props.api} />
        </Match>
        <Match when={page() === "mcp"}>
          <McpPage api={props.api} />
        </Match>
        <Match when={page() === "skills"}>
          <SkillsPage api={props.api} />
        </Match>
      </Switch>
    </div>
  );
}
