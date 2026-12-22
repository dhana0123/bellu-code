import { createRequester, createScansApi, type State } from "@bellucode/client";
import { Button, Logo } from "@bellucode/ui";
import { LogOut, Plus, Server } from "lucide-solid";
import { createEffect, createSignal, Match, on, onCleanup, onMount, Show, Switch } from "solid-js";
import { createIntelState } from "../scanners/intel";
import { describeIntelFailure, DeviceView, REVOKED_MESSAGE, type IntelController } from "../scanners/intel-banner";
import { createVulnSource, defaultVulnSourceApi, type VulnSourceApi } from "../scanners/source";
import { useSetupOptional } from "../setup/gate";
import { OwnGraphDialog } from "../setup/own-graph-dialog";
import { DEPLOY_GUIDE_URL, defaultOwnGraphApi, type OwnGraphApi } from "../setup/own-graph-logic";
import { SettingsGroup, SettingsPage } from "./ui";

const CARD = "flex flex-col gap-3 px-4 py-3.5";
const BADGE = "inline-flex items-center gap-1.5 rounded-full border border-hairline px-2 py-0.5 text-[11px] leading-4 text-muted-foreground";
const LINK = "text-foreground underline underline-offset-4 hover:text-muted-foreground";

function ConnectedBadge() {
  return (
    <span data-part="connected-badge" class={BADGE}>
      <span aria-hidden="true" class="size-1.5 rounded-full bg-success" />
      Connected
    </span>
  );
}

/** Bellu Intel card: account and Disconnect when connected, the sign-in actions otherwise. */
function IntelCard(props: { intel: IntelController }) {
  const state = () => props.intel.state();
  const connected = () => {
    const s = state();
    return s.type === "connected" ? s : null;
  };
  return (
    <div data-part="intel-card" data-state={state().type} class={CARD}>
      <div class="flex items-center gap-3">
        <Logo variant="mark" title="Bellu Intel" class="size-9" />
        <div class="flex min-w-0 flex-1 flex-col gap-0.5">
          <div class="flex items-center gap-2">
            <span class="text-[13px] leading-5 font-medium text-foreground">Bellu Intel</span>
            <Show when={connected()}>
              <ConnectedBadge />
            </Show>
          </div>
          <span class="truncate text-[12px] leading-4 text-muted-foreground">
            <Show when={connected()} fallback="Hosted security knowledge graph: exploited CVEs, risk ranking and fix guidance.">
              {(c) => <>Signed in as {c().email}</>}
            </Show>
          </span>
        </div>
        <Show when={connected()}>
          <Button variant="outline" size="sm" onClick={() => void props.intel.disconnect()}>
            <LogOut size={14} />
            Log out
          </Button>
        </Show>
      </div>
      <Switch>
        <Match when={state().type === "disconnected" || state().type === "failed"}>
          <Show when={state().type === "failed"}>
            <p role="alert" class="text-[12px] leading-4 text-danger">
              {describeIntelFailure((state() as { reason: string }).reason)}
            </p>
          </Show>
          <Show when={(state() as { revoked?: boolean }).revoked}>
            <p class="text-[12px] leading-4 text-muted-foreground">{REVOKED_MESSAGE}</p>
          </Show>
          <div class="flex flex-wrap items-center gap-2">
            <Button variant="outline" size="sm" onClick={() => void props.intel.signIn()}>
              Sign in to Bellu Intel
            </Button>
            <Button variant="ghost" size="sm" onClick={() => void props.intel.useCode()}>
              Use a code instead
            </Button>
          </div>
        </Match>
        <Match when={state().type === "popup"}>
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-[12px] text-muted-foreground">Waiting for sign-in…</span>
            <Button variant="ghost" size="sm" onClick={() => void props.intel.useCode()}>
              Use a code instead
            </Button>
            <Button variant="ghost" size="sm" onClick={() => props.intel.cancel()}>
              Cancel
            </Button>
          </div>
        </Match>
        <Match when={state().type === "device" && (state() as { userCode: string; uri: string })}>
          {(d) => <DeviceView intel={props.intel} userCode={d().userCode} uri={d().uri} />}
        </Match>
        <Match when={state().type === "loading"}>
          <span class="text-[12px] text-muted-foreground">Checking connection…</span>
        </Match>
        <Match when={state().type === "unsupported"}>
          <span class="text-[12px] text-muted-foreground">This server has no Bellu Intel sign-in.</span>
        </Match>
      </Switch>
    </div>
  );
}

