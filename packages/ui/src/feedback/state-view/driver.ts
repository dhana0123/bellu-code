import { createSignal, onCleanup } from "solid-js"
import { LOAD_TIMEOUT_MS, loadIdle, transitionLoad, type LoadEvent, type LoadState } from "./machine"

/** Thin driver for `transitionLoad`: owns the signal and the timeout timer, and runs `request` on each issue. */
export function createLoadMachine(request: () => void) {
  const [state, setState] = createSignal<LoadState>(loadIdle)
  let timer: ReturnType<typeof setTimeout> | undefined
  const stop = () => {
    if (timer !== undefined) clearTimeout(timer)
    timer = undefined
  }
  const send = (event: LoadEvent) => {
    const next = transitionLoad(state(), event)
    setState(next.state)
    for (const effect of next.effects) {
      if (effect.type === "timer.stop") stop()
      if (effect.type === "timer.start") timer = setTimeout(() => send({ type: "timed.out" }), LOAD_TIMEOUT_MS)
      if (effect.type === "request") request()
    }
  }
  onCleanup(stop)
  return { state, send }
}
