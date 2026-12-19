import type { McpServerBody, McpStatus } from "@bellucode/client";
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, Input, Skeleton } from "@bellucode/ui";
import { createSignal, For, onCleanup, Show } from "solid-js";
import { useEvents } from "../events/provider";
import { McpDialog } from "./mcp-dialog";
import { describeError, ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

export type McpFormValues = { name: string; type: string; command: string; url: string };

/** Splits a command line on whitespace; quotes are not interpreted. */
const splitCommand = (text: string): string[] => text.trim().split(/\s+/).filter(Boolean);

/** Checks the Add server form; returns an error message, or undefined when it is well-formed. */
export function validateMcpForm(values: McpFormValues): string | undefined {
  if (!values.name.trim()) return "Name is required.";
  if (values.type !== "local" && values.type !== "remote") return "Type must be local or remote.";
  if (values.type === "local" && splitCommand(values.command).length === 0) return "Command is required for a local server.";
  if (values.type === "remote" && !values.url.trim()) return "URL is required for a remote server.";
  return undefined;
}

/** Builds the `mcp.create` body from valid form values. */
export function mcpCreateBody(values: McpFormValues): { name: string; server: McpServerBody } {
  const server: McpServerBody = values.type === "local" ? { type: "local", command: splitCommand(values.command) } : { type: "remote", url: values.url.trim() };
  return { name: values.name.trim(), server };
}

/** Listens for `mcp.status` events when an event provider is present. */
function useStatusEvents(onStatus: () => void) {
  let events: ReturnType<typeof useEvents> | undefined;
  try {
    events = useEvents();
  } catch {
    return; // Rendered without an event stream.
  }
  onCleanup(events.listen((event) => event.type === "mcp.status" && onStatus()));
}

/** MCP servers as cards with status, tool count and sign in, plus a form to add one. */
export function McpPage(props: { api?: SettingsApi; onSelect?: (server: McpStatus) => void }) {
  const api = props.api ?? defaultSettingsApi();
  const servers = createLoader(() => api.mcp.list());
  useStatusEvents(servers.reload);
  const [name, setName] = createSignal("");
  const [type, setType] = createSignal("local");
  const [command, setCommand] = createSignal("");
  const [url, setUrl] = createSignal("");
  const [formError, setFormError] = createSignal<string>();
  const [saving, setSaving] = createSignal(false);
  const [selected, setSelected] = createSignal<string>();
  // The dialog shows the latest list entry so a retry refreshes it in place.
  const selectedServer = () => {
    const name = selected();
    return name === undefined ? undefined : (servers.data()?.data ?? []).find((s) => s.name === name);
  };
  const retry = async (name: string) => {
    await api.mcp.connect(name);
    servers.reload();
  };
  const [signInError, setSignInError] = createSignal<{ name: string; message: string }>();

  const submit = async (event: Event) => {
    event.preventDefault();
    const values = { name: name(), type: type(), command: command(), url: url() };
    const invalid = validateMcpForm(values);
    if (invalid) return setFormError(invalid);
    setFormError(undefined);
    setSaving(true);
    try {
      await api.mcp.create(mcpCreateBody(values));
      setName("");
      setCommand("");
      setUrl("");
      servers.reload();
    } catch (error) {
      setFormError(describeError(error));
    } finally {
      setSaving(false);
    }
  };

  const signIn = async (server: McpStatus) => {
    setSignInError(undefined);
    try {
      const { url: authUrl } = await api.mcp.auth.start(server.name);
      window.open(authUrl, "_blank", "noopener,noreferrer");
    } catch (error) {
      setSignInError({ name: server.name, message: describeError(error) });
    }
  };

  return (
    <section data-page="mcp" aria-label="MCP servers" class="flex flex-col gap-4">
      <h2 class="text-[15px] font-semibold text-foreground">MCP servers</h2>
      <form data-slot="mcp-add-form" aria-label="Add MCP server" class="flex flex-col gap-3 rounded-lg border border-border p-4" onSubmit={submit} noValidate>
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="flex flex-col gap-1 text-sm text-foreground">
            Name
            <Input name="name" value={name()} onInput={(e) => setName(e.currentTarget.value)} />
          </label>
          <label class="flex flex-col gap-1 text-sm text-foreground">
            Type
            <select
              name="type"
              value={type()}
              onChange={(e) => setType(e.currentTarget.value)}
              class="h-9 rounded-md border border-input bg-background px-3 text-sm text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <option value="local">local</option>
              <option value="remote">remote</option>
            </select>
          </label>
        </div>
        <Show
          when={type() === "local"}
          fallback={
            <label class="flex flex-col gap-1 text-sm text-foreground">
              URL
              <Input name="url" value={url()} onInput={(e) => setUrl(e.currentTarget.value)} placeholder="https://example.com/mcp" />
            </label>
          }
        >
          <label class="flex flex-col gap-1 text-sm text-foreground">
            Command
            <Input name="command" value={command()} onInput={(e) => setCommand(e.currentTarget.value)} placeholder="npx -y some-mcp-server" />
          </label>
        </Show>
        <Show when={formError()}>
          <p role="alert" data-slot="mcp-form-error" class="text-sm text-danger">
            {formError()}
          </p>
        </Show>
        <div>
          <Button type="submit" disabled={saving()}>
            Add server
          </Button>
        </div>
      </form>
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
              <Card data-mcp={server.name} data-status={server.status} data-auth={server.auth} onClick={() => {
                setSelected(server.name);
                props.onSelect?.(server);
              }}>
                <CardHeader class="flex-row items-center justify-between gap-4">
                  <CardTitle>{server.name}</CardTitle>
                  <div class="flex items-center gap-2">
                    <span data-slot="tool-count" class="text-sm text-muted-foreground">
                      {server.tools === 1 ? "1 tool" : `${server.tools} tools`}
                    </span>
                    <Badge data-slot="status" variant={server.status === "connected" ? "success" : server.status === "failed" ? "destructive" : "secondary"}>
                      {server.status}
                    </Badge>
                    <Show when={server.auth === "required"}>
                      <Button
                        size="sm"
                        variant="outline"
                        data-slot="sign-in"
                        aria-label={`Sign in to ${server.name}`}
                        onClick={(e) => {
                          e.stopPropagation();
                          void signIn(server);
                        }}
                      >
                        Sign in
                      </Button>
                    </Show>
                  </div>
                </CardHeader>
                <Show when={server.error}>
                  <CardContent>
                    <p role="alert" data-slot="mcp-error" class="text-sm text-danger">
                      {server.error}
                    </p>
                  </CardContent>
                </Show>
                <Show when={signInError()?.name === server.name}>
                  <CardContent>
                    <p role="alert" data-slot="sign-in-error" class="text-sm text-danger">
                      {signInError()?.message}
                    </p>
                  </CardContent>
                </Show>
              </Card>
            )}
          </For>
        </div>
      </ScreenError>
      <McpDialog server={selectedServer()} onClose={() => setSelected(undefined)} onRetry={retry} />
    </section>
  );
}
