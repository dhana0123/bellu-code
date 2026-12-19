import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { HISTORY_KEY } from "./logic/history";
import { resetSharedHistory } from "./logic/shared-history";
import { PromptComposer } from "./prompt-composer";
import type { Suggest } from "./suggest";

beforeEach(() => {
  localStorage.clear();
  resetSharedHistory();
});
afterEach(cleanup);

function box(view: ReturnType<typeof render>) {
  return view.getByLabelText("Prompt") as HTMLTextAreaElement;
}
function type(el: HTMLTextAreaElement, value: string) {
  el.value = value;
  el.setSelectionRange(value.length, value.length);
  fireEvent.input(el);
}
async function send(el: HTMLTextAreaElement, value: string) {
  type(el, value);
  fireEvent.keyDown(el, { key: "Enter" });
  await waitFor(() => expect(el.value).toBe(""));
}

describe("prompt history keys", () => {
  it("recalls older prompts with ArrowUp and restores the draft past the newest", async () => {
    const view = render(() => <PromptComposer onSubmit={() => true} />);
    const el = box(view);
    await send(el, "first");
    await send(el, "second");
    expect(JSON.parse(localStorage.getItem(HISTORY_KEY) ?? "[]")).toEqual(["first", "second"]);

    type(el, "draft");
    el.setSelectionRange(0, 0);
    fireEvent.keyDown(el, { key: "ArrowUp" });
    await waitFor(() => expect(el.value).toBe("second"));
    el.setSelectionRange(0, 0);
    fireEvent.keyDown(el, { key: "ArrowUp" });
    await waitFor(() => expect(el.value).toBe("first"));
    el.setSelectionRange(5, 5);
    fireEvent.keyDown(el, { key: "ArrowDown" });
    await waitFor(() => expect(el.value).toBe("second"));
    el.setSelectionRange(6, 6);
    fireEvent.keyDown(el, { key: "ArrowDown" });
    await waitFor(() => expect(el.value).toBe("draft"));
  });

  it("ignores ArrowUp when the caret is not at the start", async () => {
    const view = render(() => <PromptComposer onSubmit={() => true} />);
    const el = box(view);
    await send(el, "old");
    type(el, "abc");
    expect(fireEvent.keyDown(el, { key: "ArrowUp" })).toBe(true);
    expect(el.value).toBe("abc");
  });

  it("leaves arrows to the popup while it is open", async () => {
    const suggest: Suggest = {
      mentions: async () => ({
        targets: [
          { kind: "session", label: "A", value: "a" },
          { kind: "session", label: "B", value: "b" },
        ],
        errors: [],
      }),
      commands: async () => ({ commands: [], errors: [] }),
    };
    const view = render(() => <PromptComposer suggest={suggest} onSubmit={() => true} />);
    const el = box(view);
    await send(el, "old prompt");
    el.value = "@";
    el.setSelectionRange(1, 1);
    fireEvent.input(el);
    await waitFor(() => expect(view.getAllByRole("option").length).toBe(2));
    el.setSelectionRange(0, 0);
    fireEvent.keyDown(el, { key: "ArrowUp" });
    expect(el.value).toBe("@");
    expect(view.getAllByRole("option")[1].getAttribute("aria-selected")).toBe("true");
  });
});
