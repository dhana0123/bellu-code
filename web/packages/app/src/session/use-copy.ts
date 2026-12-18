import { createSignal, onCleanup, type Accessor } from "solid-js";

export type CopyState = "idle" | "copied" | "failed";
export const COPY_RESET_MS = 2000;

/** Clipboard writer with a transient "copied" / "failed" state and a polite live-region message. */
export function useCopy(): { copy: (text: string) => Promise<void>; state: Accessor<CopyState>; message: Accessor<string> } {
  const [state, setState] = createSignal<CopyState>("idle");
  let timer: ReturnType<typeof setTimeout> | undefined;
  onCleanup(() => clearTimeout(timer));
  const copy = async (text: string) => {
    let next: CopyState = "copied";
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      next = "failed";
    }
    clearTimeout(timer);
    setState(next);
    timer = setTimeout(() => setState("idle"), COPY_RESET_MS);
  };
  const message = () => (state() === "copied" ? "Copied" : state() === "failed" ? "Copy failed" : "");
  return { copy, state, message };
}
