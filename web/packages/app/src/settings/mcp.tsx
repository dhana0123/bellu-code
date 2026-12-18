import { Badge, Card, CardContent, CardHeader, CardTitle, Skeleton } from "@bellucode/ui";
import { For, Show } from "solid-js";
import { ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

/** MCP servers as cards with a status badge; a failed server shows its error. */
export function McpPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const servers = createLoader(() => api.mcp.list());
  return (
    <section data-page="mcp" aria-label="MCP servers" class="flex flex-col gap-4">
      <h2 class="text-lg font-semibold text-foreground">MCP servers</h2>
      <ScreenError error={servers.error()} onRetry={servers.reload}>
        <Show when={servers.data.loading && !servers.data()}>
          <Skeleton role="status" aria-label="Loading MCP servers" class="h-16 w-full" />
        </Show>
        <Show when={servers.data() && (servers.data()?.data ?? []).length === 0}>
          <p class="text-sm text-muted-foreground">No MCP servers configured.</p>
        </Show>
        <div class="grid gap-4">
          <For each={servers.data()?.data ?? []}>
            {(server) => (
              <Card data-mcp={server.name} data-status={server.status}>
                <CardHeader class="flex-row items-center justify-between gap-4">
                  <CardTitle>{server.name}</CardTitle>
                  <Badge data-slot="status" variant={server.status === "connected" ? "success" : server.status === "failed" ? "destructive" : "secondary"}>
                    {server.status}
                  </Badge>
                </CardHeader>
                <Show when={server.error}>
                  <CardContent>
                    <p role="alert" data-slot="mcp-error" class="text-sm text-danger">
                      {server.error}
                    </p>
                  </CardContent>
                </Show>
              </Card>
            )}
          </For>
        </div>
      </ScreenError>
    </section>
  );
}
