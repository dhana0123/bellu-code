export type StepDirection = "next" | "previous"

/** Next/previous index in a list of `length` items, wrapping at both ends. */
export function stepIndex(current: number, length: number, direction: StepDirection): number {
  if (length < 1) return -1
  const delta = direction === "next" ? 1 : -1
  return (((current + delta) % length) + length) % length
}

/** Move a slider value by one `step`, clamped to [min, max]. */
export function stepValue(value: number, step: number, min: number, max: number, direction: StepDirection): number {
  const next = value + (direction === "next" ? step : -step)
  return Math.min(max, Math.max(min, next))
}
