import { createEffect, createSignal, For, on, Show } from "solid-js";
import type { FindingsApi, SourceWindow } from "@bellucode/client";
import { ChevronRight } from "lucide-solid";
import { CodeView } from "../session/code-view";
import { crumbs } from "../session/files-panel";
import { defaultFindingsApi, findingLocation } from "./location";
import { sourceMark } from "./source-view";
import type { Evidence, Finding } from "./store";

type Source = { id: string; state: "loading" } | { id: string; state: "ready"; window: SourceWindow } | { id: string; state: "failed" };

const NOTE = "m-0 px-3 py-4 text-[13px] text-muted-foreground";

/**
 * The finding's file, laid out like the session file viewer: a path bar, then the whole file (read by the server,
 * up to 1 MiB) with the finding's lines marked and scrolled into view. When the read fails it shows the excerpt the
 * scanner kept. Responses for a previous selection are ignored.
 */
export function FileTab(props: { id: string; finding: Pick<Finding, "evidence">; api?: FindingsApi }) {
  const location = () => findingLocation(props.finding);
  const [source, setSource] = createSignal<Source | undefined>();
  let fallbackApi: FindingsApi | undefined;
  createEffect(
    on(
      () => [props.id, location() !== undefined] as const,
      ([id, has]) => {
        if (!has) {
          setSource(undefined);
          return;
        }
        setSource({ id, state: "loading" });
        (props.api ?? (fallbackApi ??= defaultFindingsApi()))
          .source(id, { full: true })
          .then((window) => setSource((s) => (s?.id === id ? { id, state: "ready", window } : s)))
          .catch(() => setSource((s) => (s?.id === id ? { id, state: "failed" } : s)));
      },
    ),
  );
  const current = () => {
    const s = source();
    return s?.id === props.id ? s : undefined;
  };
  const ready = () => {
    const s = current();
    return s?.state === "ready" ? s.window : undefined;
  };
  return (
    <div data-slot="dock-file" class="flex h-full min-h-0 flex-col">
      <Show when={location()} fallback={<p data-slot="empty" class={NOTE}>This finding has no file location.</p>}>
        {(loc) => (
          <>
            <nav
              aria-label="File path"
              data-slot="file-path"
              class="flex h-8 shrink-0 items-center gap-0.5 overflow-x-auto border-b border-hairline px-3 text-[12px] text-muted-foreground"
            >
              <For each={crumbs(loc().ref)}>
                {(part, i) => (
                  <>
                    <Show when={i() > 0}>
                      <ChevronRight size={12} class="shrink-0 text-icon-muted" />
                    </Show>
                    <span class={i() === crumbs(loc().ref).length - 1 ? "shrink-0 text-foreground" : "shrink-0"}>{part}</span>
                  </>
                )}
              </For>
              <Show when={loc().line}>
                {(line) => <span class="ms-1 shrink-0 tabular-nums">:{line()}</span>}
              </Show>
            </nav>
            <Show
              when={ready()}
              fallback={
                <Show when={current()?.state === "failed"} fallback={<p data-slot="loading" class={NOTE}>Loading…</p>}>
                  <p data-slot="file-error" role="alert" class={NOTE}>
                    Could not read the file.
                  </p>
                  <Excerpt location={loc()} />
                </Show>
              }
            >
              {(window) => (
                <>
                  <Show when={window().truncated}>
                    <p data-slot="file-truncated" class="m-0 px-3 pt-1 text-[12px] leading-4 text-muted-foreground">
                      This file is large, so only the first part is shown.
                    </p>
                  </Show>
                  <div data-slot="file-source" class="flex min-h-0 flex-1 flex-col">
                    <CodeView
                      path={window().path || loc().ref}
                      lines={window().lines}
                      firstLine={window().firstLine}
                      mark={sourceMark(window(), props.finding)}
                    />
                  </div>
                </>
              )}
            </Show>
          </>
        )}
      </Show>
    </div>
  );
}

/** The excerpt the scanner stored with the finding, starting at its evidence line. */
function Excerpt(props: { location: Evidence }) {
  const lines = () => (props.location.excerpt ?? "").replace(/\n+$/, "").split("\n");
  const first = () => props.location.line ?? 1;
  return (
    <Show when={props.location.excerpt?.trim()} fallback={<p data-slot="empty" class={NOTE}>No code excerpt was recorded.</p>}>
      <div data-slot="file-excerpt" class="flex min-h-0 flex-1 flex-col">
        <CodeView path={props.location.ref} lines={lines()} firstLine={first()} mark={{ start: first() }} />
      </div>
    </Show>
  );
}
