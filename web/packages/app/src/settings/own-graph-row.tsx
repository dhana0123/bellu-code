import type { State } from "@bellucode/client";
import { Button } from "@bellucode/ui";
import { createSignal, onMount, Show } from "solid-js";
import { defaultOwnGraphApi, type OwnGraphApi } from "../setup/own-graph-logic";
import { OwnGraphDialog } from "../setup/own-graph-dialog";
import { SettingsRow } from "./ui";
/** Settings entry showing the connected Own_Graph and opening the dialog to change or remove it. */
export function OwnGraphRow(props: { api?: OwnGraphApi }) {
  const api = props.api ?? defaultOwnGraphApi();
  const [state, setState] = createSignal<State>();
  const [open, setOpen] = createSignal(false);
  onMount(() => {
    api.get().then(setState, () => {});
  });
  const connected = () => state()?.configured === true;
  return (
    <>
      <SettingsRow
        id="vuln.own_graph"
        title="Your own Bellu Graph"
        description={connected() ? state()?.url || "Connected" : "Not connected"}
        control={
          <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
            {connected() ? "Change" : "Connect"}
          </Button>
        }
      />
      <Show when={open()}>
        <OwnGraphDialog open onOpenChange={setOpen} api={api} configured={state()} onSaved={setState} />
      </Show>
    </>
  );
}