/** Own graph section: the connected server with Change, or an empty state with Add server. */
function OwnGraphSection(props: { api: OwnGraphApi }) {
  const [graph, setGraph] = createSignal<State>();
  const [loaded, setLoaded] = createSignal(false);
  const [open, setOpen] = createSignal(false);
  onMount(() => {
    props.api.get().then(setGraph, () => undefined).finally(() => setLoaded(true));
  });
  const connected = () => (graph()?.configured ? graph() : null);
  return (
    <>
      <Show
        when={connected()}
        fallback={
          <div data-part="own-graph-empty" class={CARD}>
            <div class="flex items-center gap-3">
              <span class="flex size-9 shrink-0 items-center justify-center rounded-lg border border-dashed border-hairline text-icon-muted">
                <Server size={16} />
              </span>
              <div class="flex min-w-0 flex-1 flex-col gap-0.5">
                <span class="text-[13px] leading-5 font-medium text-foreground">{loaded() ? "No server connected" : "Loading…"}</span>
                <span class="text-[12px] leading-4 text-muted-foreground">
                  Run Bellu Graph on your own infrastructure and connect it here.{" "}
                  <a class={LINK} href={DEPLOY_GUIDE_URL} target="_blank" rel="noreferrer">
                    Deploy guide
                  </a>
                </span>
              </div>
              <Button variant="outline" size="sm" disabled={!loaded()} onClick={() => setOpen(true)}>
                <Plus size={14} />
                Add server
              </Button>
            </div>
          </div>
        }
      >
        {(g) => (
          <div data-part="own-graph-server" class={CARD}>
            <div class="flex items-center gap-3">
              <span class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-layer-2 text-foreground">
                <Server size={16} />
              </span>
              <div class="flex min-w-0 flex-1 flex-col gap-0.5">
                <div class="flex items-center gap-2">
                  <span class="text-[13px] leading-5 font-medium text-foreground">Your Bellu Graph</span>
                  <ConnectedBadge />
                </div>
                <span data-part="own-graph-url" title={g().url} class="truncate font-mono text-[12px] leading-4 text-muted-foreground">
                  {g().url || "Connected"}
                </span>
              </div>
              <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
                Change
              </Button>
            </div>
          </div>
        )}
      </Show>
      <Show when={open()}>
        <OwnGraphDialog open onOpenChange={setOpen} api={props.api} configured={graph()} onSaved={setGraph} />
      </Show>
    </>
  );
}

export interface KnowledgeGraphPageProps {
  ownGraph?: OwnGraphApi;
  vulnApi?: VulnSourceApi;
  /** Bellu Intel sign-in controller; a new one against the server by default. */
  createIntel?: () => IntelController;
}

/** Settings page for the security knowledge graph: Bellu Intel (hosted) and a self-hosted Bellu Graph. */
export function KnowledgeGraphPage(props: KnowledgeGraphPageProps) {
  const intel = props.createIntel ? props.createIntel() : createIntelState(createScansApi(createRequester({ baseUrl: "" })));
  const ownGraph = props.ownGraph ?? defaultOwnGraphApi();
  const vuln = createVulnSource(props.vulnApi ?? defaultVulnSourceApi());
  const setup = useSetupOptional();
  onMount(() => void intel.load());
  onCleanup(() => intel.dispose());
  // The account row reads the email from the setup status; refresh it after a sign-in or sign-out.
  createEffect(on(() => intel.state().type, (t, prev) => prev !== undefined && t !== prev && void setup?.refetch()));
  return (
    <SettingsPage
      id="knowledge-graph"
      title="Security knowledge graph"
      description="Where Bellu Code gets vulnerability intelligence for findings, the BOM and fixes."
    >
      <Show when={vuln.source()}>
        {(s) => (
          <p data-part="active-source" class="-mt-3 text-[12px] leading-4 text-muted-foreground">
            In use: <span class="font-medium text-foreground">{s().label}</span>
          </p>
        )}
      </Show>
      <SettingsGroup label="Bellu Intel">
        <IntelCard intel={intel} />
      </SettingsGroup>
      <SettingsGroup label="Your own graph">
        <OwnGraphSection api={ownGraph} />
      </SettingsGroup>
    </SettingsPage>
  );
}
