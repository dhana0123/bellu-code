import { Show } from "solid-js";
import { useDock } from "../../shell/right-dock";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import type { ToolRendererProps } from "./types";

/** Renderer for `artifact`: title and version from metadata, and an Open control that shows it in the dock. */
export function ArtifactRenderer(props: ToolRendererProps) {
  const dock = useDock();
  const meta = () => props.view.metadata;
  const id = () => (typeof meta()?.artifact_id === "string" ? (meta()!.artifact_id as string) : "");
  const title = () => (typeof meta()?.title === "string" ? (meta()!.title as string) : "");
  const version = () => (typeof meta()?.version === "number" ? (meta()!.version as number) : undefined);
  const open = () => {
    dock?.selectArtifact(id());
    dock?.openTool("artifacts");
  };
  return (
    <Show when={id()} fallback={<GenericRenderer {...props} />}>
      <Collapsible
        part="tool"
        status={props.view.status}
        header={
          <>
            <StatusIcon status={props.view.status} />
            <span class="font-mono text-xs">artifact</span>
            <span class="min-w-0 truncate text-xs text-muted-foreground" data-artifact-title>{title() || id()}</span>
            <Show when={version() !== undefined}>
              <span class="shrink-0 text-xs text-muted-foreground" data-artifact-version>v{version()}</span>
            </Show>
          </>
        }
        aside={
          <button
            type="button"
            data-artifact-open={id()}
            onClick={open}
            class="me-2 inline-flex h-6 shrink-0 items-center rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            Open
          </button>
        }
      >
        <Show when={props.view.output}>
          <pre data-tool-output class="overflow-x-auto rounded-md bg-layer-2 p-2 font-mono text-xs">{props.view.output}</pre>
        </Show>
        <Show when={props.view.error}>
          <pre data-tool-error role="alert" class="overflow-x-auto rounded-md bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
        </Show>
      </Collapsible>
    </Show>
  );
}
