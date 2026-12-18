import { cn } from "@bellucode/ui";
import { ArrowUp, AudioLines, ChevronUp, Mic, Plus, Square } from "lucide-solid";
import { createSignal, Show, type JSX } from "solid-js";

const ICON_BUTTON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";
const CHIP =
  "inline-flex h-6 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

export interface PromptComposerProps {
  placeholder?: string;
  modelLabel?: string;
  /** Grows from one line to this many before scrolling. */
  maxRows?: number;
  ref?: (el: HTMLTextAreaElement) => void;
  class?: string;
  /**
   * When set, Enter and the send button call it; resolve true to clear the box.
   * `queue` is true for Mod+Enter (Cmd or Ctrl), which asks to queue the prompt behind a running turn.
   */
  onSubmit?: (text: string, options: { queue: boolean }) => Promise<boolean> | boolean;
  /** While true a stop button is shown; sending stays available once there is text. */
  busy?: boolean;
  onStop?: () => void;
  /** Replaces the model chip, e.g. with a model picker, or a link when no model is available. */
  modelSlot?: JSX.Element;
  /** Shown after the attach button, e.g. an agent picker. */
  agentSlot?: JSX.Element;
  /** Disables sending (Enter and the send button) while true. */
  sendDisabled?: boolean;
  /** Receives a function that replaces the text in the box, e.g. with an undone prompt. */
  draftRef?: (set: (text: string) => void) => void;
}

/**
 * Prompt box: text area on top, a footer with attach, model, voice and send.
 * The send button shows a voice-mode glyph while empty and an arrow once there is text.
 */
export function PromptComposer(props: PromptComposerProps) {
  const [text, setText] = createSignal("");
  props.draftRef?.(setText);
  const rows = () => Math.min(props.maxRows ?? 8, Math.max(1, text().split("\n").length));
  const hasText = () => text().trim().length > 0;
  const submit = async (queue = false) => {
    if (!props.onSubmit || !hasText() || props.sendDisabled) return;
    if (await props.onSubmit(text().trim(), { queue })) setText("");
  };

  return (
    <div
      data-component="prompt-composer"
      class={cn(
        "flex flex-col rounded-lg border border-hairline bg-layer-1 transition-colors duration-120 focus-within:border-hairline-strong",
        props.class,
      )}
    >
      <textarea
        ref={props.ref}
        rows={rows()}
        value={text()}
        onInput={(e) => setText(e.currentTarget.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey && !e.isComposing && props.onSubmit) {
            e.preventDefault();
            void submit(e.metaKey || e.ctrlKey);
          }
        }}
        aria-label="Prompt"
        placeholder={props.placeholder ?? "Plan, build, / for skills, @ for context"}
        class="max-h-[200px] min-h-[44px] w-full resize-none bg-transparent px-3 pt-3 pb-2 text-[13px] leading-5 text-foreground outline-none placeholder:text-muted-foreground"
      />
      <div class="flex items-center gap-1 px-2 pb-2">
        <button type="button" aria-label="Add context" class={cn(ICON_BUTTON, "size-6 rounded-md bg-layer-3")}>
          <Plus size={14} />
        </button>
        {props.agentSlot}
        <span class="flex-1" />
        <Show
          when={props.modelSlot}
          fallback={
            <button type="button" data-model-chip class={CHIP}>
              {props.modelLabel ?? "Default model"}
              <ChevronUp size={12} class="text-icon-muted" />
            </button>
          }
        >
          {props.modelSlot}
        </Show>
        <button type="button" aria-label="Dictate" class={ICON_BUTTON}>
          <Mic size={15} />
        </button>
        <Show when={props.busy}>
          <button
            type="button"
            aria-label="Stop"
            onClick={() => props.onStop?.()}
            class={cn(
              "inline-flex size-7 shrink-0 items-center justify-center rounded-md transition-colors duration-120 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
              // With text the send button is the main action and Stop steps back.
              hasText() ? "bg-layer-3 text-foreground hover:bg-hover" : "bg-foreground text-background hover:opacity-90",
            )}
          >
            <Square size={11} class="fill-current" />
          </button>
        </Show>
        <Show when={!props.busy || hasText()}>
          <button
            type="button"
            aria-label={hasText() ? "Send" : "Voice mode"}
            disabled={props.sendDisabled}
            onClick={() => void submit()}
            class="inline-flex size-7 shrink-0 items-center justify-center rounded-md bg-foreground text-background transition-opacity duration-120 hover:opacity-90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-40"
          >
            <Show when={hasText()} fallback={<AudioLines size={15} />}>
              <ArrowUp size={16} />
            </Show>
          </button>
        </Show>
      </div>
    </div>
  );
}
