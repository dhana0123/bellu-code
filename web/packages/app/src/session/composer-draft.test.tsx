import { fireEvent, render, waitFor } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { loadDraft, saveDraft } from "../composer/logic/draft";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { Composer } from "./composer";

const client = (prompt = vi.fn(async () => ({}))) =>
  ({
    subscribe: () => () => {},
    agent: { list: async () => ({ data: [] }) },
    model: {
      list: async () => ({ data: [] }),
      default: async () => ({ provider_id: "fake", model_id: "m", name: "Fake M", source: "fallback" }),
    },
    provider: { list: async () => ({ data: [] }) },
    session: { prompt, interrupt: vi.fn(async () => ({})) },
  }) as unknown as BelluClient;

function mount(prompt?: ReturnType<typeof vi.fn>) {
  const [id, setId] = createSignal("a");
  const view = render(() => (
    <AppEventsProvider client={client(prompt)}>
      <Composer sessionId={id()} busy={false} />
    </AppEventsProvider>
  ));
  return { view, setId, box: () => view.getByLabelText("Prompt") as HTMLTextAreaElement };
}

describe("Composer drafts", () => {
  beforeEach(() => {
    localStorage.clear();
  });
  afterEach(() => vi.useRealTimers());

  it("restores the stored draft on mount", () => {
    saveDraft("a", "half typed");
    expect(mount().box().value).toBe("half typed");
  });

  it("saves 300 ms after the last input", () => {
    vi.useFakeTimers();
    const { box } = mount();
    fireEvent.input(box(), { target: { value: "hello" } });
    vi.advanceTimersByTime(299);
    expect(loadDraft("a")).toBeUndefined();
    vi.advanceTimersByTime(1);
    expect(loadDraft("a")).toBe("hello");
  });

  it("flushes the pending save on session switch and restores the other draft", () => {
    vi.useFakeTimers();
    saveDraft("b", "from b");
    const { box, setId } = mount();
    fireEvent.input(box(), { target: { value: "typing in a" } });
    setId("b");
    expect(loadDraft("a")).toBe("typing in a");
    expect(box().value).toBe("from b");
    vi.advanceTimersByTime(500);
    expect(loadDraft("b")).toBe("from b");
  });

  it("flushes the pending save on unmount", () => {
    vi.useFakeTimers();
    const { box, view } = mount();
    fireEvent.input(box(), { target: { value: "bye" } });
    view.unmount();
    expect(loadDraft("a")).toBe("bye");
  });

  it("clears the draft after an accepted send", async () => {
    const prompt = vi.fn(async () => ({}));
    saveDraft("a", "send me");
    const { box } = mount(prompt);
    fireEvent.keyDown(box(), { key: "Enter" });
    await waitFor(() => expect(prompt).toHaveBeenCalled());
    await waitFor(() => expect(loadDraft("a")).toBeUndefined());
    await new Promise((r) => setTimeout(r, 350));
    expect(loadDraft("a")).toBeUndefined();
  });
});
