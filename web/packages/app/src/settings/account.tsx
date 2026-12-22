import { createRequester, createScansApi } from "@bellucode/client";
import { LogOut } from "lucide-solid";
import { createSignal, Show } from "solid-js";
import { useSetupOptional } from "../setup/gate";

/** Account block at the bottom of the settings sidebar: the signed-in Bellu Intel email and Log out. */
export function SettingsAccount(props: { disconnect?: () => Promise<unknown> }) {
  const setup = useSetupOptional();
  const email = () => {
    const s = setup?.state();
    if (s?.type !== "ready" || s.status.intel.state !== "connected") return undefined;
    return s.status.intel.email || undefined;
  };
  const [busy, setBusy] = createSignal(false);
  const [failed, setFailed] = createSignal(false);
  const logOut = async () => {
    if (busy()) return;
    setBusy(true);
    setFailed(false);
    try {
      const disconnect = props.disconnect ?? (() => createScansApi(createRequester({ baseUrl: "" })).intel!.disconnect());
      await disconnect();
      await setup?.refetch();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Show when={email()}>
      {(mail) => (
        <div data-settings-account class="flex flex-col gap-1.5 border-t border-hairline px-2 pt-3">
          <span class="text-[11px] leading-4 text-fg-faint">Signed in to Bellu Intel</span>
          <span title={mail()} class="truncate text-[12px] leading-4 text-foreground">
            {mail()}
          </span>
          <button
            type="button"
            data-action="log-out"
            disabled={busy()}
            onClick={() => void logOut()}
            class="mt-1 inline-flex h-8 w-full items-center gap-2.5 rounded-md px-2 text-start text-[13px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60"
          >
            <LogOut size={14} class="shrink-0" />
            {busy() ? "Logging out…" : "Log out"}
          </button>
          <Show when={failed()}>
            <p role="alert" class="text-[12px] leading-4 text-danger">
              Could not log out. Try again.
            </p>
          </Show>
        </div>
      )}
    </Show>
  );
}
