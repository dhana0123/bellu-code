import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { PreviewPanel, type Preview } from "./preview-panel";

// The rich-text editor is replaced by a stand-in: `type` simulates an edit.
type Fake = { root: HTMLElement; md: string; onChange: (md: string) => void; focused: boolean };
const all: Fake[] = [];
/** Editors mounted in the current document; ones a finished test left behind are ignored. */
const live = () => all.filter((e) => e.root.isConnected);
const editors = { at: (i: number) => live().at(i), get 0() { return live()[0]; }, get length() { return live().length; } } as unknown as Fake[];
vi.mock("./markdown-editor", () => ({
  createMarkdownEditor: async (root: HTMLElement, md: string, onChange: (md: string) => void) => {
    const e = { root, md, onChange, focused: false };
    all.push(e);
    root.textContent = md;
    return { markdown: () => e.md, focus: () => (e.focused = true), destroy: () => {} };
  },
}));
const type = (md: string) => {
  const e = editors.at(-1)!;
  e.md = md;
  e.onChange(md);
};

afterEach(() => {
  cleanup();
  all.length = 0;
});

const TEXT = '---\nname: deploy\ndescription: Ship it\n---\n# Deploy\n\nOld body\n';
function mount(file: { get: ReturnType<typeof vi.fn>; update: ReturnType<typeof vi.fn> }, over: Partial<Preview> = {}) {
  const client = { subscribe: () => () => {}, skill: { file } } as unknown as BelluClient;
  const onSaved = vi.fn();
  render(() => (
    <AppEventsProvider client={client}>
      <PreviewPanel preview={{ title: "deploy", path: "/p/deploy/SKILL.md", body: "Old body", skill: "deploy", onSaved, ...over }} />
    </AppEventsProvider>
  ));
  return onSaved;
}
const editable = (update = vi.fn(async () => ({ name: "deploy", description: "d", content: "" })), text = TEXT) => ({
  get: vi.fn(async () => ({ path: "/p/deploy/SKILL.md", text, editable: true })),
  update,
});
/** Waits until the editor is mounted and the panel has taken it (onReady runs a tick after creation). */
const ready = async () => {
  await waitFor(() => expect(editors.length).toBeGreaterThan(0));
  await new Promise((r) => setTimeout(r, 0));
};

describe("PreviewPanel skill document", () => {
  it("shows properties and the body in the editor, and saves typed text", async () => {
    const file = editable();
    const onSaved = mount(file);
    await ready();
    expect(editors[0]!.md).toBe("# Deploy\n\nOld body\n");
    expect(document.querySelector("[data-skill-title]")?.textContent).toBe("deploy");
    expect((screen.getByLabelText("Value of description") as HTMLTextAreaElement).value).toBe("Ship it");
    expect(document.querySelector("[data-unsaved]")).toBeNull();
    type("# Deploy\n\nNew body\n");
    await screen.findByText("Unsaved");
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(file.update).toHaveBeenCalledWith("deploy", { text: TEXT.replace("Old", "New") }));
    await waitFor(() => expect(document.querySelector("[data-unsaved]")).toBeNull());
    expect(onSaved).toHaveBeenCalled();
  });
  it("an edit that reads back as the original is not a change", async () => {
    mount(editable());
    await ready();
    type("# Deploy\n\nX\n");
    await screen.findByText("Unsaved");
    type("# Deploy\n\nOld body\n");
    await waitFor(() => expect(document.querySelector("[data-unsaved]")).toBeNull());
  });
  it("edits, adds and removes properties and keeps the body byte for byte", async () => {
    const file = editable();
    mount(file);
    await ready();
    fireEvent.input(screen.getByLabelText("Value of description"), { target: { value: "Ship: now" } });
    fireEvent.click(screen.getByText("Add property"));
    const keys = screen.getAllByLabelText("Property name") as HTMLInputElement[];
    expect(keys).toHaveLength(3);
    fireEvent.input(keys[2]!, { target: { value: "license" } });
    fireEvent.input(screen.getByLabelText("Value of license"), { target: { value: "MIT" } });
    fireEvent.click(screen.getByLabelText("Remove name"));
    fireEvent.keyDown(screen.getByLabelText("Value of license"), { key: "s", ctrlKey: true });
    await waitFor(() =>
      expect(file.update).toHaveBeenCalledWith("deploy", { text: '---\ndescription: "Ship: now"\nlicense: MIT\n---\n# Deploy\n\nOld body\n' }),
    );
  });
  it("edits complex front matter as text", async () => {
    mount(editable(undefined, "---\nname: deploy\nmetadata:\n  a: 1\n---\nBody\n"));
    await ready();
    expect(document.querySelector("[data-properties]")).toBeNull();
    expect((screen.getByLabelText("Front matter") as HTMLTextAreaElement).value).toContain("metadata:");
  });
  it("switches to Source and back, carrying the edits", async () => {
    mount(editable());
    await ready();
    fireEvent.click(screen.getByText("Source"));
    const src = screen.getByLabelText("Skill file") as HTMLTextAreaElement;
    expect(src.value).toBe(TEXT);
    fireEvent.input(src, { target: { value: TEXT.replace("Old body", "From source") } });
    fireEvent.click(screen.getByText("Preview"));
    await waitFor(() => expect(editors.at(-1)!.md).toBe("# Deploy\n\nFrom source\n"));
    expect(screen.getByText("Unsaved")).toBeTruthy();
  });
  it("discards edits", async () => {
    mount(editable());
    await ready();
    type("changed\n");
    fireEvent.click(await screen.findByText("Discard"));
    await waitFor(() => expect(editors.at(-1)!.md).toBe("# Deploy\n\nOld body\n"));
    expect(document.querySelector("[data-unsaved]")).toBeNull();
  });
  it("focuses a new skill and shows a save failure", async () => {
    mount(editable(vi.fn(async () => Promise.reject(new Error("the skill could not be read")))), { focus: true });
    await ready();
    await waitFor(() => expect(editors[0]!.focused).toBe(true));
    type("x\n");
    fireEvent.click(await screen.findByText("Save"));
    expect((await screen.findByRole("alert")).textContent).toContain("could not be read");
  });
  it("says where a built-in skill's copy goes", async () => {
    mount({ get: vi.fn(async () => ({ path: "builtin://bellu/SKILL.md", text: TEXT, editable: true, save_to: "/h/.config/bellu/skills/bellu/SKILL.md" })), update: vi.fn() });
    await waitFor(() => expect(document.querySelector("[data-save-to]")?.textContent).toContain("/h/.config/bellu/skills/bellu/SKILL.md"));
  });
  it("is read-only when the server will not save it", async () => {
    const file = { get: vi.fn(async () => ({ path: "p", text: TEXT, editable: false })), update: vi.fn() };
    mount(file);
    await waitFor(() => expect(file.get).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 10));
    expect(document.querySelector("[data-rich-editor]")).toBeNull();
    expect(screen.queryByText("Source")).toBeNull();
  });
  it("says why when the file cannot be opened", async () => {
    mount({ get: vi.fn(async () => Promise.reject(new Error("not found"))), update: vi.fn() });
    expect((await screen.findByRole("alert")).textContent).toContain("could not be opened for editing");
  });
});
