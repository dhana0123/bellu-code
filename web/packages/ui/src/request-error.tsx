import { Show, type JSX } from "solid-js"
import { Button } from "./components/button"

export interface RequestErrorProps {
  /** Error to show; the banner is hidden when absent. */
  error?: { message: string } | string | null
  onRetry?: () => void
  /** Always rendered, so last data and form input survive a failed request. */
  children?: JSX.Element
}

export function RequestError(props: RequestErrorProps) {
  const message = () => (typeof props.error === "string" ? props.error : props.error?.message)
  return (
    <div data-component="request-error">
      <Show when={props.error}>
        <div role="alert" data-region="banner">
          <span>{message()}</span>
          <Show when={props.onRetry}>
            <Button size="sm" onClick={() => props.onRetry?.()}>
              Retry
            </Button>
          </Show>
        </div>
      </Show>
      {props.children}
    </div>
  )
}
