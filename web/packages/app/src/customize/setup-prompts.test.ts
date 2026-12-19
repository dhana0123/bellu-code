import { describe, expect, it } from "vitest";
import { chatWithPrompt, SETUP_PROMPTS } from "./setup-prompts";

describe("setup prompts", () => {
  it("ask the user first and encode safely into the Home address", () => {
    for (const s of Object.values(SETUP_PROMPTS)) expect(s!.prompt.toLowerCase()).toContain("ask me");
    const url = new URL(chatWithPrompt("a & b /c?"), "http://x");
    expect(url.pathname).toBe("/");
    expect(url.searchParams.get("prompt")).toBe("a & b /c?");
  });
});
