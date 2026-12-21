import type { SettingsApi } from "./api";
import { ProvidersPanel } from "./providers-panel";
import { SettingsPage } from "./ui";

/** Models and providers: one row per provider with its mark and credential state. */
export function ProvidersPage(props: { api?: SettingsApi }) {
  return (
    <SettingsPage id="providers" title="Models and providers" description="Add an API key to make a provider's models available.">
      <ProvidersPanel api={props.api} />
    </SettingsPage>
  );
}
