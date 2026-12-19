import { ChevronRight } from "lucide-solid";
import { createSignal, Show, type JSX } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";

/** A collapsible section that calls `load` each time it opens and shows the text as plain text. */
function LazyTextSection(props: { id: string; title: string; load: () => Promise<string>; version: () => number }) {
  const [open, setOpen] = createSignal(false);
  const [text, setText] = createSignal<string | null>(null);
  const [error, setError] = createSignal<string | null>(null);
  let seen = -1;
  const load = () => {
    seen = props.version();
    props.load().then(
      (t) => (setError(null), setText(t)),
      (e) => setError(describeError(e)),
    );
  };
  // Reload while open when the parent signals a refresh.
  const sync = (): JSX.Element => {
    if (open() && props.version() !== seen) load();
    return null;
  };
  return (
    <section data-section={props.id} class="rounded-lg border border-hairline">
      <button
        type="button"
        aria-expanded={open()}
        onClick={() => {
          const next = !open();
          setOpen(next);
          if (next) load();
        }}
        class="flex w-full items-center gap-1.5 rounded-lg px-3 py-2 text-left text-[13px] leading-4 text-foreground hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <ChevronRight size={14} class={open() ? "rotate-90 text-icon-muted transition-transform" : "text-icon-muted transition-transform"} />
        {props.title}
      </button>
      <Show when={open()}>
        {sync()}
        <div class="border-t border-hairline p-3">
          <Show when={error()}>{(e) => <p role="alert" class="text-[12px] text-danger">{e()}</p>}</Show>
          <Show when={text() !== null} fallback={<Show when={!error()}><p class="text-[12px] text-muted-foreground">Loading…</p></Show>}>
            <pre data-section-text={props.id} class="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-md bg-layer-2 p-2 font-mono text-[12px] leading-4 text-foreground">{text()}</pre>
          </Show>
        </div>
      </Show>
    </section>
  );
}

/** System prompt blocks of the next request, fetched when the section opens. */
export function SystemPromptSection(props: { sessionId: string; version: () => number }) {
  const client = useClient();
  return (
    <LazyTextSection
      id="system"
      title="System prompt"
      version={props.version}
      load={async () => ((await client.session.system(props.sessionId)).blocks ?? []).join("\n\n---\n\n")}
    />
  );
}

/** Messages the model sees in provider form, fetched when the section opens. */
export function RawMessagesSection(props: { sessionId: string; version: () => number }) {
  const client = useClient();
  return (
    <LazyTextSection
      id="raw"
      title="Raw messages"
      version={props.version}
      load={async () => JSON.stringify((await client.session.model_messages(props.sessionId)).messages ?? [], null, 2)}
    />
  );
}
