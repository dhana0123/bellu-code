import type { PermissionRequest } from "@bellucode/client";
import { Alert, Button, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@bellucode/ui";
import { ChevronDown, ShieldAlert, ShieldCheck } from "lucide-solid";
import { createSignal, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";

export type PermissionChoice = "allow-once" | "allow-always" | "allow-project" | "reject";

/** Pending requests of one session, in arrival order. */
export function requestsForSession(all: Readonly<Record<string, PermissionRequest>>, sessionId: string): PermissionRequest[] {
  return Object.values(all).filter((p) => p.session_id === sessionId);
}

/**
 * Dock above the composer. Shows the oldest pending request with allow-once, allow-always and reject. The arrow next
 * to Allow always offers allow-project, which approves every later call in the session's project too.
 * The request leaves the dock when the permission.replied event arrives, not when the reply is sent.
 */
export function PermissionDock(props: { sessionId: string; requests: readonly PermissionRequest[] }) {
  const client = useClient();
  const [responding, setResponding] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  // Open while the user writes feedback for a rejection.
  const [noting, setNoting] = createSignal(false);
  const [note, setNote] = createSignal("");
  const reply = async (request: PermissionRequest, choice: PermissionChoice, message?: string) => {
    if (responding()) return;
    setResponding(true);
    setError(null);
    try {
      const text = message?.trim();
      await client.permission.reply(props.sessionId, request.id, text ? { reply: choice, message: text } : { reply: choice });
      setNoting(false);
      setNote("");
    } catch (e) {
      // The request stays pending so the user can try again.
      setError(describeError(e));
    } finally {
      setResponding(false);
    }
  };
  return (
    <Show when={props.requests[0]}>
      {(request) => (
        <div data-component="permission-dock">
        {/* Same surface as the composer menus (agent and model pickers): layer-2, hairline border, float shadow. */}
        <Alert role="alertdialog" aria-label="Permission request" class="flex flex-col gap-2 border-hairline bg-layer-2 text-foreground shadow-float">
          <p data-permission-title class="flex items-center gap-2 text-sm font-medium"><ShieldAlert class="size-4 text-warning" />Permission required</p>
          <p>
            <code data-permission-tool class="text-sm">{request().tool}</code>
          </p>
          <Show when={request().target}>
            <code data-permission-target class="break-all rounded bg-layer-3 px-2 py-1 text-xs text-foreground">{request().target}</code>
          </Show>
          <Show when={props.requests.length > 1}>
            <p data-permission-more class="text-xs text-muted-foreground">{props.requests.length - 1} more waiting</p>
          </Show>
          <Show when={error()}>{(message) => <p role="alert" data-permission-error class="text-sm text-danger">{message()}</p>}</Show>
          <Show when={noting()}>
            <div data-permission-note class="flex flex-col gap-2">
              <textarea
                aria-label="Note for the agent"
                placeholder="Tell the agent what to do instead"
                maxLength={4000}
                rows={2}
                value={note()}
                onInput={(e) => setNote(e.currentTarget.value)}
                class="w-full resize-none rounded-md border border-hairline bg-layer-1 px-2 py-1.5 text-[13px] leading-5 text-foreground outline-none placeholder:text-fg-faint focus:border-hairline-strong"
              />
              <div class="flex justify-end gap-2">
                <Button variant="ghost" size="sm" disabled={responding()} onClick={() => setNoting(false)}>Cancel</Button>
                <Button variant="outline" size="sm" disabled={responding() || !note().trim()} onClick={() => void reply(request(), "reject", note())}>
                  Reject with note
                </Button>
              </div>
            </div>
          </Show>
          <div data-permission-actions class="flex justify-end gap-2">
            <Show when={!noting()}>
              <Button variant="ghost" size="sm" disabled={responding()} onClick={() => setNoting(true)}>Reject with note…</Button>
            </Show>
            <Button variant="outline" size="sm" disabled={responding()} onClick={() => void reply(request(), "reject")}>Reject</Button>
            <div data-permission-always class="flex">
              <Button
                variant="secondary"
                size="sm"
                disabled={responding()}
                class="rounded-e-none"
                onClick={() => void reply(request(), "allow-always")}
              >
                Allow always
              </Button>
              <DropdownMenu placement="top-end">
                <DropdownMenuTrigger
                  as={Button}
                  variant="secondary"
                  size="sm"
                  aria-label="More ways to allow"
                  disabled={responding()}
                  class="rounded-s-none border-s border-hairline px-1.5"
                >
                  <ChevronDown size={13} />
                </DropdownMenuTrigger>
                <DropdownMenuContent class="w-64">
                  <DropdownMenuItem data-permission-allow-project class="gap-2" onSelect={() => void reply(request(), "allow-project")}>
                    <ShieldCheck size={14} class="shrink-0 text-icon-muted" />
                    <span class="flex min-w-0 flex-col">
                      <span>Allow everything in this project</span>
                      <span class="text-[11px] leading-4 text-muted-foreground">Turn off in Settings → Projects</span>
                    </span>
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
            <Button size="sm" disabled={responding()} onClick={() => void reply(request(), "allow-once")}>Allow once</Button>
          </div>
        </Alert>
        </div>
      )}
    </Show>
  );
}
