import { For, Show } from "solid-js";
import { Card, CardContent } from "@bellucode/ui";
import type { Evidence, Finding } from "./store";

/** The code location of a finding: its first file evidence, or the first evidence that has a line. */
export function findingLocation(finding: Pick<Finding, "evidence">): Evidence | undefined {
  return (
    finding.evidence.find((item) => item.kind === "file" && item.ref) ??
    finding.evidence.find((item) => item.line !== undefined && item.ref)
  );
}

/** `path:line`, or just the path when the evidence has no line. */
export const fileHref = (path: string, line: number | undefined) => (line === undefined ? path : `${path}:${line}`);

/**
 * The file tab: the location of a finding and the excerpt the scanner kept. The server has no file-read route,
 * so the tab shows the evidence that came with the finding and does not fetch the file.
 */
export function FileTab(props: { location: Evidence | undefined }) {
  return (
    <div data-slot="dock-file" class="flex flex-col gap-3 p-4">
      <Show when={props.location} fallback={<p data-slot="empty" class="m-0 text-sm text-muted-foreground">This finding has no file location.</p>}>
        {(location) => {
          const lines = () => (location().excerpt ?? "").replace(/\n+$/, "").split("\n");
          const first = () => (location().line === undefined ? 1 : location().line!);
          return (
            <>
              <p data-slot="file-path" class="m-0 break-all">
                <code class="font-mono text-xs">{fileHref(location().ref, location().line)}</code>
              </p>
              <Show when={location().excerpt?.trim()} fallback={<p data-slot="empty" class="m-0 text-sm text-muted-foreground">No code excerpt was recorded.</p>}>
                <Card>
                <CardContent class="p-0">
                <pre data-slot="file-excerpt" class="m-0 overflow-auto p-3 font-mono text-xs">
                  <For each={lines()}>
                    {(text, index) => (
                      <div data-line={first() + index()} data-selected-line={index() === 0 ? "true" : undefined}>
                        <span aria-hidden="true" class="text-muted-foreground">{first() + index()} </span>
                        {text}
                      </div>
                    )}
                  </For>
                </pre>
                </CardContent>
                </Card>
              </Show>
            </>
          );
        }}
      </Show>
    </div>
  );
}
