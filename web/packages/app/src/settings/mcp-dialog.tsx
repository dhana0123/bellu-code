import type { McpStatus } from "@bellucode/client";
import { Badge, Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@bellucode/ui";
import { createSignal, onCleanup, Show } from "solid-js";
import { describeError } from "../shell/errors";

export const COPIED_MS = 2000;

/** The status as the server sent it; `type` is shown when the server reports it. */
export type McpDetails = McpStatus & { type?: string };

/** Plain-text summary of a server for the clipboard: name, status and error text. */
export function mcpSummary(server: McpDetails): string {
  const lines = [`Name: ${server.name}`, `Status: ${server.status}`];
  if (server.error) lines.push(`Error: ${server.error}`);
  return lines.join("\n");
}

/** Details of one MCP server. All server text is rendered as text nodes. */
export function McpDialog(props: {
  server: McpDetails | undefined;
  onClose: () => void;
  onRetry: (name: string) => Promise<void>;
  copy?: (text: string) => Promise<void>;
}) {
  const [copied, setCopied] = createSignal(false);
  const [retrying, setRetrying] = createSignal(false);
  const [retryError, setRetryError] = createSignal<string>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  onCleanup(() => clearTimeout(timer));

  const copyDetails = async () => {
    const server = props.server;
    if (!server) return;
    try {
      await (props.copy ?? ((text: string) => navigator.clipboard.writeText(text)))(mcpSummary(server));
    } catch {
      return;
    }
    setCopied(true);
    clearTimeout(timer);
    timer = setTimeout(() => setCopied(false), COPIED_MS);
  };
  const retry = async () => {
    const server = props.server;
    if (!server) return;
    setRetryError(undefined);
    setRetrying(true);
    try {
      await props.onRetry(server.name);
    } catch (error) {
      setRetryError(describeError(error));
    } finally {
      setRetrying(false);
    }
  };
  const rows = (server: McpDetails): [string, string][] => [
    ["Type", server.type ?? "unknown"],
    ["Auth", server.auth],
    ["Tools", String(server.tools)],
  ];

  return (
    <Dialog open={props.server !== undefined} onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent data-slot="mcp-dialog">
        <Show when={props.server}>
          {(server) => (
            <>
              <DialogHeader>
                <DialogTitle>{server().name}</DialogTitle>
                <DialogDescription>MCP server details</DialogDescription>
              </DialogHeader>
              <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                <dt class="text-muted-foreground">Status</dt>
                <dd data-slot="dialog-status">
                  <Badge variant={server().status === "connected" ? "success" : server().status === "failed" ? "destructive" : "secondary"}>{server().status}</Badge>
                </dd>
                {rows(server()).map(([label, value]) => (
                  <>
                    <dt class="text-muted-foreground">{label}</dt>
                    <dd class="text-foreground" data-slot={`dialog-${label.toLowerCase()}`}>
                      {value}
                    </dd>
                  </>
                ))}
              </dl>
              <Show when={server().error}>
                <pre data-slot="dialog-error" class="max-h-48 overflow-auto whitespace-pre-wrap rounded-md border border-border bg-muted p-3 text-sm text-danger">
                  {server().error}
                </pre>
              </Show>
              <Show when={retryError()}>
                <p role="alert" data-slot="dialog-retry-error" class="text-sm text-danger">
                  {retryError()}
                </p>
              </Show>
              <DialogFooter>
                <span role="status" aria-live="polite" data-slot="copied" class="text-sm text-muted-foreground">
                  {copied() ? "Copied" : ""}
                </span>
                <Button variant="outline" onClick={() => void copyDetails()}>
                  Copy details
                </Button>
                <Show when={server().status === "failed"}>
                  <Button disabled={retrying()} onClick={() => void retry()}>
                    Retry
                  </Button>
                </Show>
              </DialogFooter>
            </>
          )}
        </Show>
      </DialogContent>
    </Dialog>
  );
}
