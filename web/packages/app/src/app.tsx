import { ThemeProvider } from "@bellucode/ui";
import { Router } from "@solidjs/router";
import { createAppClient, AppEventsProvider } from "./events/provider";
import { routes } from "./routes";
import { Shell } from "./shell/shell";

// One client instance for the whole app.
const client = createAppClient();

export function App() {
  return (
    <ThemeProvider>
      <AppEventsProvider client={client}>
        <Router root={Shell}>{routes}</Router>
      </AppEventsProvider>
    </ThemeProvider>
  );
}
