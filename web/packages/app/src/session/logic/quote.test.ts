import { describe, expect, it } from "vitest";
import { composePrompt, quoteBlock, truncateQuote } from "./quote";

describe("quote", () => {
  it("leaves short text alone and cuts long text at 4000 with an ellipsis", () => {
    expect(truncateQuote("abc")).toBe("abc");
    expect(truncateQuote("a".repeat(4000))).toHaveLength(4000);
    const cut = truncateQuote("a".repeat(4001));
    expect(cut).toHaveLength(4001);
    expect(cut.endsWith("…")).toBe(true);
  });

  it("prefixes every line and ends with a blank line", () => {
    expect(quoteBlock(["one\ntwo"])).toBe("> one\n> two\n\n");
  });

  it("joins multiple quotes in order and skips blank ones", () => {
    expect(quoteBlock(["a", "  \n", "b"])).toBe("> a\n\n> b\n\n");
  });

  it("composes quotes then typed text", () => {
    expect(composePrompt(["q"], "hi")).toBe("> q\n\nhi");
    expect(composePrompt([], "hi")).toBe("hi");
  });
});
