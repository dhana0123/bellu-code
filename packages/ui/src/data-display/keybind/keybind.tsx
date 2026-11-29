import { type ComponentProps, For, Show, splitProps } from "solid-js"
import "./keybind.css"

export interface KeybindProps extends ComponentProps<"div"> {
  keys: string[]
  variant?: "neutral" | "ghost" | "outline"
}

/** One chip per key, same order; an empty list yields no chips. */
export function keybindChips(keys: readonly string[] | undefined): string[] {
  return keys ? [...keys] : []
}

export function Keybind(props: KeybindProps) {
  const [local, rest] = splitProps(props, ["keys", "variant", "class", "classList"])

  return (
    <Show when={keybindChips(local.keys).length > 0}>
    <div
      {...rest}
      data-component="keybind-v2"
      data-variant={local.variant || "neutral"}
      classList={{
        ...local.classList,
        [local.class ?? ""]: !!local.class,
      }}
    >
      <For each={keybindChips(local.keys)}>
        {(key) => (
          <div data-slot="keybind-v2-key">
            <span data-slot="keybind-v2-label">{key}</span>
          </div>
        )}
      </For>
    </div>
    </Show>
  )
}
