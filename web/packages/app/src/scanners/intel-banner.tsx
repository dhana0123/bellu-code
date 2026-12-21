import { Button, Logo, cn } from "@bellucode/ui";
import { Check, Copy } from "lucide-solid";
import { Match, Show, Switch, createSignal, onCleanup, type JSX } from "solid-js";
import type { createIntelState } from "./intel";

export type IntelController = ReturnType<typeof createIntelState>;

export const REVOKED_MESSAGE = "Your Bellu Intel connection was revoked. Sign in again.";

const FAILURES: Record<string, string> = {
  denied: "Sign-in was denied.",
  expired: "The sign-in expired. Try again.",
  intel_unreachable: "Bellu Intel could not be reached. Try again later.",
};

/** Plain-language text for a failed flow's reason code. */
export function describeIntelFailure(reason: string): string {
  return FAILURES[reason] ?? "Sign-in failed. Try again.";
}

const ROW = "flex flex-wrap items-center gap-2";
const LINK =
  "text-foreground underline underline-offset-4 hover:text-muted-foreground " +
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-sm";

function SignInActions(props: { intel: IntelController }) {
  return (
    <div class={ROW}>
      <Button variant="outline" size="sm" onClick={() => void props.intel.signIn()}>
        Sign in to Bellu Intel
      </Button>
      <Button variant="ghost" size="sm" onClick={() => void props.intel.useCode()}>
        Use a code instead
      </Button>
    </div>
  );
}

export function DeviceView(props: { intel: IntelController; userCode: string; uri: string }) {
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
    <div data-part="device" class="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-2">
      <p class="text-muted-foreground">
        Open{" "}
        <a href={props.uri} target="_blank" rel="noopener noreferrer" class={LINK}>
          the verification page
        </a>{" "}
        and enter this code.
      </p>
      <div class={ROW}>
        <code
          data-part="user-code"
          aria-label="Sign-in code"
          class="rounded-md bg-layer-2 px-2 py-0.5 font-mono text-[14px] font-semibold tracking-widest text-foreground"
        >
          {props.userCode}
        </code>
        <Button variant="outline" size="sm" onClick={() => void copy()}>
          <Show when={copied()} fallback={<Copy size={14} />}>
            <Check size={14} />
          </Show>
          {copied() ? "Copied" : "Copy code"}
        </Button>
        <Button variant="ghost" size="sm" onClick={() => props.intel.cancel()}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

/** One-row strip shared by the Bellu Intel and Basic-source notices: logo, text, actions. */
export const STRIP =
  "flex min-h-11 flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-hairline bg-layer-1 px-3 py-2 text-[13px]";
export function IntelMark() {
  return <Logo variant="mark" title="Bellu Intel" class="size-5" />;
}
/** Bold lead (the product name by default) followed by a muted note, always shown in full. */
export function StripText(props: { children: JSX.Element; danger?: boolean; /** Replaces "Bellu Intel ·". */ lead?: string }) {
  return (
    <p class={cn("min-w-0 flex-1 leading-5", props.danger ? "text-danger" : "text-muted-foreground")}>
      <Show
        when={props.lead}
        fallback={
          <>
            <span class="font-medium text-foreground">Bellu Intel</span>
            <span aria-hidden="true"> · </span>
          </>
        }
      >
        {(lead) => <span class="font-medium text-foreground">{lead()} </span>}
      </Show>
      {props.children}
    </p>
  );
}
/** Basic-source strip text: what runs now, then what Bellu Intel adds. */
export const BASIC_LEAD = "Running a basic OSV scan.";
export const BASIC_NOTE = "Switch to the Bellu Intel security knowledge graph for exploited CVEs, risk ranking and fixes.";
const PITCH = "Exploited CVEs, risk ranking and fix guidance.";
/**
 * Bellu Intel sign-in strip for the Scanners page and onboarding. The page owns the controller so it can
 * react to the connection state. With `basic`, the signed-out text explains the Basic (OSV) source, so the
 * page needs no separate Basic banner. Renders nothing when the server has no Intel support.
 */
export function IntelBanner(props: { intel: IntelController; basic?: boolean }) {
  const state = () => props.intel.state();
  const signedOutText = () => (
    <Show when={props.basic} fallback={PITCH}>
      <span data-part="basic-note">{BASIC_NOTE}</span>
    </Show>
  );
  return (
    <Switch>
      <Match when={state().type === "disconnected"}>
        <div role="status" data-part="intel" data-state="disconnected" class={STRIP}>
          <IntelMark />
          <StripText lead={props.basic && !(state() as { revoked?: boolean }).revoked ? BASIC_LEAD : undefined}>
            <Show when={(state() as { revoked?: boolean }).revoked} fallback={signedOutText()}>
              {REVOKED_MESSAGE}
            </Show>
          </StripText>
          <SignInActions intel={props.intel} />
        </div>
      </Match>
      <Match when={state().type === "popup"}>
        <div role="status" data-part="intel" data-state="popup" class={STRIP}>
          <IntelMark />
          <StripText>Waiting for sign-in…</StripText>
          <div class={ROW}>
            <Button variant="ghost" size="sm" onClick={() => void props.intel.useCode()}>
              Use a code instead
            </Button>
            <Button variant="ghost" size="sm" onClick={() => props.intel.cancel()}>
              Cancel
            </Button>
          </div>
        </div>
      </Match>
      <Match when={state().type === "device" && (state() as { type: "device"; userCode: string; uri: string })}>
        {(device) => (
          <div role="status" data-part="intel" data-state="device" class={STRIP}>
            <IntelMark />
            <DeviceView intel={props.intel} userCode={device().userCode} uri={device().uri} />
          </div>
        )}
      </Match>
      <Match when={state().type === "connected" && (state() as { type: "connected"; email: string })}>
        {(connected) => (
          <div role="status" data-part="intel" data-state="connected" class={STRIP}>
            <IntelMark />
            <p class="min-w-0 flex-1 truncate text-muted-foreground">Connected to Bellu Intel as {connected().email}</p>
            <Button variant="outline" size="sm" onClick={() => void props.intel.disconnect()}>
              Disconnect
            </Button>
          </div>
        )}
      </Match>
      <Match when={state().type === "failed" && (state() as { type: "failed"; reason: string })}>
        {(failed) => (
          <div role="alert" data-part="intel" data-state="failed" class={STRIP}>
            <IntelMark />
            <StripText danger>{describeIntelFailure(failed().reason)}</StripText>
            <SignInActions intel={props.intel} />
          </div>
        )}
      </Match>
    </Switch>
  );
}
