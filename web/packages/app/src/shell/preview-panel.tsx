import { Button, cn, toast } from "@bellucode/ui";
import { ChevronRight, Plus, Sparkles, X } from "lucide-solid";
import { createEffect, createMemo, createSignal, For, Index, on, onCleanup, onMount, Show } from "solid-js";
import { useClient } from "../events/provider";
import { MarkdownView } from "../session/markdown-view";
import { crumbs } from "../session/files-panel";
import { describeError } from "./errors";
import { parseProperties, serializeProperties, type Property } from "./front-matter";
import type { MarkdownEditor } from "./markdown-editor";
import { joinFront, rowsFor, splitFront } from "./skill-doc";

/** Something shown in the dock that is not a session file, e.g. a skill opened from Customize. */
export interface Preview {
  title: string;
  /** Location shown as a breadcrumb, e.g. the SKILL.md path */
  path?: string;
  /** Rendered as markdown, or as plain text when `plain` */
  body: string;
  plain?: boolean;
  /** Name of the skill whose file this is; the panel then edits it in place when the server allows it. */
  skill?: string;
  /** Put the cursor in the text once the editor is ready, e.g. for a new skill. */
  focus?: boolean;
  /** Called after the skill file was saved. */
  onSaved?: () => void;
}

const MONO_AREA = "block w-full resize-none bg-transparent font-mono text-[12px] leading-5 text-foreground outline-none";
const CELL =
  "min-w-0 rounded-md bg-transparent px-1.5 py-1 text-[13px] leading-5 outline-none transition-colors duration-120 hover:bg-hover/60 focus:bg-layer-2";

/** Mounts the rich-text editor; the editor code loads on first use. */
function RichText(props: { markdown: string; onChange: (markdown: string) => void; onReady: (editor: MarkdownEditor) => void }) {
  let host!: HTMLDivElement;
  let editor: MarkdownEditor | undefined;
  let gone = false;
  const [failed, setFailed] = createSignal<string | null>(null);
  onMount(() => {
    import("./markdown-editor")
      .then((m) => m.createMarkdownEditor(host, props.markdown, props.onChange))
      .then((e) => {
        if (gone) return e.destroy();
        editor = e;
        props.onReady(e);
      })
      .catch((e) => setFailed(describeError(e)));
  });
  onCleanup(() => {
    gone = true;
    editor?.destroy();
  });
  return (
    <>
      <Show when={failed()}>
        <p role="alert" class="text-[12px] text-danger">
          The editor could not start: {failed()}
        </p>
      </Show>
      <div ref={host} data-rich-editor class="min-h-40 cursor-text" />
    </>
  );
}

