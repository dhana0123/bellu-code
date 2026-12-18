import { RequestError as ClientRequestError } from "@bellucode/client";
import { Button, RequestError } from "@bellucode/ui";
import { Show, type JSX } from "solid-js";

/** Wording for a failed request, by failure kind. */
export function describeError(error: unknown): string {
  if (error instanceof ClientRequestError) {
    switch (error.kind) {
      case "network":
        return "Cannot reach the Bellu server.";
      case "timeout":
        return "The Bellu server did not respond in time.";
      default:
        // The server's message (4xx included); the client falls back to the status text when the body has none.
        return error.body.error.message || error.message;
    }
  }
  return error instanceof Error ? error.message : String(error);
}

/** True when the failure means the server could not be reached (no response at all). */
export function isServerUnreachable(error: unknown): boolean {
  return error instanceof ClientRequestError && (error.kind === "network" || error.kind === "timeout");
}

/** Full-area state shown when the server is unreachable, with a retry control. */
export function ServerUnreachable(props: { onRetry?: () => void }) {
  return (
    <div data-component="server-unreachable" role="alert">
      <p>The Bellu server is unreachable.</p>
      <Show when={props.onRetry}>
        <Button onClick={() => props.onRetry?.()}>Retry</Button>
      </Show>
    </div>
  );
}

/**
 * Per-screen error wrapper. Children (last shown data, unsent input) always stay rendered; a failure
 * adds an inline banner, or the unreachable notice above the children when the server cannot be reached.
 */
export function ScreenError(props: { error?: unknown; onRetry?: () => void; children?: JSX.Element }) {
  return (
    <Show
      when={isServerUnreachable(props.error)}
      fallback={
        <RequestError error={props.error ? describeError(props.error) : null} onRetry={props.onRetry}>
          {props.children}
        </RequestError>
      }
    >
      <ServerUnreachable onRetry={props.onRetry} />
      {props.children}
    </Show>
  );
}
