import { Show, type JSX } from "solid-js"
import { Button } from "../../actions/button/button"
import { Icon } from "../../icons/icon/icon"

/** Empty state: one icon, a title of at most 80 characters and Help_Text of at most 200. */
export function EmptyState(props: { icon: Parameters<typeof Icon>[0]["name"]; title: string; description?: string; children?: JSX.Element }) {
  return (
    <div data-component="state-view" data-block data-state="empty">
      <div data-slot="state-view-icon">
        <Icon name={props.icon} />
      </div>
      <div data-slot="state-view-title">{props.title.slice(0, 80)}</div>
      <Show when={props.description}>{(text) => <div data-slot="state-view-help">{text().slice(0, 200)}</div>}</Show>
      {props.children}
    </div>
  )
}

/**
 * Error state in the theme's error colour. `label` is the text label ("Error", "Timed out"); `onRetry` renders the
 * retry button. Siblings passed as children (inputs, actions) stay in the view.
 */
export function ErrorState(props: {
  label: string
  title?: string
  description?: string
  retryLabel?: string
  onRetry?: () => void
  children?: JSX.Element
}) {
  return (
    <div data-component="state-view" data-block data-state="error" role="alert">
      <div data-slot="state-view-label">{props.label}</div>
      <Show when={props.title}>{(title) => <div data-slot="state-view-title">{title()}</div>}</Show>
      <Show when={props.description}>{(text) => <div data-slot="state-view-help">{text()}</div>}</Show>
      <Show when={props.onRetry && props.retryLabel}>
        <Button variant="neutral" size="normal" onClick={() => props.onRetry?.()}>
          {props.retryLabel}
        </Button>
      </Show>
      {props.children}
    </div>
  )
}

/** Loading state: square-ended ink indicator with a text label. Reduced motion swaps it for a static bar. */
export function LoadingState(props: { label: string }) {
  return (
    <div data-component="state-view" data-block data-state="loading" role="status">
      <span data-slot="state-view-indicator" aria-hidden="true" />
      <div data-slot="state-view-label">{props.label}</div>
    </div>
  )
}
