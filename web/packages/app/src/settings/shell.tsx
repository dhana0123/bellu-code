import { Card, CardContent, TabsContent, TabsList, TabsRoot, TabsTrigger } from "@bellucode/ui";
import { useNavigate, useParams } from "@solidjs/router";
import { For, Match, Switch } from "solid-js";
import type { SettingsApi } from "./api";
import { GeneralPage } from "./general";
import { McpPage } from "./mcp";
import { PluginsPage } from "./plugins";
import { ProvidersPage } from "./providers";
import { ApprovalsPage } from "./approvals";
import { SkillsPage } from "./skills";
/** Settings pages in navigation order. */
export const SETTINGS_PAGES = [
  { id: "general", label: "General" },
  { id: "providers", label: "Providers" },
  { id: "mcp", label: "MCP" },
  { id: "plugins", label: "Plugins" },
  { id: "skills", label: "Skills" },
  { id: "approvals", label: "Saved approvals" },
] as const;
export type SettingsPageId = (typeof SETTINGS_PAGES)[number]["id"];
export const parsePage = (value: string | undefined): SettingsPageId =>
  SETTINGS_PAGES.find((page) => page.id === value)?.id ?? "general";
/** Settings screen: a vertical tab list and the selected page in a card, chosen by the `/settings/:page` route. */
export function SettingsShell(props: { api?: SettingsApi; page?: string }) {
  const params = useParams<{ page?: string }>();
  const navigate = useNavigate();
  const page = () => parsePage(props.page ?? params.page);
  return (
    <div data-component="settings" class="h-full p-6">
      <TabsRoot
        orientation="vertical"
        value={page()}
        onChange={(id) => navigate(`/settings/${id}`)}
        class="flex-row items-start gap-6"
      >
        <TabsList aria-label="Settings" class="flex w-48 shrink-0 flex-col items-stretch">
          <For each={SETTINGS_PAGES}>
            {(item) => (
              <TabsTrigger value={item.id} data-settings-page={item.id} class="justify-start">
                {item.label}
              </TabsTrigger>
            )}
          </For>
        </TabsList>
        <Card class="min-w-0 flex-1">
          <CardContent class="p-6">
            <TabsContent value={page()}>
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
            </TabsContent>
          </CardContent>
        </Card>
      </TabsRoot>
    </div>
  );
}
