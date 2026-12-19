import { describe, expect, it } from "vitest";
import { createMarkdownEditor } from "./markdown-editor";

// The real editor in jsdom: it mounts, shows the text as rich content, and reads it back as markdown.
describe("createMarkdownEditor", () => {
  it("round-trips headings, lists, code and tables", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    const md = "# Title\n\nSome **bold** text.\n\n- one\n- two\n\n```js\nx()\n```\n\n| a | b |\n| - | - |\n| 1 | 2 |\n";
    const editor = await createMarkdownEditor(root, md, () => {});
    expect(root.querySelector("h1")?.textContent).toBe("Title");
    expect(root.querySelector("strong")?.textContent).toBe("bold");
    expect(root.querySelector("[contenteditable='true']")).not.toBeNull();
    const out = editor.markdown();
    for (const part of ["# Title", "**bold**", "one", "two", "x()", "| a", "1"]) expect(out).toContain(part);
    editor.destroy();
    root.remove();
  });
});
