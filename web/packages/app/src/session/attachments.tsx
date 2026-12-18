import { Dialog, DialogContent, DialogTitle, DialogTrigger } from "@bellucode/ui";
import { Paperclip } from "lucide-solid";
import { createSignal, Show } from "solid-js";
import { imageSrc, type AttachmentView } from "./logic/attachments";

export function AttachmentCard(props: { name: string }) {
  return (
    <div data-part="attachment" class="inline-flex items-center gap-2 rounded-md border border-hairline bg-layer-1 px-3 py-2 text-sm text-muted-foreground">
      <Paperclip class="size-4 shrink-0" aria-hidden="true" />
      <span class="truncate">{props.name}</span>
    </div>
  );
}

/** Inline image capped at 320px; click opens the full image. A load failure falls back to the card. */
export function ImagePreview(props: { name: string; src: string }) {
  const [failed, setFailed] = createSignal(false);
  return (
    <Show when={!failed()} fallback={<AttachmentCard name={props.name} />}>
      <Dialog>
        <DialogTrigger data-part="attachment" data-kind="image" class="block rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" aria-label={`Open image ${props.name}`}>
          <img src={props.src} alt={props.name} class="max-h-80 max-w-full rounded-md border border-hairline object-contain" onError={() => setFailed(true)} />
        </DialogTrigger>
        <DialogContent class="max-w-4xl">
          <DialogTitle class="truncate text-sm">{props.name}</DialogTitle>
          <img src={props.src} alt={props.name} class="max-h-[80vh] max-w-full rounded-md object-contain" />
        </DialogContent>
      </Dialog>
    </Show>
  );
}

export function AttachmentView(props: { attachment: AttachmentView }) {
  const src = () => imageSrc(props.attachment);
  return (
    <Show when={src()} fallback={<AttachmentCard name={props.attachment.name} />}>
      {(s) => <ImagePreview name={props.attachment.name} src={s()} />}
    </Show>
  );
}
