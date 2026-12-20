import { Switch } from "@bellucode/ui";
import { createResource, createSignal, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { projectWideRule, setProjectAutoApprove, type RuleApi } from "./project-approval";

/** The client's rule calls, or none when the page renders without a client (tests, embeds). */
function defaultRuleApi(): RuleApi | undefined {
  try {
    return useClient().permission.rule as RuleApi;
  } catch {
    return undefined;
  }
}

/**
 * "Auto-approve permissions" switch of one project. On, every tool call in the project runs without asking (paths
 * outside the project still ask); it is the saved approval shown as `* *` under Saved approvals.
 */
export function AutoApproveRow(props: { projectId: string; api?: RuleApi }) {
  const api = props.api ?? defaultRuleApi();
  const [state] = createResource(
    () => (api ? props.projectId : undefined),
    async (id) => !!projectWideRule((await api!.list({ project: id })).data ?? [], id),
  );
  const [override, setOverride] = createSignal<boolean>();
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  const on = () => override() ?? state() ?? false;
  const change = async (value: boolean) => {
    if (!api || busy()) return;
    setBusy(true);
    setError(null);
    setOverride(value);
    try {
      setOverride(await setProjectAutoApprove(api, props.projectId, value));
    } catch (e) {
      setOverride(!value);
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Show when={api}>
      <div data-setting="auto-approve" class="flex flex-col gap-1.5 border-t border-hairline pt-3">
        <div class="flex items-center gap-4">
          <div class="flex min-w-0 flex-1 flex-col gap-0.5">
            <span class="text-[13px] leading-5 font-medium text-foreground">Auto-approve permissions</span>
            <span class="text-[12px] leading-4 text-muted-foreground">
              Tool calls in this project run without asking. Files outside the project still ask.
            </span>
          </div>
          <Switch
            aria-label="Auto-approve permissions"
            data-toggle="auto-approve"
            checked={on()}
            disabled={busy() || state.loading}
            onChange={(v) => void change(v)}
          />
        </div>
        <Show when={error()}>
          {(m) => (
            <p role="alert" class="text-[12px] text-danger">
              {m()}
            </p>
          )}
        </Show>
      </div>
    </Show>
  );
}
