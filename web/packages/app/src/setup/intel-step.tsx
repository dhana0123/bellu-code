import { Button, Logo } from "@bellucode/ui";
import { Check, Copy, LogOut } from "lucide-solid";
import { For, Match, Show, Switch, createSignal, onCleanup, type JSX } from "solid-js";
import { describeIntelFailure, REVOKED_MESSAGE, type IntelController } from "../scanners/intel-banner";

const LINK =
  "text-foreground underline underline-offset-4 transition-colors duration-120 hover:text-muted-foreground " +
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-sm";
const PANEL = "flex flex-col gap-5 rounded-xl border border-hairline bg-layer-2 p-5";
const BENEFITS = ["Exploited CVEs flagged first", "Risk ranking for your dependencies", "Fix guidance for each finding"];

function Heading(props: { title: string; text: JSX.Element }) {
  return (
    <div class="flex items-start gap-3">
      <Logo variant="mark" title="Bellu Intel" class="size-9 shrink-0" />
      <div class="flex min-w-0 flex-1 flex-col gap-1">
        <h3 class="text-[14px] leading-5 font-medium text-foreground">{props.title}</h3>
        <p class="text-[13px] leading-5 text-muted-foreground">{props.text}</p>
      </div>
    </div>
  );
}

function SignInPanel(props: { intel: IntelController; error?: string; notice?: string }) {
  return (
    <div data-part="intel" data-state={props.error ? "failed" : "disconnected"} role={props.error ? "alert" : "status"} class={PANEL}>
      <Heading title="Bellu Intel" text="A hosted security knowledge graph for the packages in your projects." />
      <ul class="flex flex-col gap-2">
        <For each={BENEFITS}>
          {(b) => (
            <li class="flex items-center gap-2 text-[13px] leading-5 text-foreground">
              <Check size={14} class="shrink-0 text-success" />
              {b}
            </li>
          )}
        </For>
      </ul>
      <Show when={props.error}>
        <p class="text-[13px] leading-5 text-danger">{props.error}</p>
      </Show>
      <Show when={props.notice}>
        <p class="text-[13px] leading-5 text-muted-foreground">{props.notice}</p>
      </Show>
      <div class="flex flex-col gap-3">
        <Button class="w-full" onClick={() => void props.intel.signIn()}>
          Sign in to Bellu Intel
        </Button>
        <button type="button" class={`${LINK} self-center text-[12px]`} onClick={() => void props.intel.useCode()}>
          Use a code instead
        </button>
      </div>
    </div>
  );
}

function WaitingPanel(props: { intel: IntelController }) {
  return (
    <div data-part="intel" data-state="popup" role="status" class={PANEL}>
      <Heading title="Waiting for sign-in…" text="Finish signing in and approving in your browser. This page updates by itself." />
      <div class="flex flex-wrap items-center gap-2">
        <Button variant="ghost" size="sm" onClick={() => void props.intel.useCode()}>
          Use a code instead
        </Button>
        <Button variant="ghost" size="sm" onClick={() => props.intel.cancel()}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

function CodePanel(props: { intel: IntelController; userCode: string; uri: string }) {
  const [copied, setCopied] = createSignal(false);
  let reset: ReturnType<typeof setTimeout> | undefined;
  onCleanup(() => clearTimeout(reset));
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(props.userCode);
    } catch {
      return;
    }
    setCopied(true);
    clearTimeout(reset);
    reset = setTimeout(() => setCopied(false), 2000);
  };
  return (
    <div data-part="intel" data-state="device" role="status" class={PANEL}>
      <Heading
        title="Enter this code"
        text={
          <>
            Open{" "}
            <a href={props.uri} target="_blank" rel="noopener noreferrer" class={LINK}>
              the verification page
            </a>{" "}
            and enter the code below.
          </>
        }
      />
      <div class="flex items-center justify-between gap-3 rounded-lg border border-hairline bg-layer-1 px-4 py-3">
        <code data-part="user-code" aria-label="Sign-in code" class="font-mono text-[20px] font-semibold tracking-[0.2em] text-foreground">
          {props.userCode}
        </code>
        <Button variant="outline" size="sm" onClick={() => void copy()}>
          <Show when={copied()} fallback={<Copy size={14} />}>
            <Check size={14} />
          </Show>
          {copied() ? "Copied" : "Copy code"}
        </Button>
      </div>
      <p class="text-[12px] leading-4 text-muted-foreground">Waiting for approval. This page updates by itself.</p>
      <div>
        <Button variant="ghost" size="sm" onClick={() => props.intel.cancel()}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

function ConnectedPanel(props: { intel: IntelController; email: string }) {
  return (
    <div data-part="intel" data-state="connected" role="status" class={PANEL}>
      <Heading title="Signed in" text={<span class="break-all">Connected to Bellu Intel as {props.email}</span>} />
      <div>
        <Button variant="outline" size="sm" onClick={() => void props.intel.disconnect()}>
          <LogOut size={14} />
          Log out
        </Button>
      </div>
    </div>
  );
}

/** Body of the Bellu Intel onboarding step: one roomy panel per sign-in state. */
export function IntelStepPanel(props: { intel: IntelController }) {
  const state = () => props.intel.state();
  return (
    <Switch>
      <Match when={state().type === "disconnected"}>
        <SignInPanel intel={props.intel} notice={(state() as { revoked?: boolean }).revoked ? REVOKED_MESSAGE : undefined} />
      </Match>
      <Match when={state().type === "failed" && (state() as { type: "failed"; reason: string })}>
        {(f) => <SignInPanel intel={props.intel} error={describeIntelFailure(f().reason)} />}
      </Match>
      <Match when={state().type === "popup"}>
        <WaitingPanel intel={props.intel} />
      </Match>
      <Match when={state().type === "device" && (state() as { type: "device"; userCode: string; uri: string })}>
        {(d) => <CodePanel intel={props.intel} userCode={d().userCode} uri={d().uri} />}
      </Match>
      <Match when={state().type === "connected" && (state() as { type: "connected"; email: string })}>
        {(c) => <ConnectedPanel intel={props.intel} email={c().email} />}
      </Match>
    </Switch>
  );
}
