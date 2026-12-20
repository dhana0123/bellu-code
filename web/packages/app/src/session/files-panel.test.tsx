import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { FilesPanel, readFileView } from "./files-panel";

beforeEach(() => localStorage.clear());
afterEach(cleanup);

function mount(file: { path: string } | null = { path: "src/a.go" }) {
  const tree = vi.fn(async (_id: string, q: { path?: string }) => ({
    path: q.path ?? "",
    truncated: false,
    entries: q.path === "src" ? [{ name: "a.go", path: "src/a.go", dir: false }] : [{ name: "src", path: "src", dir: true }],
  }));
  const fileGet = vi.fn(async () => ({ content: "package a\nfunc A() {}\n", size: 22, truncated: false, binary: false }));
  const client = { subscribe: () => () => undefined, session: { tree, file: fileGet } } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <FilesPanel sessionId="s" file={file} onOpen={() => undefined} />
    </AppEventsProvider>
  ));
}

const pick = async (selector: string) => {
  const el = await waitFor(() => {
    const n = document.querySelector<HTMLElement>(selector);
    expect(n).not.toBeNull();
    return n!;
  });
  fireEvent.keyDown(el, { key: "Enter" });
  fireEvent.keyUp(el, { key: "Enter" });
};

describe("FilesPanel", () => {
  it("hides and shows the file list and remembers it", async () => {
    mount();
    await waitFor(() => expect(document.querySelector("[data-file-tree]")).not.toBeNull());
    fireEvent.click(screen.getByRole("button", { name: "Hide file list" }));
    expect(document.querySelector("[data-file-tree]")).toBeNull();
    expect(readFileView().treeOpen).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Show file list" }));
    expect(document.querySelector("[data-file-tree]")).not.toBeNull();
  });

  it("turns line numbers and word wrap on and off from the file options", async () => {
    mount();
    await waitFor(() => expect(document.querySelector("[data-gutter]")).not.toBeNull());
    fireEvent.keyDown(screen.getByRole("button", { name: "File options" }), { key: "Enter" });
    await pick("[data-file-line-numbers]");
    await waitFor(() => expect(document.querySelector("[data-gutter]")).toBeNull());
    await pick("[data-file-wrap]");
    await waitFor(() => expect(document.querySelector('[data-line="1"] .whitespace-pre-wrap')).not.toBeNull());
    expect(readFileView()).toEqual({ treeOpen: true, lineNumbers: false, wrap: true });
  });

  it("reveals the open file in the list after the list was hidden", async () => {
    mount();
    fireEvent.click(await screen.findByRole("button", { name: "Hide file list" }));
    fireEvent.keyDown(screen.getByRole("button", { name: "File options" }), { key: "Enter" });
    await pick("[data-file-reveal]");
    await waitFor(() => expect(document.querySelector('[data-tree-path="src/a.go"]')).not.toBeNull());
  });
});
