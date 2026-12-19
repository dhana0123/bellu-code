import type { ProjectUpdateRequest } from "@bellucode/client";
import { Button, cn, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Input, ProjectTile } from "@bellucode/ui";
import { createSignal, For, Show } from "solid-js";
import { describeError } from "../shell/errors";
import type { ProjectEntry } from "../shell/logic/projects";
import { tileHue } from "../shell/logic/projects";
import { diffProject, type ProjectForm } from "./logic/diff";
import { PALETTE } from "./logic/palette";
import type { ProjectsStore } from "./store";

type Color = ProjectForm["color"];

/** Name, colour and read-only root of a project. Saves only the fields that changed. */
export function EditProjectForm(props: {
  project: ProjectEntry;
  store: Pick<ProjectsStore, "update">;
  onDone: () => void;
  onCancel: () => void;
}) {
  const original = (): ProjectForm => ({ name: props.project.name, color: props.project.color as Color });
  const [name, setName] = createSignal(props.project.name);
  const [color, setColor] = createSignal<Color>(props.project.color as Color);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string>();
  const patch = (): ProjectUpdateRequest => diffProject(original(), { name: name(), color: color() });
  const changed = () => Object.keys(patch()).length > 0;
  const valid = () => name().trim().length > 0;

  const save = async (event: SubmitEvent) => {
    event.preventDefault();
    if (!valid() || busy()) return;
    const body = patch();
    if (Object.keys(body).length === 0) {
      props.onDone();
      return;
    }
    setBusy(true);
    setError(undefined);
    try {
      await props.store.update(props.project.key, body);
      props.onDone();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form data-slot="edit-project-form" class="grid gap-4" onSubmit={save}>
      <label class="grid gap-1.5 text-sm">
        <span class="text-muted-foreground">Name</span>
        <Input
          data-field="name"
          value={name()}
          maxLength={128}
          onInput={(e) => setName(e.currentTarget.value)}
          aria-invalid={!valid()}
        />
      </label>
      <div class="grid gap-1.5 text-sm">
        <span id="project-colour-label" class="text-muted-foreground">Colour</span>
        <div role="radiogroup" aria-labelledby="project-colour-label" class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            role="radio"
            data-color=""
            aria-checked={color() === ""}
            class={cn(
              "h-7 rounded-md border px-2 text-[13px] leading-4 text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
              color() === "" ? "border-ring bg-selected" : "border-hairline",
            )}
            onClick={() => setColor("")}
          >
            Automatic
          </button>
          <For each={PALETTE}>
            {(hue) => (
              <button
                type="button"
                role="radio"
                data-color={hue}
                aria-checked={color() === hue}
                aria-label={hue}
                title={hue}
                class={cn(
                  "flex size-7 items-center justify-center rounded-md border transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  color() === hue ? "border-ring bg-selected" : "border-hairline",
                )}
                onClick={() => setColor(hue)}
              >
                <ProjectTile hue={hue} label={hue} size={20} />
              </button>
            )}
          </For>
        </div>
        <Show when={color() === ""}>
          <span class="flex items-center gap-2 text-[12px] leading-4 text-muted-foreground">
            <ProjectTile hue={tileHue(props.project.key)} label="automatic" />
            Automatic colour
          </span>
        </Show>
      </div>
      <div class="grid gap-1.5 text-sm">
        <span class="text-muted-foreground">Folder</span>
        <p data-slot="project-root" class="break-all rounded-md bg-layer-1 px-2 py-1.5 text-[13px] leading-4 text-foreground">
          {props.project.root}
        </p>
      </div>
      <Show when={error()}>
        {(message) => (
          <p role="alert" data-slot="edit-error" class="text-[13px] leading-4 text-destructive">
            {message()}
          </p>
        )}
      </Show>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={() => props.onCancel()}>
          Cancel
        </Button>
        <Button type="submit" disabled={!valid() || !changed() || busy()}>
          Save
        </Button>
      </DialogFooter>
    </form>
  );
}

/** Edit dialog of a project; `project` undefined means closed. */
export function EditProjectDialog(props: {
  project: ProjectEntry | undefined;
  store: Pick<ProjectsStore, "update">;
  onClose: () => void;
}) {
  return (
    <Dialog open={props.project !== undefined} onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent data-slot="edit-project-dialog">
        <Show when={props.project} keyed>
          {(project) => (
            <>
              <DialogHeader>
                <DialogTitle>Edit project</DialogTitle>
                <DialogDescription>Rename the project or choose its colour.</DialogDescription>
              </DialogHeader>
              <EditProjectForm project={project} store={props.store} onDone={props.onClose} onCancel={props.onClose} />
            </>
          )}
        </Show>
      </DialogContent>
    </Dialog>
  );
}
