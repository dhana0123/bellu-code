import { Show, createSignal, onCleanup, onMount } from "solid-js";
import { Button } from "@bellucode/ui";
import { useCopy } from "../use-copy";
import { enqueueMermaid, nextMermaidId } from "./mermaid-queue";

export const MERMAID_ROOT_MARGIN = "400px";
export const MERMAID_FAILURE = "Diagram could not be drawn";

// Mermaid theme variable -> app CSS custom property.
const THEME_VARS: Record<string, string> = {
  background: "--bellu-canvas",
  primaryColor: "--bellu-layer-2",
  primaryTextColor: "--bellu-fg",
  primaryBorderColor: "--bellu-hairline-strong",
  secondaryColor: "--bellu-layer-3",
  tertiaryColor: "--bellu-layer-1",
  lineColor: "--bellu-icon-muted",
  textColor: "--bellu-fg",
  mainBkg: "--bellu-layer-2",
  nodeBorder: "--bellu-hairline-strong",
  clusterBkg: "--bellu-layer-1",
  clusterBorder: "--bellu-hairline",
  edgeLabelBackground: "--bellu-layer-1",
};

function themeVariables(): Record<string, string> {
  const css = getComputedStyle(document.documentElement);
  const out: Record<string, string> = {};
  for (const [key, name] of Object.entries(THEME_VARS)) {
    const value = css.getPropertyValue(name).trim();
    if (value) out[key] = value;
  }
  return out;
}

/** Mermaid diagram with lazy loading, queued rendering, sanitised SVG and a source toggle. */
export function MermaidBlock(props: { source: string }) {
  let host!: HTMLDivElement;
  let svgEl!: HTMLDivElement;
  const [failed, setFailed] = createSignal(false);
  const [showSource, setShowSource] = createSignal(false);
  const [started, setStarted] = createSignal(false);
  const diagram = useCopy();
  let disposed = false;
  let generation = 0;

  const draw = async () => {
    const gen = ++generation;
    try {
      const svg = await enqueueMermaid(async () => {
        const [{ default: mermaid }, { default: DOMPurify }] = await Promise.all([import("mermaid"), import("dompurify")]);
        mermaid.initialize({
          startOnLoad: false,
          securityLevel: "strict",
          theme: "base",
          themeVariables: themeVariables(),
        });
        const result = await mermaid.render(nextMermaidId(), props.source);
        return DOMPurify.sanitize(result.svg, { USE_PROFILES: { svg: true, svgFilters: true } });
      });
      if (disposed || gen !== generation) return;
      svgEl.innerHTML = svg;
      setFailed(false);
    } catch {
      if (disposed || gen !== generation) return;
      svgEl.innerHTML = "";
      setFailed(true);
    }
  };

  onMount(() => {
    const start = () => {
      if (started()) return;
      setStarted(true);
      void draw();
    };
    let io: IntersectionObserver | undefined;
    if (typeof IntersectionObserver === "undefined") {
      start();
    } else {
      io = new IntersectionObserver(
        (entries) => {
          if (entries.some((e) => e.isIntersecting)) {
            start();
            io?.disconnect();
          }
        },
        { rootMargin: MERMAID_ROOT_MARGIN },
      );
      io.observe(host);
    }
    let dark = document.documentElement.classList.contains("dark");
    const mo = new MutationObserver(() => {
      const now = document.documentElement.classList.contains("dark");
      if (now === dark) return;
      dark = now;
      if (started()) void draw();
    });
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
    onCleanup(() => {
      disposed = true;
      io?.disconnect();
      mo.disconnect();
    });
  });

  return (
    <div ref={host} data-mermaid-block class="my-2 rounded-lg border border-hairline bg-layer-1">
      <div class="flex items-center justify-end gap-1 px-2 py-1">
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-pressed={showSource()}
          onClick={() => setShowSource((v) => !v)}
        >
          Source
        </Button>
        <Show when={showSource()}>
          <Button type="button" size="sm" variant="ghost" onClick={() => void diagram.copy(props.source)}>
            {diagram.state() === "copied" ? "Copied" : diagram.state() === "failed" ? "Copy failed" : "Copy"}
          </Button>
        </Show>
        <span class="sr-only" role="status" aria-live="polite">
          {diagram.message()}
        </span>
      </div>
      <div
        ref={svgEl}
        role="img"
        aria-label="Diagram"
        data-mermaid-svg
        class="flex justify-center overflow-x-auto px-3 pb-3"
        classList={{ hidden: failed() }}
      />
      <Show when={failed()}>
        <p role="alert" class="px-3 pb-1 text-[12px] text-fg-faint">
          {MERMAID_FAILURE}
        </p>
      </Show>
      <Show when={showSource() || failed()}>
        <pre data-mermaid-source class="overflow-x-auto rounded-md bg-layer-2 mx-3 mb-3 p-2 font-mono text-[12px] leading-5">
          <code>{props.source}</code>
        </pre>
      </Show>
    </div>
  );
}
