import type { SessionInfo } from "@bellucode/client";
import { Alert, AlertDescription, cn, Logo } from "@bellucode/ui";
import { useNavigate, useSearchParams, type RouteSectionProps } from "@solidjs/router";
import { Bug, ListChecks, ShieldCheck } from "lucide-solid";
import { createEffect, createMemo, createSignal, For, onCleanup, onMount, Show, type JSX } from "solid-js";
import { AgentPicker, createComposerOptions, modelRef, ModelPicker } from "../composer/options";
import { PlusMenu } from "../composer/plus-menu";
import { PromptComposer } from "../composer/prompt-composer";
import { uploadAll } from "../composer/upload";
import { useClient } from "../events/provider";
import { AddProviderKey } from "../session/composer";
import { BasicStrip } from "../scanners/basic-banner";
import { createVulnSource, defaultVulnSourceApi, type VulnSourceApi } from "../scanners/source";
import { OwnGraphButton } from "../setup/own-graph-button";
import { describeError } from "../shell/errors";
import { addUsed } from "../projects/logic/used-set";
import { resolveSelection, type Selection } from "../projects/logic/selection";
import { LocationPicker } from "../projects/picker/location-picker";
import { startSession } from "../projects/start";
import { FOCUS_SEARCH_EVENT } from "../shell/nav-sidebar";
import { readSelection, readUsedProjects, writeHomeProject, writeSelection, writeUsedProjects } from "../shell/logic/storage";
import { useShellData } from "../shell/shell-data";

/** Newest first by last update time; ties keep a stable order by id. */
export function sortSessions(list: readonly SessionInfo[]): SessionInfo[] {
  return [...list].sort((a, b) => b.time_updated - a.time_updated || a.id.localeCompare(b.id));
}

export function formatTime(ms: number): string {
  return new Date(ms).toLocaleString();
}

/** Short relative time such as "5m ago"; falls back to the date for old entries. */
export function formatRelative(ms: number, now: number = Date.now()): string {
  const sec = Math.max(0, Math.round((now - ms) / 1000));
  if (sec < 60) return "just now";
  if (sec < 3600) return `${Math.floor(sec / 60)}m ago`;
  if (sec < 86400) return `${Math.floor(sec / 3600)}h ago`;
  if (sec < 7 * 86400) return `${Math.floor(sec / 86400)}d ago`;
  return new Date(ms).toLocaleDateString();
}

const CHIP =
  "inline-flex h-6 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

interface Suggestion {
  icon: JSX.Element;
  title: string;
  detail: string;
  /** Put in the prompt box when picked. */
  prompt: string;
}
const SUGGESTIONS: Suggestion[] = [
  { icon: <ListChecks size={15} />, title: "Start with a plan", detail: "Agree on the approach before writing code", prompt: "Make a plan before writing code: " },
  { icon: <Bug size={15} />, title: "Debug an issue", detail: "Find root causes and fix tricky bugs", prompt: "Find the root cause of this bug and fix it: " },
  {
    icon: <ShieldCheck size={15} />,
    title: "Scan for vulnerabilities",
    detail: "Check code, dependencies and config for risks",
    prompt: "Scan this project for vulnerabilities in the code, dependencies and config, and report what you find.",
  },
];

/**
 * Home: an empty workspace with the prompt composer in the middle. Sending a prompt creates a session
 * (titled from the prompt), sends the prompt with the chosen model and agent, and opens the session.
 */
