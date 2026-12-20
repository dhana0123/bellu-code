import type { SessionFile } from "@bellucode/client";
import { createResource, Match, Show, Switch } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { CodeView, type LineHighlighter } from "./code-view";

export { langFromPath, splitHighlighted, type LineHighlighter } from "./code-view";
const NOTE = "px-3 py-4 text-[13px] text-muted-foreground";

function statusOf(error: unknown): number | undefined {
  return typeof error === "object" && error !== null && "status" in error ? Number((error as { status: unknown }).status) : undefined;
}

type Loaded = { kind: "ok"; file: SessionFile } | { kind: "missing" } | { kind: "error"; message: string };

/** A text file of the session's workspace as numbered lines; `line` is scrolled into view and marked. */
export function FileViewer(props: {
  sessionId: string;
  path: string;
  line?: number | null;
  highlight?: LineHighlighter;
  lineNumbers?: boolean;
  wrap?: boolean;
  /** Hides the path line above the code; the files panel shows the path in its own bar. */
  hidePath?: boolean;
}) {
  const client = useClient();
  const [loaded] = createResource(
    () => ({ id: props.sessionId, path: props.path }),
    async (src): Promise<Loaded> => {
      try {
        return { kind: "ok", file: await client.session.file(src.id, { path: src.path }) };
      } catch (e) {
        return statusOf(e) === 404 ? { kind: "missing" } : { kind: "error", message: describeError(e) };
      }
    },
  );
  const lines = (file: SessionFile) => file.content.split("\n");
  return (
    <div data-file-viewer class="flex min-h-0 flex-1 flex-col">
      <Show when={loaded()} fallback={<p class={NOTE}>Loading…</p>}>
        {(result) => (
          <Switch>
            <Match when={result().kind === "missing"}>
              <p data-file-missing class={NOTE}>File not found</p>
            </Match>
            <Match when={result().kind === "error"}>
              <p data-file-error role="alert" class={NOTE}>{(result() as { message: string }).message}</p>
            </Match>
            <Match when={result().kind === "ok" && (result() as { file: SessionFile }).file.binary}>
              <p data-file-binary class={NOTE}>Binary file</p>
            </Match>
            <Match when={result().kind === "ok" && (result() as { file: SessionFile }).file}>
              {(() => {
                const file = () => (result() as { file: SessionFile }).file;
                return (
                  <>
                    <Show when={!props.hidePath}>
                      <p class="truncate px-3 py-1 font-mono text-[12px] leading-5 text-muted-foreground">{props.path}</p>
                    </Show>
                    <Show when={file().truncated}>
                      <p data-file-truncated class="px-3 pb-1 text-[12px] leading-4 text-muted-foreground">
                        This file is large, so only the first part is shown.
                      </p>
                    </Show>
                    <CodeView
                      path={props.path}
                      lines={lines(file())}
                      mark={props.line ? { start: props.line } : null}
                      highlight={props.highlight}
                      lineNumbers={props.lineNumbers}
                      wrap={props.wrap}
                    />
                  </>
                );
              })()}
            </Match>
          </Switch>
        )}
      </Show>
    </div>
  );
}
