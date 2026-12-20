import type { FindingEvent } from "@bellucode/client";
// Drawer state for changing a finding's status. Every result carries the attempt of the open it belongs to.
// A result for another attempt leaves the state untouched (the same object is returned).
export type HistoryState =
  | { kind: "loading" }
  | { kind: "ready"; events: readonly FindingEvent[] }
  | { kind: "failed"; message: string };
export type SaveState =
  | { kind: "idle" }
  | { kind: "saving" }
  /** `field` names the form field a 400 answer points at. */
  | { kind: "rejected"; message: string; field?: string };
export type StatusDrawer =
  | { kind: "closed" }
  | { kind: "open"; id: string; attempt: number; history: HistoryState; save: SaveState };
export type StatusEvent =
  | { type: "open"; id: string; attempt: number }
  | { type: "close" }
  | { type: "history-loaded"; attempt: number; events: readonly FindingEvent[] }
  | { type: "history-failed"; attempt: number; message: string }
  | { type: "save"; attempt: number }
  | { type: "saved"; attempt: number; events?: readonly FindingEvent[] }
  | { type: "save-failed"; attempt: number; message: string; field?: string };
export const CLOSED: StatusDrawer = { kind: "closed" };
export function statusReducer(state: StatusDrawer, event: StatusEvent): StatusDrawer {
  if (event.type === "open") {
    return { kind: "open", id: event.id, attempt: event.attempt, history: { kind: "loading" }, save: { kind: "idle" } };
  }
  if (event.type === "close") return CLOSED;
  if (state.kind !== "open" || event.attempt !== state.attempt) return state;
  switch (event.type) {
    case "history-loaded":
      return { ...state, history: { kind: "ready", events: event.events } };
    case "history-failed":
      return { ...state, history: { kind: "failed", message: event.message } };
    case "save":
      return state.save.kind === "saving" ? state : { ...state, save: { kind: "saving" } };
    case "saved":
      return {
        ...state,
        save: { kind: "idle" },
        history: event.events ? { kind: "ready", events: event.events } : state.history,
      };
    case "save-failed":
      return { ...state, save: { kind: "rejected", message: event.message, field: event.field } };
  }
}
/** The save action is disabled while a change is in flight. */
export const canSave = (state: StatusDrawer): boolean => state.kind === "open" && state.save.kind !== "saving";