/** Key and value rows of the front matter, with add and remove. */
function Properties(props: { rows: Property[]; onChange: (rows: Property[]) => void }) {
  let list!: HTMLDivElement;
  const set = (i: number, patch: Partial<Property>) => props.onChange(props.rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  return (
    <section aria-label="Properties" data-properties class="mb-5">
      <h3 class="mb-1 text-[12px] font-medium text-muted-foreground">Properties</h3>
      <div ref={list} class="flex flex-col">
        <Index each={props.rows}>
          {(row, i) => (
            <div data-property={row().key} class="group grid grid-cols-[9rem_1fr_auto] items-start gap-2">
              <input
                aria-label="Property name"
                value={row().key}
                placeholder="name"
                spellcheck={false}
                onInput={(e) => set(i, { key: e.currentTarget.value })}
                class={cn(CELL, "font-mono text-[12px] text-muted-foreground")}
              />
              <textarea
                aria-label={`Value of ${row().key || "property"}`}
                value={row().value}
                rows={rowsFor(row().value)}
                placeholder="Empty"
                onInput={(e) => set(i, { value: e.currentTarget.value.replace(/\n/g, " ") })}
                class={cn(CELL, "resize-none text-foreground")}
              />
              <button
                type="button"
                aria-label={`Remove ${row().key || "property"}`}
                onClick={() => props.onChange(props.rows.filter((_, j) => j !== i))}
                class="mt-1 inline-flex size-6 items-center justify-center rounded-md text-icon-muted opacity-0 transition-opacity duration-120 hover:bg-hover hover:text-foreground focus-visible:opacity-100 group-hover:opacity-100"
              >
                <X size={12} />
              </button>
            </div>
          )}
        </Index>
      </div>
      <button
        type="button"
        data-add-property
        onClick={() => {
          props.onChange([...props.rows, { key: "", value: "" }]);
          queueMicrotask(() => list.querySelector<HTMLInputElement>('[data-property=""] input')?.focus());
        }}
        class="mt-1 inline-flex h-7 items-center gap-1 rounded-md px-1.5 text-[12px] text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground"
      >
        <Plus size={12} /> Add property
      </button>
    </section>
  );
}

/**
 * The dock's preview: a breadcrumb and the rendered body. An editable skill opens as a document:
 * its properties (front matter) as editable rows, its text in a rich-text editor where it is typed as
 * shown. Source switches to the whole file as markdown.
 */
export function PreviewPanel(props: { preview: Preview }) {
  const client = useClient();
  /** Front matter and body as loaded or last saved, exactly as in the file */
  const [savedFront, setSavedFront] = createSignal("");
  const [savedBody, setSavedBody] = createSignal("");
  /** Edited front matter text; null while unchanged */
  const [frontEdit, setFrontEdit] = createSignal<string | null>(null);
  /** Edited body; null while unchanged, so an untouched body is saved byte for byte */
  const [body, setBody] = createSignal<string | null>(null);
  const [loaded, setLoaded] = createSignal(false);
  const [editable, setEditable] = createSignal(false);
  /** Set for a built-in skill: the first save writes the user's own copy here. */
  const [saveTo, setSaveTo] = createSignal("");
  const [source, setSource] = createSignal(false);
  /** Bumped to remount the editor with the current body (after Source or Discard). */
  const [version, setVersion] = createSignal(0);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  /** The editor's own reading of the loaded body; edits that serialize back to it are not changes. */
  let baseline: string | null = null;
  let editor: MarkdownEditor | undefined;

  createEffect(
    on(
      () => props.preview,
      (p) => {
        setLoaded(false);
        setEditable(false);
        setSaveTo("");
        setSource(false);
        setFrontEdit(null);
        setRowsDraft(null);
        setBody(null);
        setError(null);
        if (!p.skill) return;
        const name = p.skill;
        client.skill.file.get(name).then(
          (f) => {
            if (props.preview.skill !== name) return;
            const doc = splitFront(f.text);
            setSavedFront(doc.front);
            setSavedBody(doc.body);
            setEditable(f.editable);
            setSaveTo(f.save_to ?? "");
            setLoaded(true);
          },
          (e) => props.preview.skill === name && setError(`The skill file could not be opened for editing: ${describeError(e)}`),
        );
      },
    ),
  );
  const front = () => frontEdit() ?? savedFront();
  const currentBody = () => body() ?? savedBody();
  const fileText = () => joinFront(front(), currentBody());
  const dirty = () => frontEdit() !== null || body() !== null;
  /** Rows as the user is editing them; kept apart from the text so a new blank row stays on screen. */
  const [rowsDraft, setRowsDraft] = createSignal<Property[] | null>(null);
  /** Properties of the front matter, or null when it is not simple key and value lines. */
  const rows = createMemo(() => rowsDraft() ?? parseProperties(front()));
  const title = () => rows()?.find((r) => r.key === "name")?.value || props.preview.title;
  const setFront = (text: string) => {
    setRowsDraft(null);
    setFrontEdit(text === savedFront() ? null : text);
  };
  const setRows = (next: Property[]) => {
    setRowsDraft(next);
    const saved = parseProperties(savedFront());
    setFrontEdit(saved && JSON.stringify(saved) === JSON.stringify(next) ? null : serializeProperties(next));
  };
  const remount = () => {
    baseline = null;
    editor = undefined;
    setVersion((v) => v + 1);
  };
  const onEdit = (markdown: string) => setBody(baseline !== null && markdown === baseline ? null : markdown);

  const save = async () => {
    const name = props.preview.skill;
    if (!name || !dirty() || busy()) return;
    const text = fileText();
    setBusy(true);
    setError(null);
    try {
      await client.skill.file.update(name, { text });
      const doc = splitFront(text);
      setSavedFront(doc.front);
      setSavedBody(doc.body);
      setFrontEdit(null);
      setRowsDraft(null);
      setBody(null);
      baseline = editor?.markdown() ?? null;
      toast.success(saveTo() ? "Saved as your own copy" : "Skill saved");
      setSaveTo("");
      props.preview.onSaved?.();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  };
  const discard = () => {
    setFrontEdit(null);
    setRowsDraft(null);
    setBody(null);
    setError(null);
    remount();
  };
  const showSource = (on: boolean) => {
    if (on === source()) return;
    setRowsDraft(null);
    if (!on) remount(); // back to Preview: the editor shows the body as edited in Source
    setSource(on);
  };

  return (
    <div
      data-preview-panel
      class="flex min-h-0 flex-1 flex-col"
      onKeyDown={(e) => {
        if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
          e.preventDefault();
          void save();
        }
      }}
    >
      <div class="flex h-9 shrink-0 items-center gap-2 border-b border-hairline px-3">
        <Show when={props.preview.path} fallback={<span class="flex-1" />}>
          {(path) => (
            <nav aria-label="Location" title={path()} class="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto scrollbar-none text-[12px] text-muted-foreground">
              <For each={crumbs(path())}>
                {(part, i) => (
                  <>
                    <Show when={i() > 0}>
                      <ChevronRight size={12} class="shrink-0 text-icon-muted" />
                    </Show>
                    <span class={i() === crumbs(path()).length - 1 ? "shrink-0 text-foreground" : "shrink-0"}>{part}</span>
                  </>
                )}
              </For>
            </nav>
          )}
        </Show>
        <Show when={editable() && loaded()}>
          <Show when={dirty()}>
            <span data-unsaved class="shrink-0 text-[12px] text-muted-foreground">
              Unsaved
            </span>
            <Button variant="ghost" size="sm" onClick={discard} disabled={busy()}>
              Discard
            </Button>
            <Button size="sm" data-save-skill onClick={() => void save()} disabled={busy()}>
              {busy() ? "Saving…" : "Save"}
            </Button>
          </Show>
          <div role="radiogroup" aria-label="View" class="flex shrink-0 items-center rounded-md border border-hairline p-0.5">
            <For each={[false, true]}>
              {(isSource) => (
                <button
                  type="button"
                  role="radio"
                  aria-checked={source() === isSource}
                  onClick={() => showSource(isSource)}
                  class={cn(
                    "h-6 rounded px-2 text-[12px] leading-4 transition-colors duration-120",
                    source() === isSource ? "bg-layer-3 text-foreground" : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {isSource ? "Source" : "Preview"}
                </button>
              )}
            </For>
          </div>
        </Show>
      </div>
      <Show when={editable() && saveTo()}>
        <p data-save-to class="border-b border-hairline px-3 py-1.5 text-[12px] text-muted-foreground">
          Built-in skill. Saving creates your own copy at <span class="break-all font-mono text-foreground">{saveTo()}</span>, which replaces the built-in one.
        </p>
      </Show>
      <Show when={error()}>
        <p role="alert" class="border-b border-hairline px-3 py-1.5 text-[12px] text-danger">
          {error()}
        </p>
      </Show>
      <div data-preview-body class="min-h-0 flex-1 overflow-y-auto px-5 py-4">
        <Show
          when={editable() && loaded()}
          fallback={
            <Show when={!props.preview.plain} fallback={<pre class="whitespace-pre-wrap break-words font-mono text-[12px] text-foreground">{props.preview.body}</pre>}>
              <MarkdownView text={props.preview.body} class="text-foreground" />
            </Show>
          }
        >
          <Show
            when={!source()}
            fallback={
              <textarea
                aria-label="Skill file"
                data-skill-source
                spellcheck={false}
                rows={rowsFor(fileText()) + 2}
                value={fileText()}
                onInput={(e) => {
                  const doc = splitFront(e.currentTarget.value);
                  setFront(doc.front);
                  setBody(doc.body === savedBody() ? null : doc.body);
                }}
                class={MONO_AREA}
              />
            }
          >
            <div class="mb-4 flex items-center gap-2.5">
              <span class="flex size-8 shrink-0 items-center justify-center rounded-md border border-hairline bg-layer-2 text-warning">
                <Sparkles size={15} />
              </span>
              <h2 data-skill-title class="min-w-0 truncate text-[15px] font-semibold text-foreground">
                {title()}
              </h2>
            </div>
            <Show
              when={rows()}
              fallback={
                <Show when={front()}>
                  <textarea
                    aria-label="Front matter"
                    data-front-matter
                    spellcheck={false}
                    rows={rowsFor(front())}
                    value={front()}
                    onInput={(e) => setFront(e.currentTarget.value)}
                    class={cn(MONO_AREA, "mb-5 rounded-md border border-hairline bg-layer-1 px-2 py-1.5 text-muted-foreground focus:border-hairline-strong focus:text-foreground")}
                  />
                </Show>
              }
            >
              {(r) => <Properties rows={r()} onChange={setRows} />}
            </Show>
            {/* One item per version: bumping it unmounts the editor and mounts a fresh one. */}
            <For each={[version()]}>
              {() => (
                <RichText
                  markdown={currentBody()}
                  onChange={onEdit}
                  onReady={(e) => {
                    editor = e;
                    baseline = e.markdown();
                    if (props.preview.focus) e.focus();
                  }}
                />
              )}
            </For>
          </Show>
        </Show>
      </div>
    </div>
  );
}
