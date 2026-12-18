import type { Event, QuestionRequest } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { createSessionQuestions, QuestionDock } from "./question-dock";

afterEach(cleanup);

const asked: QuestionRequest = {
  id: "q1",
  session_id: "s",
  kind: "question",
  items: [
    { header: "Color", text: "Which color?", multiple: false, options: [{ label: "red", description: "warm" }, { label: "blue" }] },
    { header: "Tags", text: "Which tags?", multiple: true, options: [{ label: "a" }, { label: "b" }] },
  ],
};

function mount(pending: QuestionRequest[], ops: { reply?: () => Promise<unknown>; dismiss?: () => Promise<unknown> } = {}) {
  let emit: (e: Event) => void = () => {};
  const client = {
    subscribe: (o: { onEvent: (e: Event) => void }) => {
      emit = o.onEvent;
      return () => {};
    },
    question: {
      list: vi.fn(async () => ({ data: pending })),
      reply: ops.reply ?? vi.fn(async () => undefined),
      dismiss: ops.dismiss ?? vi.fn(async () => undefined),
    },
  } as unknown as BelluClient;
  function Host() {
    const questions = createSessionQuestions(() => "s");
    return <QuestionDock sessionId="s" questions={questions} />;
  }
  render(() => (
    <AppEventsProvider client={client}>
      <Host />
    </AppEventsProvider>
  ));
  return { emit: (e: Event) => emit(e) };
}

describe("QuestionDock", () => {
  it("renders radio and checkbox options with free text and sends one list per item", async () => {
    const reply = vi.fn(async () => undefined);
    mount([asked], { reply });
    await screen.findByText("Which color?");
    expect(screen.getByText("warm")).toBeTruthy();
    const red = screen.getByLabelText(/red/) as HTMLInputElement;
    expect(red.type).toBe("radio");
    expect((screen.getByLabelText("a") as HTMLInputElement).type).toBe("checkbox");
    const send = screen.getByText("Send") as HTMLButtonElement;
    expect(send.disabled).toBe(true);
    fireEvent.click(red);
    fireEvent.click(screen.getByLabelText("b"));
    fireEvent.input(screen.getByLabelText("Your answer to Tags"), { target: { value: "own tag" } });
    fireEvent.click(send);
    await waitFor(() => expect(reply).toHaveBeenCalledWith("s", "q1", { answers: [["red"], ["b", "own tag"]] }));
    await waitFor(() => expect(screen.queryByText("Which color?")).toBeNull());
  });

  it("dismisses with an optional message", async () => {
    const dismiss = vi.fn(async () => undefined);
    mount([asked], { dismiss });
    await screen.findByText("Which color?");
    fireEvent.click(screen.getByText("Dismiss…"));
    fireEvent.input(screen.getByLabelText("Message for the agent"), { target: { value: "  skip it  " } });
    fireEvent.click(screen.getByText("Dismiss"));
    await waitFor(() => expect(dismiss).toHaveBeenCalledWith("s", "q1", { message: "skip it" }));
  });

  it("dismisses without a message when the note is empty", async () => {
    const dismiss = vi.fn(async () => undefined);
    mount([asked], { dismiss });
    await screen.findByText("Which color?");
    fireEvent.click(screen.getByText("Dismiss…"));
    fireEvent.click(screen.getByText("Dismiss"));
    await waitFor(() => expect(dismiss).toHaveBeenCalledWith("s", "q1", {}));
  });

  it("shows the websearch consent from an event and leaves on question.replied", async () => {
    const { emit } = mount([]);
    const consent: QuestionRequest = {
      id: "w1",
      session_id: "s",
      kind: "websearch",
      items: [{ header: "Web search", text: "Allow web search?", multiple: false, options: [{ label: "Allow" }, { label: "Turn off" }] }],
    };
    await Promise.resolve();
    emit({ type: "question.asked", data: consent } as Event);
    await screen.findByText("Allow web search?");
    expect(screen.getByRole("dialog", { name: "Web search" })).toBeTruthy();
    emit({ type: "question.replied", data: { id: "w1", session_id: "s", dismissed: false } } as Event);
    await waitFor(() => expect(screen.queryByText("Allow web search?")).toBeNull());
  });
});
