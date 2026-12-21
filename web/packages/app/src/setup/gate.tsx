import { Button } from "@bellucode/ui";
import { createContext, createSignal, onCleanup, onMount, Match, Show, Switch, useContext, type JSX } from "solid-js";
import { gate } from "./logic";
import { createSetupState, type SetupApi } from "./state";
import { defaultSetupApi } from "./api";
import { Splash } from "./splash";

export type SetupController = ReturnType<typeof createSetupState>;

const SetupContext = createContext<SetupController>();

/** Owns the setup state for the app. The sidebar card and the gate read it through useSetup(). */
export function SetupProvider(props: { api?: SetupApi; children: JSX.Element }) {
  const setup = createSetupState(props.api ?? defaultSetupApi());
  onCleanup(setup.dispose);
  return <SetupContext.Provider value={setup}>{props.children}</SetupContext.Provider>;
}

export function useSetup(): SetupController {
  const ctx = useContext(SetupContext);
  if (!ctx) throw new Error("useSetup must be used inside SetupProvider");
  return ctx;
}

/** Like useSetup, but undefined outside the provider (the sidebar card then stays hidden). */
export function useSetupOptional(): SetupController | undefined {
  return useContext(SetupContext);
}

/**
 * Decides between the loading splash, the error view, onboarding, and the app.
 * `onboarding` is the onboarding page (task 9.4). Until it is supplied the app renders instead,
 * so the app stays usable.
 */
export function SetupGate(props: { onboarding?: () => JSX.Element; children: JSX.Element }) {
  const setup = useSetup();
  const [retrying, setRetrying] = createSignal(false);
  onMount(() => void setup.load());
  const state = setup.state;
  const retry = () => {
    setRetrying(true);
    void setup.retry().finally(() => setRetrying(false));
  };
  return (
    <Switch>
      <Match when={state().type === "loading"}>
        <Splash />
      </Match>
      <Match when={state().type === "failed"}>
        <div data-setup-error class="flex h-screen w-screen flex-col items-center justify-center gap-4 bg-background text-foreground">
          <p>Could not load setup state.</p>
          <Button onClick={retry} disabled={retrying()}>
            Retry
          </Button>
        </div>
      </Match>
      <Match when={state().type === "ready"}>
        <Show when={gate(readyStatus(setup)) === "onboarding" && props.onboarding} fallback={props.children}>
          {props.onboarding!()}
        </Show>
      </Match>
    </Switch>
  );
}

function readyStatus(setup: SetupController) {
  const s = setup.state();
  return s.type === "ready" ? s.status : null;
}
