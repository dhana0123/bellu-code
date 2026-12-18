import type { Artifact, ArtifactPreview } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { ChevronLeft, LayoutTemplate, Trash2 } from "lucide-solid";
import { createEffect, createSignal, For, Match, on, onCleanup, onMount, Show, Switch } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { describeError } from "../shell/errors";
import { applyArtifactEvent, artifactSummary, dataUrl, previewKind } from "./logic/artifact";
import { MarkdownView } from "./markdown-view";

const ACTION =
  "inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";

/**
 * Renders an artifact's entry. HTML and SVG run in a sandboxed frame from `srcdoc`: scripts
 * may run, but the frame has an opaque origin, so it cannot read the app or call the server.
 */
function Preview(props: { preview: ArtifactPreview }) {
  const kind = () => previewKind(props.preview.entry, props.preview.content_type, props.preview.encoding);
  return (
    <Switch fallback={<pre data-artifact-text class="min-h-0 flex-1 overflow-auto whitespace-pre-wrap p-3 font-mono text-[12px] leading-5 text-foreground">{props.preview.content}</pre>}>
      <Match when={kind() === "html" || kind() === "svg"}>
        <iframe
          data-artifact-frame
          title={props.preview.entry}
          sandbox="allow-scripts"
          referrerpolicy="no-referrer"
          srcdoc={props.preview.content}
          class="min-h-0 w-full flex-1 border-0 bg-background"
        />
      </Match>
      <Match when={kind() === "image"}>
        <div class="flex min-h-0 flex-1 items-center justify-center overflow-auto bg-layer-1 p-3">
          <img data-artifact-image alt={props.preview.entry} src={dataUrl(props.preview.content_type, props.preview.content)} class="max-h-full max-w-full object-contain" />
        </div>
      </Match>
      <Match when={kind() === "binary"}>
        <p data-artifact-binary class="px-3 py-4 text-[13px] text-muted-foreground">
          {props.preview.entry} is a binary file ({props.preview.content_type}) and cannot be shown here.
        </p>
      </Match>
      <Match when={kind() === "markdown"}>
        <div class="min-h-0 flex-1 overflow-y-auto p-3">
          <MarkdownView text={props.preview.content} />
        </div>
      </Match>
    </Switch>
  );
}

/** The artifacts of a session: pages, charts and reports the agent made, one open at a time. */
export function ArtifactsPanel(props: { sessionId: string; selectedId?: string | null }) {
  const client = useClient();
  const events = useEvents();
  const [list, setList] = createSignal<readonly Artifact[]>([]);
  const [open, setOpen] = createSignal<string | null>(null);
  const [preview, setPreview] = createSignal<ArtifactPreview | null>(null);
  const [error, setError] = createSignal<string | null>(null);

  const load = async () => {
    try {
      setList((await client.artifact.list({ session_id: props.sessionId })).data ?? []);
      setError(null);
    } catch (e) {
      setError(describeError(e));
    }
  };
  const current = () => list().find((a) => a.id === open());
  const loadPreview = async (id: string) => {
    try {
      setPreview(await client.artifact.preview(id));
      setError(null);
    } catch (e) {
      setPreview(null);
      setError(describeError(e));
    }
  };
  onMount(() => {
    void load();
    const off = events.listen((event) => {
      const next = applyArtifactEvent(list(), props.sessionId, event);
      if (!next) return;
      setList(next);
      // The newest artifact opens by itself; the open one follows its updates.
      if (event.type === "artifact.updated" && (open() === null || open() === event.data.artifact.id)) setOpen(event.data.artifact.id);
      if (open() && !next.some((a) => a.id === open())) setOpen(null);
    });
    onCleanup(off);
  });
  createEffect(on(() => props.selectedId, (id) => id && setOpen(id)));
  createEffect(on(() => [open(), current()?.version] as const, ([id]) => (id ? void loadPreview(id) : setPreview(null))));

  return (
    <section data-component="artifacts-panel" aria-label="Artifacts" class="flex min-h-0 flex-1 flex-col">
      <Show
        when={current()}
        fallback={
          <>
            <Show when={error()}>
              <p role="alert" class="px-3 py-2 text-[12px] leading-4 text-danger">{error()}</p>
            </Show>
            <Show
              when={list().length > 0}
              fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">The agent has not made any artifacts in this session.</p>}
            >
              <ul class="min-h-0 flex-1 overflow-y-auto">
                <For each={[...list()].reverse()}>
                  {(a) => (
                    <li class="border-b border-hairline last:border-b-0">
                      <button
                        type="button"
                        data-artifact={a.id}
                        onClick={() => setOpen(a.id)}
                        class="flex w-full min-w-0 items-center gap-2 px-3 py-2 text-start transition-colors duration-120 hover:bg-hover focus-visible:bg-hover focus-visible:outline-none"
                      >
                        <LayoutTemplate size={14} class="shrink-0 text-icon-muted" />
                        <span class="min-w-0 flex-1">
                          <span class="block truncate text-[13px] leading-4 text-foreground">{a.title}</span>
                          <span class="block truncate text-[11px] leading-4 text-fg-faint">{artifactSummary(a)} · v{a.version}</span>
                        </span>
                      </button>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          </>
        }
      >
        {(a) => (
          <>
            <div class="flex h-9 shrink-0 items-center gap-1 border-b border-hairline px-2 text-[12px] leading-4">
              <button type="button" aria-label="All artifacts" title="All artifacts" class={ACTION} onClick={() => setOpen(null)}>
                <ChevronLeft size={13} />
              </button>
              <span data-artifact-title class="min-w-0 flex-1 truncate text-foreground">{a().title}</span>
              <span class="shrink-0 font-mono text-[11px] text-fg-faint">{a().entry} · v{a().version}</span>
              <button
                type="button"
                aria-label="Delete artifact"
                title="Delete artifact"
                class={cn(ACTION, "hover:text-danger")}
                onClick={async () => {
                  try {
                    await client.artifact.delete(a().id);
                    setList(list().filter((x) => x.id !== a().id));
                    setOpen(null);
                  } catch (e) {
                    setError(describeError(e));
                  }
                }}
              >
                <Trash2 size={12} />
              </button>
            </div>
            <Show when={error()}>
              <p role="alert" class="px-3 py-2 text-[12px] leading-4 text-danger">{error()}</p>
            </Show>
            <Show when={preview()} keyed>
              {(p) => <Preview preview={p} />}
            </Show>
          </>
        )}
      </Show>
    </section>
  );
}
