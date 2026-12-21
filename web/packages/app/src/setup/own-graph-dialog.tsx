import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
} from "@bellucode/ui";
import type { State } from "@bellucode/client";
import { createSignal, Show } from "solid-js";
import {
  DEPLOY_GUIDE_URL,
  failureMessage,
  initialOwnGraph,
  MAX_KEY,
  MAX_URL,
  reduce,
  runTest,
  saveEnabled,
  testEnabled,
  type OwnGraphAction,
  type OwnGraphApi,
} from "./own-graph-logic";

export interface OwnGraphDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  api: OwnGraphApi;
  /** Current configuration, when a graph is already configured. */
  configured?: State;
  onSaved: (state: State) => void;
}

/** Own_Graph dialog: Test a URL and key, then Save, or Remove the stored graph. */
export function OwnGraphDialog(props: OwnGraphDialogProps) {
  const [state, setState] = createSignal(initialOwnGraph(props.configured?.url ?? ""));
  const dispatch = (action: OwnGraphAction) => setState((s) => reduce(s, action));

  async function test() {
    const { url, key } = state();
    dispatch({ type: "testStart" });
    dispatch({ type: "testDone", url, key, code: await runTest(props.api, url, key) });
  }
  async function change(run: () => Promise<State>) {
    dispatch({ type: "saveStart" });
    try {
      const next = await run();
      dispatch({ type: "saveDone", ok: true });
      props.onSaved(next);
      props.onOpenChange(false);
    } catch {
      dispatch({ type: "saveDone", ok: false });
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Use your own graph</DialogTitle>
          <DialogDescription>
            Connect a Bellu Graph you run.{" "}
            <a class="underline hover:text-foreground" href={DEPLOY_GUIDE_URL} target="_blank" rel="noreferrer">
              Deploy guide
            </a>
          </DialogDescription>
        </DialogHeader>
        <Input
          type="url"
          aria-label="Bellu Graph URL"
          maxLength={MAX_URL}
          value={state().url}
          onInput={(e) => dispatch({ type: "edit", url: e.currentTarget.value })}
        />
        <Input
          type="password"
          aria-label="Bellu Graph API key"
          maxLength={MAX_KEY}
          value={state().key}
          onInput={(e) => dispatch({ type: "edit", key: e.currentTarget.value })}
        />
        <Show when={failureMessage(state())}>
          {(message) => (
            <p data-slot="failure" role="alert" class="text-[12px] leading-4 text-danger">
              {message()}
            </p>
          )}
        </Show>
        <Show when={state().lastOk && saveEnabled(state())}>
          <p data-slot="test-ok" class="text-[12px] leading-4 text-muted-foreground">
            Connection works.
          </p>
        </Show>
        <DialogFooter>
          <Show when={props.configured?.configured}>
            <Button
              type="button"
              variant="destructive"
              disabled={state().saving || state().testing}
              onClick={() => void change(() => props.api.remove())}
            >
              Remove
            </Button>
          </Show>
          <Button type="button" variant="outline" disabled={!testEnabled(state())} onClick={() => void test()}>
            Test
          </Button>
          <Button
            type="button"
            variant="primary"
            disabled={!saveEnabled(state())}
            onClick={() => void change(() => props.api.save({ url: state().url, key: state().key }))}
          >
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
