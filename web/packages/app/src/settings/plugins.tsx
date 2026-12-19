import { Badge, Card, CardContent, CardHeader, CardTitle, Skeleton } from "@bellucode/ui";
import { For, Show } from "solid-js";
import { ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

/** Plugins from the config as cards: status, the tools and hook points each one adds, and its last error. */
export function PluginsPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const plugins = createLoader(() => api.plugin.list());
  return (
    <section data-page="plugins" aria-label="Plugins" class="flex flex-col gap-4">
      <h2 class="text-[15px] font-semibold text-foreground">Plugins</h2>
      <p class="text-sm text-muted-foreground">
        Plugins are local programs listed under <code class="font-mono">plugins</code> in the config. They can add tools, agents, model
        providers and MCP servers, and take part in prompts, tool calls, model requests and approvals. Your own config always wins over theirs.
      </p>
      <ScreenError error={plugins.error()} onRetry={plugins.reload}>
        <Show when={plugins.data.loading && !plugins.data()}>
          <Skeleton role="status" aria-label="Loading plugins" class="h-16 w-full" />
        </Show>
        <Show when={plugins.data() && (plugins.data()?.data ?? []).length === 0}>
          <p class="text-sm text-muted-foreground">No plugins configured.</p>
        </Show>
        <div class="grid gap-4">
          <For each={plugins.data()?.data ?? []}>
            {(p) => (
              <Card data-plugin={p.name} data-status={p.status}>
                <CardHeader class="flex-row items-center justify-between gap-4">
                  <CardTitle>{p.name}</CardTitle>
                  <Badge data-slot="status" variant={p.status === "running" ? "success" : p.status === "failed" ? "destructive" : "secondary"}>
                    {p.status}
                  </Badge>
                </CardHeader>
                <CardContent class="flex flex-col gap-2 text-sm">
                  <Show when={(p.tools ?? []).length > 0}>
                    <p class="text-muted-foreground">
                      Tools: <span data-slot="plugin-tools" class="font-mono text-foreground">{(p.tools ?? []).join(", ")}</span>
                    </p>
                  </Show>
                  <Show when={(p.providers ?? []).length > 0}>
                    <p class="text-muted-foreground">
                      Model providers: <span data-slot="plugin-providers" class="font-mono text-foreground">{(p.providers ?? []).join(", ")}</span>
                    </p>
                  </Show>
                  <Show when={(p.config ?? []).length > 0}>
                    <p class="text-muted-foreground">
                      Config it adds: <span data-slot="plugin-config" class="font-mono text-foreground">{(p.config ?? []).join(", ")}</span>
                    </p>
                  </Show>
                  <Show when={(p.hooks ?? []).length > 0}>
                    <p class="text-muted-foreground">
                      Hooks: <span data-slot="plugin-hooks" class="font-mono text-foreground">{(p.hooks ?? []).join(", ")}</span>
                    </p>
                  </Show>
                  <Show when={p.restarts > 0}>
                    <p class="text-muted-foreground">Restarted {p.restarts} {p.restarts === 1 ? "time" : "times"}</p>
                  </Show>
                  <Show when={p.error}>
                    <p role="alert" data-slot="plugin-error" class="break-words font-mono text-[12px] text-danger">
                      {p.error}
                    </p>
                  </Show>
                </CardContent>
              </Card>
            )}
          </For>
        </div>
      </ScreenError>
    </section>
  );
}
