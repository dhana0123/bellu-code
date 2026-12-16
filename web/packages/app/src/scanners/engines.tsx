import { Icon, type IconName } from "@bellucode/ui";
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

/** One row per engine: icon, name with the slow badge, description, estimate or live state, and an enable toggle. */
export function EngineList(props: EngineListProps) {
  const busy = () => props.root.status === "queued" || props.root.status === "running";
  const isOn = (engine: Engine) => props.selected.includes(engine);
  const state = (engine: Engine) =>
    engineState(engine, props.root, props.progress, (props.running ?? props.selected).includes(engine));

  return (
    <ul data-slot="engine-list" aria-label="Scan engines">
      <For each={props.engines}>
        {(engine) => (
          <li
            data-slot="list-row"
            data-kind="engine"
            data-engine={engine}
            data-state={state(engine)}
            data-checked={isOn(engine)}
            data-disabled={busy() || undefined}
            onClick={(event) => {
              // The checkbox handles its own clicks; the rest of the row toggles it too.
              if (busy() || (event.target as Element).closest("input")) return;
              props.onToggle(engine, !isOn(engine));
            }}
          >
            <span data-slot="engine-icon" aria-hidden="true">
              <Icon name={ENGINE_ICON[engine]} size={20} />
            </span>
            <span data-slot="engine-text">
              <span data-slot="engine-name">
                {NAME[engine]}
                <Show when={SLOW.has(engine)}>
                  <span data-slot="engine-slow">slow</span>
                </Show>
              </span>
              <span data-slot="engine-description">{DESCRIPTION[engine]}</span>
            </span>
            <span data-slot="engine-time">
              {(() => {
                const current = state(engine);
                return current === "idle" ? (
                  <span data-slot="engine-estimate">~{formatDuration(estimateMs(engine, props.root))}</span>
                ) : (
                  <span data-slot="engine-state" data-state={current} role="status">
                    {STATE_LABEL[current]}
                  </span>
                );
              })()}
            </span>
            <input
              type="checkbox"
              role="switch"
              aria-label={`Run ${NAME[engine]}`}
              checked={isOn(engine)}
              disabled={busy()}
              onChange={(event) => props.onToggle(engine, event.currentTarget.checked)}
            />
          </li>
        )}
      </For>
    </ul>
  );
}
