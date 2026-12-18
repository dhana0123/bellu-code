import type { Event, Item, QuestionRequest } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { answerFor, applyQuestionEvent, buildAnswers, canSend, emptyDraft, pickOption, questionsFor, questionTitle, typeAnswer } from "./question";

const single: Item = { header: "Color", text: "Pick one", multiple: false, options: [{ label: "red" }, { label: "blue" }] };
const multi: Item = { header: "Tags", text: "Pick any", multiple: true, options: [{ label: "a" }, { label: "b" }, { label: "c" }] };
const req = (id: string, session_id = "s"): QuestionRequest => ({ id, session_id, kind: "question", items: [single] });

describe("question events", () => {
  it("adds asked questions of the session once and removes replied ones", () => {
    const asked = { type: "question.asked", data: req("q1") } as Event;
    let list = applyQuestionEvent([], "s", asked);
    expect(list.map((q) => q.id)).toEqual(["q1"]);
    expect(applyQuestionEvent(list, "s", asked)).toBe(list);
    list = applyQuestionEvent(list, "s", { type: "question.replied", data: { id: "q1", session_id: "s", dismissed: true } } as Event);
    expect(list).toEqual([]);
  });
  it("ignores other sessions and other event types", () => {
    const list = [req("q1")];
    expect(applyQuestionEvent(list, "s", { type: "question.asked", data: req("q2", "other") } as Event)).toBe(list);
    expect(applyQuestionEvent(list, "s", { type: "session.idle", data: { session_id: "s" } } as Event)).toBe(list);
  });
  it("filters the initial list by session", () => {
    expect(questionsFor([req("a"), req("b", "x")], "s").map((q) => q.id)).toEqual(["a"]);
  });
});

describe("drafts and answers", () => {
  it("single choice keeps one pick and typing replaces it", () => {
    let d = pickOption(emptyDraft(), "red", false);
    d = pickOption(d, "blue", false);
    expect(answerFor(single, d)).toEqual(["blue"]);
    d = typeAnswer(d, "  green ", false);
    expect(d.selected).toEqual([]);
    expect(answerFor(single, d)).toEqual(["green"]);
    expect(answerFor(single, pickOption(d, "red", false))).toEqual(["red"]);
  });
  it("multiple choice toggles picks in option order and adds typed text", () => {
    let d = pickOption(emptyDraft(), "c", true);
    d = pickOption(d, "a", true);
    d = typeAnswer(d, "other", true);
    expect(answerFor(multi, d)).toEqual(["a", "c", "other"]);
    expect(answerFor(multi, pickOption(d, "a", true))).toEqual(["c", "other"]);
  });
  it("builds one list per item, empty for unanswered items", () => {
    const answers = buildAnswers([single, multi], [pickOption(emptyDraft(), "red", false)]);
    expect(answers).toEqual([["red"], []]);
    expect(canSend(answers)).toBe(true);
    expect(canSend(buildAnswers([single, multi], [emptyDraft(), typeAnswer(emptyDraft(), "   ", true)]))).toBe(false);
  });
  it("cuts typed text to the server limit", () => {
    expect(typeAnswer(emptyDraft(), "x".repeat(5000), true).typed).toHaveLength(4000);
  });
  it("titles the websearch consent", () => {
    expect(questionTitle("websearch")).toBe("Web search");
    expect(questionTitle("question")).toBe("Question");
  });
});
