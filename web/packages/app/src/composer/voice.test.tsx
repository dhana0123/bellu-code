import { cleanup, fireEvent, render, screen } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { PromptComposer } from "./prompt-composer";
import { createDictation, speechSupport, type RecognitionLike } from "./logic/voice";

let last: FakeRec | undefined;
class FakeRec implements RecognitionLike {
  lang = "";
  continuous = false;
  interimResults = false;
  onresult: RecognitionLike["onresult"] = null;
  onerror: RecognitionLike["onerror"] = null;
  onend: RecognitionLike["onend"] = null;
  started = false;
  constructor() {
    // eslint-disable-next-line @typescript-eslint/no-this-alias
    last = this;
  }
  start() {
    this.started = true;
  }
  stop() {
    this.started = false;
  }
  say(transcript: string, isFinal: boolean) {
    this.onresult?.({ resultIndex: 0, results: [{ isFinal, 0: { transcript } }] });
  }
}
const w = window as unknown as Record<string, unknown>;
afterEach(() => {
  cleanup();
  delete w.SpeechRecognition;
  delete w.webkitSpeechRecognition;
  last = undefined;
});

describe("speechSupport", () => {
  it("detects standard and prefixed constructors", () => {
    expect(speechSupport({})).toBeUndefined();
    expect(speechSupport({ webkitSpeechRecognition: FakeRec })).toBe(FakeRec);
  });
});

describe("dictation in the composer", () => {
  it("hides the mic button when unsupported", () => {
    render(() => <PromptComposer />);
    expect(screen.queryByRole("button", { name: "Dictate" })).toBeNull();
  });

  it("offers no voice input in the desktop app, even when speech is supported", () => {
    w.SpeechRecognition = FakeRec;
    w.belluDesktop = { platform: "win32" };
    try {
      render(() => <PromptComposer />);
      expect(screen.queryByRole("button", { name: "Dictate" })).toBeNull();
      expect(screen.queryByRole("button", { name: "Voice mode" })).toBeNull();
      expect(screen.getByRole("button", { name: "Send" })).toBeTruthy();
    } finally {
      delete w.belluDesktop;
    }
  });
  it("toggles aria-pressed", () => {
    w.SpeechRecognition = FakeRec;
    render(() => <PromptComposer />);
    const mic = screen.getByRole("button", { name: "Dictate" });
    expect(mic.getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(mic);
    expect(mic.getAttribute("aria-pressed")).toBe("true");
    expect(last?.started).toBe(true);
    fireEvent.click(mic);
    expect(mic.getAttribute("aria-pressed")).toBe("false");
    expect(last?.started).toBe(false);
  });

  it("inserts final text at the caret and keeps interim text out of the box", () => {
    w.SpeechRecognition = FakeRec;
    render(() => <PromptComposer />);
    const area = screen.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(area, { target: { value: "helloworld" } });
    area.setSelectionRange(5, 5);
    fireEvent.click(screen.getByRole("button", { name: "Dictate" }));
    last!.say("big", false);
    expect(area.value).toBe("helloworld");
    expect(document.querySelector("[data-dictation-interim]")?.textContent).toBe("big");
    last!.say("big", true);
    expect(area.value).toBe("hello big world");
    expect(document.querySelector("[data-dictation-interim]")).toBeNull();
  });

  it("stops and shows a message on error", () => {
    w.SpeechRecognition = FakeRec;
    render(() => <PromptComposer />);
    const mic = screen.getByRole("button", { name: "Dictate" });
    fireEvent.click(mic);
    last!.onerror?.({ error: "not-allowed" });
    expect(mic.getAttribute("aria-pressed")).toBe("false");
    expect(screen.getByRole("alert").textContent).toContain("not-allowed");
  });
});

describe("createDictation", () => {
  it("returns undefined without support and reports end", () => {
    expect(createDictation({ win: {}, onFinal() {}, onInterim() {}, onError() {}, onEnd() {} })).toBeUndefined();
    let ended = 0;
    const d = createDictation({ win: { SpeechRecognition: FakeRec }, lang: "fr", onFinal() {}, onInterim() {}, onError() {}, onEnd: () => ended++ })!;
    d.start();
    expect(last?.lang).toBe("fr");
    last!.onend?.();
    expect(ended).toBe(1);
    expect(d.active()).toBe(false);
  });
});
