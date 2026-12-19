import { defaultValueCtx, Editor, editorViewCtx, editorViewOptionsCtx, rootCtx } from "@milkdown/kit/core";
import { history } from "@milkdown/kit/plugin/history";
import { listener, listenerCtx } from "@milkdown/kit/plugin/listener";
import { commonmark } from "@milkdown/kit/preset/commonmark";
import { gfm } from "@milkdown/kit/preset/gfm";
import { getMarkdown } from "@milkdown/kit/utils";
import "@milkdown/kit/prose/view/style/prosemirror.css";
import "@milkdown/kit/prose/tables/style/tables.css";
import { MARKDOWN_STYLE } from "../session/markdown-view";

/** A rich-text editor over markdown: the text is edited as it is shown, and read back as markdown. */
export interface MarkdownEditor {
  /** The current text as markdown */
  markdown(): string;
  focus(): void;
  destroy(): void;
}

/**
 * Mounts a WYSIWYG markdown editor (Milkdown: CommonMark, GFM tables and task lists, undo history)
 * into `root`. `onChange` gets the markdown after every edit.
 */
export async function createMarkdownEditor(root: HTMLElement, markdown: string, onChange: (markdown: string) => void): Promise<MarkdownEditor> {
  const editor = await Editor.make()
    .config((ctx) => {
      ctx.set(rootCtx, root);
      ctx.set(defaultValueCtx, markdown);
      ctx.update(editorViewOptionsCtx, (options) => ({
        ...options,
        attributes: {
          class: `${MARKDOWN_STYLE} min-h-full text-foreground outline-none`,
          "aria-label": "Skill text",
          spellcheck: "true",
        },
      }));
      ctx.get(listenerCtx).markdownUpdated((_ctx, next, prev) => {
        if (next !== prev) onChange(next);
      });
    })
    .use(commonmark)
    .use(gfm)
    .use(history)
    .use(listener)
    .create();
  return {
    markdown: () => editor.action(getMarkdown()),
    focus: () => editor.action((ctx) => ctx.get(editorViewCtx).focus()),
    destroy: () => void editor.destroy(),
  };
}
