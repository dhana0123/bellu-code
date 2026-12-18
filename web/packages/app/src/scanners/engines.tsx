import { Badge, Icon, cn, type IconName } from "@bellucode/ui";
import { For, Show } from "solid-js";
import {
  SLOW,
  engineState,
  estimateMs,
  formatDuration,
  type Engine,
  type EngineState,
  type RunProgress,
  type ScanRoot,
} from "./store";

const ENGINE_ICON: Record<Engine, IconName> = {
  secrets: "lock",
  iac: "server",
  crypto: "shield",
  vuln: "warning",
  sbom: "cube",
  ai: "brain",
  code: "code-slash",
};

const NAME: Record<Engine, string> = {
  secrets: "Secrets",
  iac: "Infrastructure as code",
  crypto: "Cryptography",
  vuln: "Vulnerabilities",
  sbom: "SBOM",
  ai: "AI",
  code: "Code analysis",
};

const DESCRIPTION: Record<Engine, string> = {
  secrets: "API keys, tokens and passwords in files and git history.",
  iac: "Misconfigurations in Terraform, Kubernetes, Docker and cloud templates.",
  crypto: "Weak algorithms, keys and certificates.",
  vuln: "Known CVEs in the project's dependencies.",
  sbom: "Inventory of packages and their licenses.",
  ai: "Models, prompts and agent configuration.",
  code: "Data-flow analysis (SAST) of the source code. Runs last.",
};

const STATE_LABEL: Record<Exclude<EngineState, "idle">, string> = {
  waiting: "Waiting",
  running: "Running",
  ran: "Done",
  skipped: "Skipped",
  failed: "Failed",
};

export interface EngineListProps {
  root: ScanRoot;
  /** Engines the server can run, in picker order. */
  engines: readonly Engine[];
  selected: readonly Engine[];
  /** Engines of the scan that runs now, when it was started here. */
  running?: readonly Engine[];
  progress?: RunProgress;
  onToggle: (engine: Engine, on: boolean) => void;
}

/** One toggle card per engine: icon, name with the slow badge, description, estimate or live state. */
export function EngineList(props: EngineListProps) {
  const busy = () => props.root.status === "queued" || props.root.status === "running";
  const isOn = (engine: Engine) => props.selected.includes(engine);
  const state = (engine: Engine) =>
    engineState(engine, props.root, props.progress, (props.running ?? props.selected).includes(engine));
  return (
    <ul aria-label="Scan engines" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
      <For each={props.engines}>
        {(engine) => (
          <li>
            <button
              type="button"
              data-engine={engine}
              data-state={state(engine)}
              aria-pressed={isOn(engine)}
              disabled={busy()}
              onClick={() => props.onToggle(engine, !isOn(engine))}
              class={cn(
                "flex h-full w-full items-start gap-3 rounded-lg border p-4 text-left transition-colors",
                "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60",
                isOn(engine) ? "border-primary bg-accent text-accent-foreground" : "border-border bg-surface text-surface-foreground",
              )}
            >
              <span aria-hidden="true" class="mt-0.5 text-muted-foreground">
                <Icon name={ENGINE_ICON[engine]} size={20} />
              </span>
              <span class="flex min-w-0 flex-1 flex-col gap-1">
                <span class="flex items-center gap-2 text-sm font-medium">
                  {NAME[engine]}
                  <Show when={SLOW.has(engine)}>
                    <Badge variant="outline">slow</Badge>
                  </Show>
                </span>
                <span class="text-xs text-muted-foreground">{DESCRIPTION[engine]}</span>
                <span class="text-xs text-muted-foreground">
                  {(() => {
                    const current = state(engine);
                    return current === "idle" ? (
                      <span>~{formatDuration(estimateMs(engine, props.root))}</span>
                    ) : (
                      <span data-state={current} role="status">
                        {STATE_LABEL[current]}
                      </span>
                    );
                  })()}
                </span>
              </span>
            </button>
          </li>
        )}
      </For>
    </ul>
  );
}