export function Home(props: Partial<RouteSectionProps> & { /** Active vulnerability source; the server's by default. */ vulnApi?: VulnSourceApi }) {
  const client = useClient();
  const navigate = useNavigate();
  const vuln = createVulnSource(props.vulnApi ?? defaultVulnSourceApi());
  const options = createComposerOptions(client);
  const [error, setError] = createSignal<string | null>(null);
  const [starting, setStarting] = createSignal(false);
  let prompt: HTMLTextAreaElement | undefined;
  let setDraft: ((text: string) => void) | undefined;
  const data = useShellData();
  const currentId = () => data.projects().find((p) => p.current)?.key ?? "";
  const [stored, setStored] = createSignal<Selection>(readSelection(""));
  const [used, setUsed] = createSignal<string[]>(readUsedProjects());
  // The stored project may be closed or missing; until the list is known the stored value stands.
  const selection = createMemo(() =>
    data.projects().length > 0 ? resolveSelection(stored(), data.projects(), currentId()) : stored(),
  );
  createEffect(() => {
    const next = selection();
    if (next !== stored()) choose(next);
  });
  const choose = (next: Selection) => {
    setStored(next);
    writeSelection(next);
    writeHomeProject(next.projectId);
    if (next.projectId) {
      const ids = addUsed(used(), next.projectId);
      setUsed(ids);
      writeUsedProjects(ids);
    }
  };
  const start = async (text: string, files: File[] = []): Promise<boolean> => {
    if (starting() || options.noModel()) return false;
    setStarting(true);
    setError(null);
    try {
      const ref = modelRef(options.model());
      const { session, error: failure } = await startSession(client, selection(), async (id) => {
        const refs = files.length ? await uploadAll(client, id, files) : [];
        await client.session.prompt(id, {
          text,
          ...(refs.length ? { files: refs } : {}),
          ...(options.agent() ? { agent: options.agent() } : {}),
          ...(ref ? { model: ref } : {}),
        });
      }, data.openScan ? { openScan: data.openScan, project: (id) => data.projectIndex().get(id) } : undefined);
      if (failure !== undefined) setError(describeError(failure));
      // The session exists; open it so a failed step can be retried there.
      navigate(`/session/${session.id}`);
      return failure === undefined;
    } catch (e) {
      setError(describeError(e));
      return false;
    } finally {
      setStarting(false);
    }
  };
  // `/?prompt=…` (e.g. "Create with Bellu Code" on Customize) opens a new chat with that text ready to send.
  const [params, setParams] = useSearchParams<{ prompt?: string }>();
  onMount(() => {
    const text = params.prompt;
    if (!text) return;
    setDraft?.(text);
    setParams({ prompt: undefined }, { replace: true });
    queueMicrotask(() => {
      prompt?.focus();
      prompt?.setSelectionRange(prompt.value.length, prompt.value.length);
    });
  });
  onMount(() => {
    // "New session" in the sidebar writes the selection, then asks Home to focus the prompt.
    const focus = () => {
      setStored(readSelection(currentId()));
      prompt?.focus();
    };
    window.addEventListener(FOCUS_SEARCH_EVENT, focus);
    onCleanup(() => window.removeEventListener(FOCUS_SEARCH_EVENT, focus));
  });

  return (
    <section data-screen="Home" class="flex min-h-full flex-col items-center px-6">
      <div class="flex w-full max-w-[600px] flex-1 flex-col justify-center gap-3 py-10">
        {/* Brand */}
        <div data-brand class="mb-4 flex items-center justify-center gap-2.5 text-muted-foreground">
          <Logo tone="muted" class="size-6 rounded-[3px]" />
          <span class="text-[22px] leading-7 font-medium tracking-[-0.02em]">bellu code</span>
        </div>

        {/* Start options */}
        <div class="flex items-center gap-1">
          <LocationPicker
            selection={selection()}
            projects={data.projects()}
            used={used()}
            store={data.projectStore}
            onSelect={choose}
          />
        </div>

        <Show when={error()}>
          {(message) => (
            <Alert variant="destructive" data-home-error>
              <AlertDescription>{message()}</AlertDescription>
            </Alert>
          )}
        </Show>
        <PromptComposer
          ref={(el) => (prompt = el)}
          draftRef={(set) => (setDraft = set)}
          onSubmit={(text, o) => start(text, o.files)}
          sendDisabled={starting() || options.noModel()}
          modelSlot={options.noModel() ? <AddProviderKey /> : <ModelPicker options={options} />}
          agentSlot={<AgentPicker options={options} />}
          menu={(close, insert, attach) => (
            <PlusMenu client={client} options={options} close={close} onInsert={insert} onFiles={attach} />
          )}
        />
        {/* Basic-source notice under the composer, while Bellu Intel is not in use. */}
        <Show when={vuln.summaryVisible()}>
          <BasicStrip
            kind={vuln.kind()}
            onSignIn={() => navigate("/settings/knowledge-graph")}
            actions={<OwnGraphButton />}
          />
        </Show>


        {/* Suggestions */}
        <ul class="mt-2 flex flex-col">
          <For each={SUGGESTIONS}>
            {(item, index) => (
              <li class={cn(index() > 0 && "border-t border-hairline")}>
                <button
                  type="button"
                  data-suggestion={item.title}
                  onClick={() => {
                    setDraft?.(item.prompt);
                    prompt?.focus();
                  }}
                  class="flex h-9 w-full min-w-0 items-center gap-3 rounded-md px-2 text-start text-[13px] leading-4 transition-colors duration-120 hover:bg-hover focus-visible:bg-hover focus-visible:outline-none"
                >
                  <span class="flex size-4 shrink-0 items-center justify-center text-icon-muted">{item.icon}</span>
                  <span class="shrink-0 text-foreground">{item.title}</span>
                  <span class="min-w-0 truncate text-muted-foreground">{item.detail}</span>
                </button>
              </li>
            )}
          </For>
        </ul>
      </div>

      {/* Hint */}
      <p class="pb-8 text-[12px] leading-4 text-muted-foreground">
        Use <code class="rounded border border-hairline bg-layer-1 px-1 font-mono text-[11px] text-foreground">/review</code> for a code
        review of your changes
      </p>
    </section>
  );
}
