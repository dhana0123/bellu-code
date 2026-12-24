import { cn, IsoLoader } from "@bellucode/ui";
import { createSignal, type JSX, Show } from "solid-js";
import { useExpansion } from "../logic/expansion";
import { isDenied } from "../logic/tool-display";
import { ToolErrorCard } from "./tool-error-card";
import { errorView, inlineRow, toneClass } from "./tool-format";
import type { ToolView } from "./types";

/** Icon (or spinner) and label of a tool, in the OpenCode inline format; fits inside a card header or stands alone. */
export function InlineLine(props: { view: ToolView }) {
  const row = () => inlineRow(props.view);
  return (
    <span data-inline-row data-tone={row().tone} class={cn("flex min-w-0 items-center gap-2 font-mono text-xs", toneClass(row().tone))}>
      <Show when={row().spinner} fallback={<span aria-hidden="true" data-inline-icon class="w-4 shrink-0 text-center">{row().icon}</span>}>
        <IsoLoader size={12} data-inline-spinner class="shrink-0" />
      </Show>
      <span data-inline-label class={cn("min-w-0 truncate", row().tone === "denied" && "line-through")}>{row().text}</span>
    </span>
  );
}

const LOADING = new Set(["pending", "running", "streaming", "awaiting_permission"]);

/**
 * Block header text: `muted-foreground`, `warning` while awaiting permission, `danger` for a failed block. While the tool
 * loads, a spinner replaces the leading `# ` or arrow, as OpenCode strips `# ` while loading.
 */
export function BlockHeaderText(props: { text: string; status: string; danger?: boolean }) {
  const loading = () => LOADING.has(props.status);
  const text = () => (loading() ? props.text.replace(/^(# |← )/, "") : props.text);
  const tone = () => (props.danger ? "text-danger" : props.status === "awaiting_permission" ? "text-warning" : "text-muted-foreground");
  return (
    <span data-block-header class={cn("flex min-w-0 items-center gap-2 font-mono text-xs", tone())}>
      <Show when={loading()}>
        <IsoLoader size={12} data-block-spinner class="shrink-0" />
      </Show>
      <span class="min-w-0 truncate">{text()}</span>
    </span>
  );
}

/** Key of a failed tool's expanded state in the expansion memory. */
export const errorKey = (partId: string) => `err:${partId}`;
/**
 * A tool line that shows its error text after a click. A failed tool with error text renders the line inside a button
 * and the error card below it while expanded; a denied tool or a failure without text is not clickable. The state is
 * kept in the expansion memory under `err:<part id>`.
 */
export function ErrorToggle(props: { view: ToolView; partId?: string; children: JSX.Element }) {
  const memory = useExpansion();
  const key = () => (props.partId ? errorKey(props.partId) : undefined);
  const [open, setOpenSignal] = createSignal((key() ? memory?.get(key()!) : undefined) ?? false);
  const errorText = () => (isDenied(props.view.error) ? undefined : props.view.error);
  const state = () => errorView(props.view.status, errorText(), open());
  const toggle = () => {
    const next = !open();
    setOpenSignal(next);
    const k = key();
    if (k) memory?.set(k, next);
  };
  return (
    <>
      <Show when={state().clickable} fallback={props.children}>
        <button
          type="button"
          data-error-toggle
          aria-expanded={open()}
          onClick={toggle}
          class="block w-full min-w-0 rounded text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          {props.children}
        </button>
      </Show>
      <Show when={state().showText}>
        <div class="mt-1">
          <ToolErrorCard view={props.view} />
        </div>
      </Show>
    </>
  );
}
/** Standalone one-line row. */
export function InlineToolRow(props: { view: ToolView; partId?: string }) {
  return (
    <div data-part="tool" data-status={props.view.status} class="px-1 py-0.5">
      <ErrorToggle view={props.view} partId={props.partId}>
        <InlineLine view={props.view} />
      </ErrorToggle>
    </div>
  );
}
/** Block tool header (edit, patch) that is `danger` when failed and shows its error text after a click. */
export function BlockErrorRow(props: { view: ToolView; partId?: string; text: string }) {
  return (
    <div data-part="tool" data-status={props.view.status} class="px-1 py-0.5">
      <ErrorToggle view={props.view} partId={props.partId}>
        <BlockHeaderText text={props.text} status={props.view.status} danger={props.view.status === "error" && !isDenied(props.view.error)} />
      </ErrorToggle>
    </div>
  );
}
