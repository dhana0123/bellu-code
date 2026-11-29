export type InteractionState = "disabled" | "pressed" | "active" | "hover" | "default"

export type InteractionFlags = {
  disabled?: boolean
  pressed?: boolean
  active?: boolean
  hover?: boolean
  focus?: boolean
}

/**
 * Documented cascade order for button and icon-button state selectors, highest first.
 * Stylesheets declare these later-wins: default < hover < active (expanded) < pressed < disabled.
 */
export const STATE_PRECEDENCE: readonly InteractionState[] = ["disabled", "pressed", "active", "hover", "default"]

/** Resolves the single highest-precedence state. The focus ring is additive and never changes `state`. */
export function statePrecedence(flags: InteractionFlags): { state: InteractionState; focus: boolean } {
  const state = STATE_PRECEDENCE.find((s) => s === "default" || flags[s]) ?? "default"
  return { state, focus: !!flags.focus }
}
