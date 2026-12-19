import { cn } from "@bellucode/ui";
import { createSignal, Show, type JSX } from "solid-js";

const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes("Files");

/** Wraps the composer: files dragged over it show a drop target, and dropped files go to `onFiles`. */
export function DropZone(props: { onFiles: (files: File[]) => void; children: JSX.Element; class?: string }) {
  const [over, setOver] = createSignal(false);
  // dragenter/leave fire for every child, so count them.
  let depth = 0;
  return (
    <div
      data-component="drop-zone"
      class={cn("relative", props.class)}
      onDragEnter={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        depth++;
        setOver(true);
      }}
      onDragOver={(e) => {
        if (hasFiles(e)) e.preventDefault();
      }}
      onDragLeave={(e) => {
        if (!hasFiles(e)) return;
        depth = Math.max(0, depth - 1);
        if (depth === 0) setOver(false);
      }}
      onDrop={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        depth = 0;
        setOver(false);
        const files = Array.from(e.dataTransfer?.files ?? []);
        if (files.length > 0) props.onFiles(files);
      }}
    >
      {props.children}
      <Show when={over()}>
        <div
          data-drop-target
          class="pointer-events-none absolute inset-0 z-10 flex items-center justify-center rounded-lg border border-dashed border-primary bg-layer-1 text-[13px] text-foreground"
        >
          Drop files to attach
        </div>
      </Show>
    </div>
  );
}
