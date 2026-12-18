import { For } from "solid-js"
import { Portal } from "solid-js/web"
import { cn } from "../lib/cn"
import { dismiss, toasts, TOAST_EXIT_MS, type ToastKind } from "../lib/toast-store"

const KIND_CLASS: Record<ToastKind, string> = {
  success: "bg-success text-success-foreground",
  error: "bg-danger text-danger-foreground",
  info: "bg-info text-info-foreground",
}

/** Portal region that renders the toast store. Mount once near the app root. */
export function Toaster(props: { class?: string }) {
  return (
    <Portal>
      <div
        role="status"
        aria-live="polite"
        data-component="toaster"
        class={cn("fixed bottom-4 right-4 z-50 flex w-80 flex-col gap-2", props.class)}
      >
        <For each={toasts}>
          {(item) => (
            <div
              data-toast={item.kind}
              data-state={item.dismissed ? "closed" : "open"}
              style={{ "transition-duration": `${TOAST_EXIT_MS}ms` }}
              class={cn(
                "flex items-start justify-between gap-2 rounded-md px-3 py-2 text-sm shadow-md transition-all",
                KIND_CLASS[item.kind],
                item.dismissed ? "translate-y-1 opacity-0" : "translate-y-0 opacity-100 starting:translate-y-1 starting:opacity-0",
              )}
            >
              <span>{item.message}</span>
              <button type="button" aria-label="Dismiss" class="shrink-0 opacity-80 hover:opacity-100" onClick={() => dismiss(item.id)}>
                ×
              </button>
            </div>
          )}
        </For>
      </div>
    </Portal>
  )
}
