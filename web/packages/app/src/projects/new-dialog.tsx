import { RequestError, type ProjectInfo } from "@bellucode/client";
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Input } from "@bellucode/ui";
import { createEffect, createMemo, createSignal, Show } from "solid-js";
import { describeError } from "../shell/errors";
import { FolderBrowser } from "./folder-browser";
import { joinPath, validateFolderName } from "./logic/path";
import type { ProjectsStore } from "./store";

const CONFLICT_MESSAGE = "A folder with that name already exists";

/** Creates a new folder under a parent folder and adds it as a project. */
export function NewDialog(props: {
  open: boolean;
  store: Pick<ProjectsStore, "add">;
  onOpenChange: (open: boolean) => void;
  onAdded: (project: ProjectInfo) => void;
}) {
  const [name, setName] = createSignal("");
  const [parent, setParent] = createSignal("~");
  const [browsing, setBrowsing] = createSignal(false);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string>();
  const [touched, setTouched] = createSignal(false);

  createEffect(() => {
    if (props.open) {
      setName("");
      setParent("~");
      setBrowsing(false);
      setError(undefined);
      setTouched(false);
    }
  });

  const reason = createMemo(() => validateFolderName(name()));
  const parentOk = () => parent().trim() !== "";
  const canCreate = () => reason() === null && parentOk() && !busy();

  const create = async () => {
    if (!canCreate()) return;
    const trimmed = name().trim();
    setBusy(true);
    setError(undefined);
    try {
      const project = await props.store.add(joinPath(parent().trim(), trimmed), { create: true, name: trimmed });
      props.onAdded(project);
      props.onOpenChange(false);
    } catch (e) {
      setError(e instanceof RequestError && e.status === 409 ? CONFLICT_MESSAGE : describeError(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent data-slot="new-dialog">
        <DialogHeader>
          <DialogTitle>New project</DialogTitle>
          <DialogDescription>Create a folder and open it as a project.</DialogDescription>
        </DialogHeader>
        <div class="flex flex-col gap-3">
          <div class="flex flex-col gap-1">
            <label for="new-project-name" class="text-sm text-fg-muted">
              Name
            </label>
            <Input
              id="new-project-name"
              data-slot="new-name"
              value={name()}
              placeholder="my-project"
              onInput={(e) => {
                setName(e.currentTarget.value);
                setTouched(true);
                setError(undefined);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter") void create();
              }}
            />
            <Show when={touched() && reason()}>
              <p data-slot="name-reason" class="text-sm text-danger">
                {reason()}
              </p>
            </Show>
          </div>
          <div class="flex flex-col gap-1">
            <label for="new-project-parent" class="text-sm text-fg-muted">
              Parent folder
            </label>
            <div class="flex gap-2">
              <Input
                id="new-project-parent"
                data-slot="new-parent"
                value={parent()}
                onInput={(e) => {
                  setParent(e.currentTarget.value);
                  setError(undefined);
                }}
              />
              <Button variant="outline" data-slot="browse" onClick={() => setBrowsing((v) => !v)}>
                Browse
              </Button>
            </div>
          </div>
          <Show when={props.open && browsing()}>
            <FolderBrowser start={parent()} onChange={(p) => p && setParent(p)} />
          </Show>
        </div>
        <Show when={error()}>
          <p role="alert" data-slot="new-error" class="text-sm text-danger">
            {error()}
          </p>
        </Show>
        <DialogFooter>
          <Button variant="outline" onClick={() => props.onOpenChange(false)}>
            Cancel
          </Button>
          <Button data-slot="create-project" disabled={!canCreate()} onClick={() => void create()}>
            Create
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
