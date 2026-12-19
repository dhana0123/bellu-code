import type { SessionInfo } from "@bellucode/client";
import { Alert, AlertDescription, cn, Logo } from "@bellucode/ui";
import { useNavigate, useSearchParams } from "@solidjs/router";
import { Bug, ChevronDown, ListChecks, Monitor, ShieldCheck } from "lucide-solid";
import { createSignal, For, onCleanup, onMount, Show, type JSX } from "solid-js";
import { AgentPicker, createComposerOptions, modelRef, ModelPicker } from "../composer/options";
import { PlusMenu } from "../composer/plus-menu";
import { PromptComposer } from "../composer/prompt-composer";
import { uploadAll } from "../composer/upload";
import { useClient } from "../events/provider";
import { AddProviderKey } from "../session/composer";
import { describeError } from "../shell/errors";
import { StartMenu } from "./start-menu";
import { FOCUS_SEARCH_EVENT } from "../shell/nav-sidebar";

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
export function Home() {
  const client = useClient();
  const navigate = useNavigate();
  const options = createComposerOptions(client);
  const [error, setError] = createSignal<string | null>(null);
  const [starting, setStarting] = createSignal(false);
  let prompt: HTMLTextAreaElement | undefined;
  let setDraft: ((text: string) => void) | undefined;
  const start = async (text: string, files: File[] = []): Promise<boolean> => {
    if (starting() || options.noModel()) return false;
    setStarting(true);
    setError(null);
    try {
      const session = await client.session.create({});
      const ref = modelRef(options.model());
      try {
        const refs = files.length ? await uploadAll(client, session.id, files) : [];
        await client.session.prompt(session.id, {
          text,
          ...(refs.length ? { files: refs } : {}),
          ...(options.agent() ? { agent: options.agent() } : {}),
          ...(ref ? { model: ref } : {}),
        });
      } catch (e) {
        // The session exists; open it so the prompt can be sent again there.
        setError(describeError(e));
        navigate(`/session/${session.id}`);
        return false;
      }
      navigate(`/session/${session.id}`);
      return true;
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
    const focus = () => prompt?.focus();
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
          <StartMenu />
          <button type="button" class={CHIP}>
            <Monitor size={12} /> This computer <ChevronDown size={12} />
          </button>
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

        {/* Mode chip */}
        <div>
          <button type="button" class={cn(CHIP, "h-7 rounded-full border border-hairline px-2.5")}>
            Plan new idea <span class="text-fg-faint">⇧Tab</span>
          </button>
        </div>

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
