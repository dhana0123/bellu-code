import { ThemeProvider } from "@bellucode/ui";
import { Router } from "@solidjs/router";
import { createAppClient, AppEventsProvider } from "./events/provider";
import { routes } from "./routes";
import { Shell } from "./shell/shell";
import { SetupGate, SetupProvider } from "./setup/gate";
import { OnboardingPage } from "./setup/onboarding";
import type { SetupApi } from "./setup/state";

// One client instance for the whole app.
const client = createAppClient();

/** `setupApi` defaults to the real client (empty base URL); tests pass a fake. */
export function App(props: { setupApi?: SetupApi } = {}) {
  return (
    <ThemeProvider>
      <AppEventsProvider client={client}>
        <SetupProvider api={props.setupApi}>
          <SetupGate onboarding={() => <OnboardingPage />}>
            <Router root={Shell}>{routes}</Router>
          </SetupGate>
        </SetupProvider>
      </AppEventsProvider>
    </ThemeProvider>
  );
}
