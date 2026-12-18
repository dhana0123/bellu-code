import { cleanup, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { RequestError } from "@bellucode/client";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { FileViewer } from "./file-viewer";

afterEach(cleanup);

function mount(file: unknown, line?: number) {
  const client = { subscribe: () => () => {}, session: { file } } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <FileViewer sessionId="s" path="src/a.ts" line={line} />
    </AppEventsProvider>
  ));
}

describe("FileViewer", () => {
  it("renders numbered lines, marks and scrolls to the requested line", async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    const file = vi.fn(async () => ({ content: "a\nb\nc", size: 5, truncated: true, binary: false }));
    mount(file, 2);
    await waitFor(() => expect(document.querySelectorAll("[data-line]").length).toBe(3));
    expect(file).toHaveBeenCalledWith("s", { path: "src/a.ts" });
    expect(document.querySelector("[data-line='2']")?.hasAttribute("data-marked")).toBe(true);
    expect(document.querySelector("[data-line='1']")?.hasAttribute("data-marked")).toBe(false);
    await waitFor(() => expect(scroll).toHaveBeenCalled());
    expect(scroll.mock.contexts[0]).toBe(document.querySelector("[data-line='2']"));
    expect(document.querySelector("[data-file-truncated]")).toBeTruthy();
  });

  it("says the file was not found on 404", async () => {
    const err = new RequestError("not_found", "session.file", 404, { error: { message: "missing", retryable: false } } as never);
    mount(async () => { throw err; });
    await waitFor(() => expect(screen.getByText("File not found")).toBeTruthy());
  });

  it("says a binary file cannot be shown", async () => {
    mount(async () => ({ content: "", size: 9, truncated: false, binary: true }));
    await waitFor(() => expect(screen.getByText("Binary file")).toBeTruthy());
    expect(document.querySelector("[data-line]")).toBeNull();
  });
});
