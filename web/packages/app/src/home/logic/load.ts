export type LoadView =
  | { status: "loading"; since: number; placeholder: boolean }
  | { status: "ready"; reveal: boolean }
  | { status: "error"; message: string };

export type LoadEvent =
  | { type: "start"; now: number }
  | { type: "placeholder-due" }
  | { type: "loaded" }
  | { type: "reveal-done" }
  | { type: "failed"; message: string };

export const PLACEHOLDER_DELAY_MS = 250;
export const REVEAL_MS = 200;
/** Title widths (percent of the label area) of the six placeholder rows. */
export const PLACEHOLDER_WIDTHS = [56, 38, 66, 46, 30, 52] as const;

export const initialLoad: LoadView = { status: "loading", since: 0, placeholder: false };

/**
 * The shell arms a PLACEHOLDER_DELAY_MS timer on "start" and a REVEAL_MS timer when "loaded"
 * produces reveal = true.
 */
export function homeLoad(view: LoadView, event: LoadEvent): LoadView {
  switch (event.type) {
    case "start":
      return { status: "loading", since: event.now, placeholder: false };
    case "placeholder-due":
      return view.status === "loading" && !view.placeholder ? { ...view, placeholder: true } : view;
    case "loaded":
      return { status: "ready", reveal: view.status === "loading" && view.placeholder };
    case "reveal-done":
      return view.status === "ready" && view.reveal ? { status: "ready", reveal: false } : view;
    case "failed":
      return { status: "error", message: event.message };
  }
}
