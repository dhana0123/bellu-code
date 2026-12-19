import { fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { Composer } from "../session/composer";
import { ATTACHMENT_CAP } from "./logic/attachments";
import { PromptComposer } from "./prompt-composer";

afterEach(cleanup);

const file = (name: string, type = "text/plain", size?: number) => {
  const f = new File(["hello"], name, { type });
  if (size !== undefined) Object.defineProperty(f, "size", { value: size });
  return f;
};
const dt = (files: File[]) => ({ types: ["Files"], files });

describe("PromptComposer attachments", () => {
  it("shows a drop target on drag over and adds dropped files", () => {
    const { container } = render(() => <PromptComposer />);
    const zone = container.querySelector("[data-component=drop-zone]")!;
    fireEvent.dragEnter(zone, { dataTransfer: dt([]) });
    expect(screen.getByText("Drop files to attach")).toBeTruthy();
    fireEvent.drop(zone, { dataTransfer: dt([file("a.txt"), file("b.md")]) });
    expect(screen.queryByText("Drop files to attach")).toBeNull();
    expect(screen.getByText("a.txt")).toBeTruthy();
    expect(screen.getByText("b.md")).toBeTruthy();
  });

  it("refuses a file over the cap with an inline message", () => {
    const { container } = render(() => <PromptComposer />);
    fireEvent.drop(container.querySelector("[data-component=drop-zone]")!, { dataTransfer: dt([file("big.txt", "text/plain", ATTACHMENT_CAP + 1)]) });
    expect(screen.getByRole("alert").textContent).toContain("big.txt is larger than 10 MiB");
    expect(container.querySelector("[data-attachment-chip]")).toBeNull();
  });

  it("refuses the eleventh file", () => {
    const { container } = render(() => <PromptComposer />);
    const files = Array.from({ length: 11 }, (_, i) => file(`f${i}.txt`));
    fireEvent.drop(container.querySelector("[data-component=drop-zone]")!, { dataTransfer: dt(files) });
    expect(container.querySelectorAll("[data-attachment-chip]").length).toBe(10);
    expect(screen.getByRole("alert").textContent).toContain("At most 10");
  });

  it("adds pasted files and removes a chip", () => {
    render(() => <PromptComposer />);
    fireEvent.paste(screen.getByLabelText("Prompt"), { clipboardData: { files: [file("shot.png", "image/png")] } });
    expect(screen.getByText("shot.png")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Remove shot.png" }));
    expect(screen.queryByText("shot.png")).toBeNull();
  });

  it("plus-menu Attach feeds attachments, not quotes", async () => {
    let attach: ((f: File[]) => void) | undefined;
    const { container } = render(() => <PromptComposer menu={(_c, _i, a) => ((attach = a), <span />)} />);
    fireEvent.click(screen.getByRole("button", { name: "Add context" }));
    await waitFor(() => expect(attach).toBeTypeOf("function"));
    attach!([file("p.txt")]);
    await waitFor(() => expect(container.querySelector("[data-attachment-chip]")).toBeTruthy());
    expect(container.querySelector("[data-quote-chips]")).toBeNull();
  });
});

function setupSession(upload: ReturnType<typeof vi.fn>, prompt: ReturnType<typeof vi.fn>) {
  const client = {
    subscribe: () => () => {},
    agent: { list: async () => ({ data: [] }) },
    model: { list: async () => ({ data: [] }), default: async () => ({ provider_id: "f", model_id: "m", name: "M", source: "fallback" }) },
    provider: { list: async () => ({ data: [] }) },
    session: { prompt, upload, interrupt: vi.fn(async () => ({})) },
  } as unknown as BelluClient;
  const view = render(() => (
    <AppEventsProvider client={client}>
      <MemoryRouter>
        <Route path="/" component={() => <Composer sessionId="s1" busy={false} />} />
      </MemoryRouter>
    </AppEventsProvider>
  ));
  return view;
}
async function attachAndType(container: HTMLElement) {
  fireEvent.drop(container.querySelector("[data-component=drop-zone]")!, { dataTransfer: dt([file("n.txt")]) });
  const box = (await screen.findAllByLabelText("Prompt"))[0] as HTMLTextAreaElement;
  fireEvent.input(box, { target: { value: "look" } });
  return box;
}

describe("session composer send with attachments", () => {
  it("uploads each file then prompts with upload file refs", async () => {
    const upload = vi.fn(async () => ({ id: "u1", size: 5, kind: "text", mime: "text/plain", name: "n.txt" }));
    const prompt = vi.fn(async () => ({}));
    const { container } = setupSession(upload, prompt);
    const box = await attachAndType(container);
    await waitFor(() => expect((screen.getByRole("button", { name: "Send" }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(prompt).toHaveBeenCalled());
    expect(upload).toHaveBeenCalledWith("s1", { name: "n.txt", mime: "text/plain", data: btoa("hello") });
    expect((prompt.mock.calls[0] as unknown[])[1]).toMatchObject({ text: "look", files: [{ kind: "upload", upload_id: "u1", name: "n.txt" }] });
    expect(upload.mock.invocationCallOrder[0]).toBeLessThan(prompt.mock.invocationCallOrder[0]);
    await waitFor(() => expect(container.querySelector("[data-attachment-chip]")).toBeNull());
  });

  it("keeps attachments and text and shows the error when an upload fails", async () => {
    const upload = vi.fn(async () => {
      throw new Error("upload exploded");
    });
    const prompt = vi.fn(async () => ({}));
    const { container } = setupSession(upload, prompt);
    const box = await attachAndType(container);
    await waitFor(() => expect((screen.getByRole("button", { name: "Send" }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(container.querySelector("[data-composer-error]")).toBeTruthy());
    expect(prompt).not.toHaveBeenCalled();
    expect(box.value).toBe("look");
    expect(container.querySelector("[data-attachment-chip]")).toBeTruthy();
  });
});
