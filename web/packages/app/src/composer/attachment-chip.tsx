import { X } from "lucide-solid";
import { createEffect, createSignal, onCleanup, Show } from "solid-js";
import { classifyFile } from "./logic/attachments";

/** File size as a short human string, e.g. 1.5 KB. */
export function humanSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1).replace(/\.0$/, "")} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1).replace(/\.0$/, "")} MB`;
}

/** One attached file: thumbnail for images, name, size and a remove button. */
export function AttachmentChip(props: { file: File; onRemove: () => void }) {
  const [thumb, setThumb] = createSignal<string | null>(null);
  createEffect(() => {
    const file = props.file;
    if (classifyFile(file) !== "image" || typeof URL.createObjectURL !== "function") {
      setThumb(null);
      return;
    }
    const url = URL.createObjectURL(file);
    setThumb(url);
    onCleanup(() => URL.revokeObjectURL(url));
  });
  return (
    <span
      data-attachment-chip={props.file.name}
      class="inline-flex h-7 max-w-[220px] items-center gap-1.5 rounded-md border border-hairline bg-layer-2 ps-1.5 pe-0.5 text-[12px] leading-4 text-foreground"
    >
      <Show when={thumb()}>{(src) => <img src={src()} alt="" class="size-5 shrink-0 rounded-md object-cover" />}</Show>
      <span class="min-w-0 truncate">{props.file.name}</span>
      <span class="shrink-0 text-muted-foreground">{humanSize(props.file.size)}</span>
      <button
        type="button"
        aria-label={`Remove ${props.file.name}`}
        onClick={() => props.onRemove()}
        class="inline-flex size-5 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <X size={12} />
      </button>
    </span>
  );
}
