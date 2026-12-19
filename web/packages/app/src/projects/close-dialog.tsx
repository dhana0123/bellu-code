import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@bellucode/ui";
import { useLocation, useNavigate } from "@solidjs/router";
import { createSignal, Show } from "solid-js";
import { describeError } from "../shell/errors";
import type { ProjectEntry } from "../shell/logic/projects";
import { readSelection, writeHomeProject, writeSelection } from "../shell/logic/storage";
import { useShellData } from "../shell/shell-data";
import { localSelection } from "./logic/selection";

/** Confirmation to close a project. The folder and the sessions are kept. */
export function CloseProjectDialog(props: { project: ProjectEntry | undefined; onClose: () => void }) {
  const data = useShellData();
  const location = useLocation();
  const navigate = useNavigate();
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string>();

  const close = async (project: ProjectEntry) => {
    if (busy()) return;
    setBusy(true);
    setError(undefined);
    try {
      const openId = /^\/session\/([^/]+)/.exec(location.pathname)?.[1];
      const viewing = openId !== undefined && data.sessions().some((s) => s.id === openId && s.project_id === project.key);
      const currentId = data.projects().find((p) => p.current)?.key ?? "";
      const selected = readSelection(currentId).projectId;
      await data.projectStore.close(project.key);
      if (selected === project.key) {
        writeSelection(localSelection(currentId));
        writeHomeProject(currentId);
      }
      props.onClose();
      if (viewing) navigate("/");
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={props.project !== undefined} onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent data-slot="close-project-dialog">
        <Show when={props.project} keyed>
          {(project) => (
            <>
              <DialogHeader>
                <DialogTitle>Close project</DialogTitle>
                <DialogDescription>
                  {`Close ${project.name}? Its folder and its sessions are kept. Add the folder again to bring the sessions back.`}
                </DialogDescription>
              </DialogHeader>
              <Show when={error()}>
                {(message) => (
                  <p role="alert" data-slot="close-error" class="text-[13px] leading-4 text-destructive">
                    {message()}
                  </p>
                )}
              </Show>
              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => props.onClose()}>
                  Cancel
                </Button>
                <Button type="button" data-action="confirm-close" disabled={busy()} onClick={() => void close(project)}>
                  Close project
                </Button>
              </DialogFooter>
            </>
          )}
        </Show>
      </DialogContent>
    </Dialog>
  );
}
