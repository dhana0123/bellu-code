import { describe, expect, it } from "vitest";
import { renderMarkdown } from "../markdown";
import { healBlock } from "./md-heal";

describe("healBlock inline markers", () => {
  it.each([
    ["**bol", "**bol**"],
    ["*ita", "*ita*"],
    ["_ita", "_ita_"],
    ["~~gone", "~~gone~~"],
    ["`cod", "`cod`"],
    ["``a ` b", "``a ` b``"],
  ])("closes %j", (input, expected) => {
    expect(healBlock(input)).toBe(expected);
  });

  it("closes nested markers in reverse order", () => {
    expect(healBlock("**bold *and ital")).toBe("**bold *and ital***");
    expect(healBlock("**a ~~b `c")).toBe("**a ~~b `c`~~**");
  });

  it("leaves complete markup alone", () => {
    expect(healBlock("**done** and `x` and *y*")).toBe("**done** and `x` and *y*");
  });

  it("does not treat intra-word underscores as markers", () => {
    expect(healBlock("snake_case_name")).toBe("snake_case_name");
  });

  it("removes a trailing opener that has no content", () => {
    expect(healBlock("foo **")).toBe("foo");
    expect(healBlock("foo `")).toBe("foo");
    expect(healBlock("**bold *")).toBe("**bold**");
  });

  it("ignores markers inside closed code spans and escapes", () => {
    expect(healBlock("use `a*b` and **x")).toBe("use `a*b` and **x**");
    expect(healBlock("price \\*5")).toBe("price \\*5");
  });

  it("only heals the last paragraph", () => {
    expect(healBlock("*one\n\n**two")).toBe("*one\n\n**two**");
  });
});

describe("healBlock links", () => {
  it("hides a dangling link url", () => {
    expect(healBlock("see [docs](http://exa")).toBe("see docs");
    expect(healBlock("see [a](b")).toBe("see a");
    expect(healBlock("see [a](")).toBe("see a");
  });

  it("keeps complete links and bare labels", () => {
    expect(healBlock("[a](b) done")).toBe("[a](b) done");
    expect(healBlock("see [lab")).toBe("see [lab");
  });
});

describe("healBlock bare block markers", () => {
  it.each(["-", "*", "+", "1.", "12)", "#", "######", ">", "  - "])("holds %j", (marker) => {
    expect(healBlock(marker)).toBe("");
  });

  it("releases the block once a word follows", () => {
    expect(healBlock("- item")).toBe("- item");
    expect(healBlock("## Title")).toBe("## Title");
    expect(healBlock("#######")).toBe("#######");
  });
});

describe("healBlock fences and math", () => {
  it("returns an open fence unchanged", () => {
    const s = "```ts\nconst a = **b";
    expect(healBlock(s)).toBe(s);
  });

  it("returns open math unchanged", () => {
    expect(healBlock("$$\nx **")).toBe("$$\nx **");
    expect(healBlock("so $a_b **c")).toBe("so $a_b **c");
  });

  it("heals text after a closed fence and closed math", () => {
    expect(healBlock("```\ncode\n```\n**x")).toBe("```\ncode\n```\n**x**");
    expect(healBlock("$a_b$ and **x")).toBe("$a_b$ and **x**");
  });
});

describe("healBlock rendered through renderMarkdown", () => {
  it("turns **bol into strong", () => {
    expect(renderMarkdown(healBlock("**bol"))).toContain("<strong>bol</strong>");
  });

  it("renders a dangling link as its label without an anchor", () => {
    const html = renderMarkdown(healBlock("see [docs](http://exa"));
    expect(html).toContain("docs");
    expect(html).not.toContain("<a");
    expect(html).not.toContain("](");
  });

  it("renders a held bare marker as nothing", () => {
    expect(renderMarkdown(healBlock("-")).replace(/<[^>]*>/g, "").trim()).toBe("");
  });

  it("renders healed inline code", () => {
    expect(renderMarkdown(healBlock("run `ls"))).toContain("<code>ls</code>");
  });
});
