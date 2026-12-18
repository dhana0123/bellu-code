import { cn } from "@bellucode/ui";

export interface StreamBadgeView {
  label: string;
  class: string;
}

const CONNECTED: StreamBadgeView = { label: "Connected", class: "bg-emerald-500" };
const CONNECTING: StreamBadgeView = { label: "Connecting", class: "bg-amber-500" };
const RECONNECTING: StreamBadgeView = { label: "Reconnecting", class: "bg-orange-500" };
const CLOSED: StreamBadgeView = { label: "Closed", class: "bg-destructive" };

/** Maps an event-stream status to the badge label and the dot colour class. */
export function streamBadge(status: string): StreamBadgeView {
  switch (status) {
    case "open":
    case "connected":
      return CONNECTED;
    case "connecting":
      return CONNECTING;
    case "reconnecting":
      return RECONNECTING;
    case "closed":
      return CLOSED;
    default:
      return { label: status, class: "bg-muted-foreground" };
  }
}

/** Colour dot plus text label for the event-stream status. */
export function StreamBadge(props: { status: string }) {
  const view = () => streamBadge(props.status);
  return (
    <span
      data-stream-status={props.status}
      class="inline-flex items-center gap-1.5 rounded-full border border-border px-2 py-0.5 text-xs text-muted-foreground"
    >
      <span aria-hidden="true" class={cn("size-2 rounded-full", view().class)} />
      <span>{view().label}</span>
    </span>
  );
}
