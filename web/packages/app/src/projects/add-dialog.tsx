import type { ProjectInfo } from "@bellucode/client";
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@bellucode/ui";
import { createEffect, createSignal, Show } from "solid-js";
import { describeError } from "../shell/errors";
import { FolderBrowser } from "./folder-browser";
import type { ProjectsStore } from "./store";

/** Adds an existing folder as a project. A folder that is already a project resolves to that project. */
export function AddDialog(props: {
  open: boolean;
  store: Pick<ProjectsStore, "add">;
  onOpenChange: (open: boolean) => void;
  onAdded: (project: ProjectInfo) => void;
}) {
  const [path, setPath] = createSignal<string | null>(null);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string>();

  createEffect(() => {
    if (props.open) {
      setError(undefined);
      setPath(null);
    }
  });

  const select = async () => {
    const target = path();
    if (!target || busy()) return;
    setBusy(true);
    setError(undefined);
    try {
      const project = await props.store.add(target);
      props.onAdded(project);
      props.onOpenChange(false);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent data-slot="add-dialog">
        <DialogHeader>
          <DialogTitle>Add project</DialogTitle>
          <DialogDescription>Choose a folder to run sessions in.</DialogDescription>
        </DialogHeader>
        <Show when={props.open}>
          <FolderBrowser onChange={setPath} />
        </Show>
        <Show when={error()}>
          <p role="alert" data-slot="add-error" class="text-[12px] text-danger">
            {error()}
          </p>
        </Show>
        <DialogFooter>
          <Button variant="outline" onClick={() => props.onOpenChange(false)}>
            Cancel
          </Button>
          <Button data-slot="select-folder" disabled={!path() || busy()} onClick={() => void select()}>
            Select folder
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
