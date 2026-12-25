import { createResource, Show } from "solid-js";
import { useCopy } from "../use-copy";
import { getHighlightClient } from "./highlight-client";

/** A fenced code block: plain text until Shiki output is ready (or forever when unsupported), with a copy button. */
export function CodeBlock(props: { code: string; lang?: string }) {
  const { copy, state, message } = useCopy();
  const [html] = createResource(
    () => (props.lang ? { code: props.code, lang: props.lang } : null),
    async (src) => {
      const out = await getHighlightClient().highlight(src.code, src.lang);
      // A late result after the environment is gone must not render into a missing document.
      return typeof document === "undefined" ? undefined : out;
    },
  );
  const label = () => (state() === "copied" ? "Copied" : state() === "failed" ? "Copy failed" : "Copy");
  return (
    <div class="my-3 overflow-hidden rounded-lg border border-border bg-muted" data-code-block>
      <div class="flex items-center justify-between border-b border-border px-3 py-1 text-xs text-muted-foreground">
        <span data-code-lang>{props.lang ?? ""}</span>
        <button
          type="button"
          aria-label="Copy code"
          class="rounded-md px-2 py-0.5 hover:bg-background hover:text-foreground focus-visible:outline-2"
          onClick={() => void copy(props.code)}
        >
          {label()}
        </button>
        <span class="sr-only" role="status" aria-live="polite">
          {message()}
        </span>
      </div>
      <Show
        when={html.latest}
        fallback={
          <pre class="overflow-x-auto p-3 text-[13px]">
            <code>{props.code}</code>
          </pre>
        }
      >
        {(h) => <div class="overflow-x-auto p-3 text-[13px] [&_pre]:bg-transparent [&_pre]:p-0" data-highlighted innerHTML={h()} />}
      </Show>
    </div>
  );
}
