import type { PermissionRequest } from "@bellucode/client";
import { Button } from "@bellucode/ui";
import { createSignal, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";

export type PermissionChoice = "allow-once" | "allow-always" | "reject";

/** Pending requests of one session, in arrival order. */
export function requestsForSession(all: Readonly<Record<string, PermissionRequest>>, sessionId: string): PermissionRequest[] {
  return Object.values(all).filter((p) => p.session_id === sessionId);
}

/**
 * Dock above the composer. Shows the oldest pending request with allow-once, allow-always and reject.
 * The request leaves the dock when the permission.replied event arrives, not when the reply is sent.
 */
export function PermissionDock(props: { sessionId: string; requests: readonly PermissionRequest[] }) {
  const client = useClient();
  const [responding, setResponding] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  const reply = async (request: PermissionRequest, choice: PermissionChoice) => {
    if (responding()) return;
    setResponding(true);
    setError(null);
    try {
      await client.permission.reply(props.sessionId, request.id, { reply: choice });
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
        <div data-component="permission-dock" role="alertdialog" aria-label="Permission request">
          <p data-permission-title>Permission required</p>
          <p>
            <code data-permission-tool>{request().tool}</code>
          </p>
          <Show when={request().target}>
            <code data-permission-target>{request().target}</code>
          </Show>
          <Show when={props.requests.length > 1}>
            <p data-permission-more>{props.requests.length - 1} more waiting</p>
          </Show>
          <Show when={error()}>{(message) => <p role="alert" data-permission-error>{message()}</p>}</Show>
          <div data-permission-actions>
            <Button disabled={responding()} onClick={() => void reply(request(), "reject")}>Reject</Button>
            <Button disabled={responding()} onClick={() => void reply(request(), "allow-always")}>Allow always</Button>
            <Button variant="primary" disabled={responding()} onClick={() => void reply(request(), "allow-once")}>Allow once</Button>
          </div>
        </div>
      )}
    </Show>
  );
}
