import { Alert, AlertDescription, Button } from "@bellucode/ui";
import { Check, Copy } from "lucide-solid";
import { Match, Show, Switch, createSignal, onCleanup } from "solid-js";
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

function DeviceView(props: { intel: IntelController; userCode: string; uri: string }) {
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
    <div data-part="device" class="flex flex-col gap-2">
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
          class="rounded-md bg-layer-2 px-3 py-1.5 font-mono text-[20px] font-semibold tracking-widest text-foreground"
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

/**
 * Bellu Intel sign-in banner for the Scanners page. The page owns the controller so it can react to the
 * connection state. Renders nothing when the server has no Intel support.
 */
export function IntelBanner(props: { intel: IntelController }) {
  const state = () => props.intel.state();
  return (
    <Switch>
      <Match when={state().type === "disconnected"}>
        <Alert variant="default" role="status" data-part="intel" data-state="disconnected" class="flex flex-col gap-2">
          <Show when={(state() as { revoked?: boolean }).revoked}>
            <AlertDescription>{REVOKED_MESSAGE}</AlertDescription>
          </Show>
          <SignInActions intel={props.intel} />
        </Alert>
      </Match>
      <Match when={state().type === "popup"}>
        <Alert variant="default" role="status" data-part="intel" data-state="popup" class="flex flex-col gap-2">
          <AlertDescription>Waiting for sign-in…</AlertDescription>
          <div class={ROW}>
            <Button variant="ghost" size="sm" onClick={() => void props.intel.useCode()}>
              Use a code instead
            </Button>
            <Button variant="ghost" size="sm" onClick={() => props.intel.cancel()}>
              Cancel
            </Button>
          </div>
        </Alert>
      </Match>
      <Match when={state().type === "device" && (state() as { type: "device"; userCode: string; uri: string })}>
        {(device) => (
          <Alert variant="default" role="status" data-part="intel" data-state="device">
            <DeviceView intel={props.intel} userCode={device().userCode} uri={device().uri} />
          </Alert>
        )}
      </Match>
      <Match when={state().type === "connected" && (state() as { type: "connected"; email: string })}>
        {(connected) => (
          <Alert variant="default" role="status" data-part="intel" data-state="connected" class={`${ROW} justify-between`}>
            <AlertDescription>Connected to Bellu Intel as {connected().email}</AlertDescription>
            <Button variant="outline" size="sm" onClick={() => void props.intel.disconnect()}>
              Disconnect
            </Button>
          </Alert>
        )}
      </Match>
      <Match when={state().type === "failed" && (state() as { type: "failed"; reason: string })}>
        {(failed) => (
          <Alert variant="destructive" data-part="intel" data-state="failed" class="flex flex-col gap-2">
            <AlertDescription>{describeIntelFailure(failed().reason)}</AlertDescription>
            <SignInActions intel={props.intel} />
          </Alert>
        )}
      </Match>
    </Switch>
  );
}
