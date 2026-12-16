import { For, Show } from "solid-js";
import { ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

/** MCP servers with their status; a failed server shows its error. */
export function McpPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const servers = createLoader(() => api.mcp.list());
  return (
    <section data-page="mcp" aria-label="MCP servers">
      <h2>MCP servers</h2>
      <ScreenError error={servers.error()} onRetry={servers.reload}>
        <Show when={servers.data.loading && !servers.data()}>
          <p role="status">Loading MCP servers</p>
        </Show>
        <Show when={servers.data() && (servers.data()?.data ?? []).length === 0}>
          <p>No MCP servers configured.</p>
        </Show>
        <ul>
          <For each={servers.data()?.data ?? []}>
            {(server) => (
              <li data-mcp={server.name} data-status={server.status}>
                <span>{server.name}</span> <span data-slot="status">{server.status}</span>
                <Show when={server.error}>
                  <span role="alert" data-slot="mcp-error">
                    {server.error}
                  </span>
                </Show>
              </li>
            )}
          </For>
        </ul>
      </ScreenError>
    </section>
  );
}
