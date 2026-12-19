import { Alert, AlertDescription, AlertTitle, Button, cn, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@bellucode/ui";
import { createSignal, Show } from "solid-js";
import { describeError } from "../shell/errors";
import type { ProjectEntry } from "../shell/logic/projects";
import { FolderBrowser } from "./folder-browser";
import type { ProjectsStore } from "./store";

/**
 * Notice for a project whose folder no longer exists. Locate picks a new folder and saves it as the root;
 * Remove closes the project. Shown by the sidebar, the location picker and the Settings projects page.
 * Server text is rendered as text nodes.
 */
export function MissingNotice(props: {
  project: Pick<ProjectEntry, "key" | "name" | "root">;
  store: Pick<ProjectsStore, "update" | "close">;
  class?: string;
}) {
  const [locating, setLocating] = createSignal(false);
  const [path, setPath] = createSignal<string | null>(null);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string>();

  const run = async (action: () => Promise<unknown>, done?: () => void) => {
    if (busy()) return;
    setBusy(true);
    setError(undefined);
    try {
      await action();
      done?.();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  };
  const locate = () => {
    const root = path();
    if (root) void run(() => props.store.update(props.project.key, { root }), () => setLocating(false));
  };
  const remove = () => void run(() => props.store.close(props.project.key));
  const openLocate = () => {
    setPath(null);
    setError(undefined);
    setLocating(true);
  };

  return (
    <Alert variant="warning" data-slot="missing-notice" data-project={props.project.key} class={cn("flex flex-col gap-2 p-2 text-[13px] leading-4", props.class)}>
      <AlertTitle class="mb-0">Folder missing</AlertTitle>
      <AlertDescription class="break-all text-[12px] leading-4">{props.project.root}</AlertDescription>
      <Show when={error() && !locating()}>
        <p role="alert" data-slot="missing-error" class="text-[12px] leading-4">
          {error()}
        </p>
      </Show>
      <div class="flex items-center gap-2">
        <Button type="button" size="sm" variant="outline" data-action="locate" disabled={busy()} onClick={openLocate}>
          Locate
        </Button>
        <Button type="button" size="sm" variant="outline" data-action="remove" disabled={busy()} onClick={remove}>
          Remove
        </Button>
      </div>
      <Dialog open={locating()} onOpenChange={(open) => !open && setLocating(false)}>
        <DialogContent data-slot="locate-dialog">
          <DialogHeader>
            <DialogTitle>Locate folder</DialogTitle>
            <DialogDescription>{`Choose the new folder of ${props.project.name}.`}</DialogDescription>
          </DialogHeader>
          <FolderBrowser start={props.project.root} onChange={setPath} />
          <Show when={error()}>
            <p role="alert" data-slot="locate-error" class="text-[13px] leading-4 text-destructive">
              {error()}
            </p>
          </Show>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setLocating(false)}>
              Cancel
            </Button>
            <Button type="button" data-action="confirm-locate" disabled={busy() || !path()} onClick={locate}>
              Use this folder
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Alert>
  );
}
