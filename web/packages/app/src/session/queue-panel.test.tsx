import type { Event, InboxItem } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { createSessionInbox } from "./inbox-strip";
import { QueuePanel } from "./queue-panel";
afterEach(cleanup);
const item = (id: string, seq: number, text: string, over: Partial<InboxItem> = {}): InboxItem => ({
  id, seq, text, session_id: "s", kind: "prompt", delivery: "queue", status: "pending", time_created: 1, time_updated: 1, ...over,
}) as InboxItem;

function Harness() {
  const inbox = createSessionInbox(() => "s");
  return <QueuePanel sessionId="s" inbox={inbox} />;
}
function mount(inboxApi: Record<string, unknown>) {
  let emit: (e: Event) => void = () => {};
  const client = {
    subscribe: (o: { onEvent: (e: Event) => void }) => {
      emit = o.onEvent;
      return () => {};
    },
    inbox: inboxApi,
  } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <Harness />
    </AppEventsProvider>
  ));
  return { emit: (e: Event) => emit(e) };
}
const two = [item("a", 1, "first prompt"), item("b", 2, "second prompt")];

describe("QueuePanel", () => {
  it("lists pending items with position and delivery, and follows inbox events", async () => {
    const { emit } = mount({ list: async () => ({ data: two }) });
    await waitFor(() => expect(screen.getByText("first prompt")).toBeTruthy());
    expect(screen.getByText("second prompt")).toBeTruthy();
    expect([...document.querySelectorAll("[data-queue-position]")].map((n) => n.textContent)).toEqual(["1", "2"]);
    expect(screen.getAllByText("Queued")).toHaveLength(2);
    emit({ type: "inbox.removed", data: { item: item("a", 1, "first prompt", { status: "cancelled" }) } } as Event);
    await waitFor(() => expect(screen.queryByText("first prompt")).toBeNull());
  });

  it("renders nothing without pending items", async () => {
    mount({ list: async () => ({ data: [] }) });
    await Promise.resolve();
    expect(document.querySelector("[data-component=queue-panel]")).toBeNull();
  });

  it("gives move buttons accessible names and disables the ends", async () => {
    mount({ list: async () => ({ data: two }) });
    await waitFor(() => expect(screen.getByLabelText("Move down: first prompt")).toBeTruthy());
    expect((screen.getByLabelText("Move up: first prompt") as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByLabelText("Move down: second prompt") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByLabelText("Move up: second prompt")).toBeTruthy();
  });

  it("moves an item with inbox.update and shows the server order afterwards", async () => {
    const swapped = [item("b", 1, "second prompt"), item("a", 2, "first prompt")];
    const list = vi.fn().mockResolvedValueOnce({ data: two }).mockResolvedValue({ data: swapped });
    const update = vi.fn(async () => swapped[1]);
    mount({ list, update });
    await waitFor(() => expect(screen.getByLabelText("Move down: first prompt")).toBeTruthy());
    fireEvent.click(screen.getByLabelText("Move down: first prompt"));
    await waitFor(() => expect(update).toHaveBeenCalledWith("s", "a", { move: "down" }));
    await waitFor(() => expect(document.querySelector("[data-inbox-item]")?.getAttribute("data-inbox-item")).toBe("b"));
  });

  it("edits text through inbox.update and rejects empty text", async () => {
    const update = vi.fn(async () => item("a", 1, "changed"));
    mount({ list: async () => ({ data: two }), update });
    await waitFor(() => expect(screen.getByLabelText("Edit: first prompt")).toBeTruthy());
    fireEvent.click(screen.getByLabelText("Edit: first prompt"));
    const field = screen.getByLabelText("Edit queued prompt: first prompt") as HTMLInputElement;
    fireEvent.input(field, { target: { value: "   " } });
    fireEvent.click(screen.getByText("Save"));
    expect(screen.getByRole("alert").textContent).toMatch(/empty/);
    expect(update).not.toHaveBeenCalled();
    fireEvent.input(field, { target: { value: " changed " } });
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(update).toHaveBeenCalledWith("s", "a", { text: "changed" }));
  });

  it("removes an item with inbox.cancel and shows server errors", async () => {
    const cancel = vi.fn().mockResolvedValueOnce(undefined);
    const update = vi.fn().mockRejectedValue(new Error("conflict: item already delivered"));
    mount({ list: async () => ({ data: two }), cancel, update });
    await waitFor(() => expect(screen.getByLabelText("Move down: first prompt")).toBeTruthy());
    fireEvent.click(screen.getByLabelText("Move down: first prompt"));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toMatch(/already delivered/));
    fireEvent.click(screen.getByLabelText("Remove: first prompt"));
    await waitFor(() => expect(cancel).toHaveBeenCalledWith("s", "a"));
    await waitFor(() => expect(screen.queryByText("first prompt")).toBeNull());
  });

  it("offers no edit button for a compact item", async () => {
    mount({ list: async () => ({ data: [item("c", 1, "", { kind: "compact" })] }) });
    await waitFor(() => expect(screen.getByText("Compact the conversation")).toBeTruthy());
    expect(screen.queryByLabelText(/^Edit:/)).toBeNull();
  });
});
