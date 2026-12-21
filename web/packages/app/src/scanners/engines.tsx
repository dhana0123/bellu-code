import { Icon, cn, type IconName } from "@bellucode/ui";
import { Check, Timer } from "lucide-solid";
import { For, Show } from "solid-js";
import {
  ENGINES,
  SLOW,
  engineState,
  estimateMs,
  formatDuration,
  type Engine,
  type EngineState,
  type RunProgress,
  type ScanRoot,
} from "./engine-logic";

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

/** Display names of the engines. */
export { NAME as ENGINE_NAME };
const STATE_LABEL: Record<Exclude<EngineState, "idle">, string> = {
  waiting: "Waiting",
  running: "Running",
  ran: "Done",
  skipped: "Skipped",
  failed: "Failed",
};

export interface EngineListProps {
  root: ScanRoot;
  /** Engines the server can run, in picker order. Every engine type is listed; the others show as not installed. */
  engines: readonly Engine[];
  selected: readonly Engine[];
  /** Engines of the scan that runs now, when it was started here. */
  running?: readonly Engine[];
  progress?: RunProgress;
  onToggle: (engine: Engine, on: boolean) => void;
}

const STATE_TONE: Record<Exclude<EngineState, "idle">, string> = {
  waiting: "bg-fg-faint",
  running: "bg-foreground animate-pulse",
  ran: "bg-foreground/70",
  skipped: "bg-fg-faint",
  failed: "bg-danger",
};

/** One row per engine in a single list: icon tile, name with the slow tag, description, then estimate or live state and the check. */
export function EngineList(props: EngineListProps) {
  const busy = () => props.root.status === "queued" || props.root.status === "running";
  const can = (engine: Engine) => props.engines.includes(engine);
  const isOn = (engine: Engine) => can(engine) && props.selected.includes(engine);
  const state = (engine: Engine) =>
    engineState(engine, props.root, props.progress, (props.running ?? props.selected).includes(engine));
  return (
    <ul aria-label="Scan engines" class="flex flex-col overflow-hidden rounded-lg border border-hairline bg-layer-1">
      <For each={ENGINES}>
        {(engine) => (
          <li class="border-b border-hairline last:border-b-0">
            <button
              type="button"
              data-engine={engine}
              data-state={can(engine) ? state(engine) : "unavailable"}
              aria-pressed={isOn(engine)}
              aria-label={`Include ${NAME[engine]}`}
              disabled={busy() || !can(engine)}
              onClick={() => props.onToggle(engine, !isOn(engine))}
              class={cn(
                "flex min-h-14 w-full items-center gap-3 px-3 py-2 text-start transition-colors duration-120",
                "hover:bg-hover/50 focus-visible:bg-hover focus-visible:outline-none disabled:cursor-default disabled:hover:bg-transparent",
                !can(engine) && "opacity-55",
              )}
            >
              <span
                aria-hidden="true"
                class={cn(
                  "flex size-8 shrink-0 items-center justify-center rounded-md border border-hairline bg-layer-2",
                  isOn(engine) ? "text-foreground" : "text-icon-muted",
                )}
              >
                <Icon name={ENGINE_ICON[engine]} size={15} />
              </span>
              <span class="flex min-w-0 flex-1 flex-col">
                <span class="flex items-center gap-2 text-[13px] font-medium text-foreground">
                  <span class="truncate">{NAME[engine]}</span>
                  <Show when={SLOW.has(engine)}>
                    <span class="shrink-0 rounded-md border border-hairline px-1.5 text-[11px] leading-4 font-normal text-muted-foreground">slow</span>
                  </Show>
                </span>
                <span class="truncate text-[12px] text-muted-foreground">{DESCRIPTION[engine]}</span>
              </span>
              <span class="shrink-0 text-[12px] tabular-nums text-muted-foreground">
                {(() => {
                  if (!can(engine)) return <span data-state="unavailable">Not installed</span>;
                  const current = state(engine);
                  return current === "idle" ? (
                    <span
                      data-part="estimate"
                      title="Estimated time for this engine"
                      class="inline-flex items-center gap-1 rounded-md border border-hairline bg-layer-2 px-1.5 py-0.5 text-[12px] font-medium text-foreground"
                    >
                      <Timer size={11} class="text-icon-muted" aria-hidden="true" />
                      <span class="sr-only">Estimated </span>~{formatDuration(estimateMs(engine, props.root))}
                    </span>
                  ) : (
                    <span data-state={current} role="status" class="flex items-center gap-1.5">
                      <span aria-hidden="true" class={cn("size-1.5 rounded-full", STATE_TONE[current])} />
                      {STATE_LABEL[current]}
                    </span>
                  );
                })()}
              </span>
              <span
                aria-hidden="true"
                class={cn(
                  "flex size-4 shrink-0 items-center justify-center rounded border transition-colors duration-120",
                  isOn(engine) ? "border-foreground bg-foreground text-background" : "border-hairline-strong",
                )}
              >
                <Show when={isOn(engine)}>
                  <Check size={11} />
                </Show>
              </span>
            </button>
          </li>
        )}
      </For>
    </ul>
  );
}
