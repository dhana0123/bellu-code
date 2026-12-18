import type { Part } from "@bellucode/client";
import { render } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";
import { describePart } from "../parts";
import { GenericRenderer } from "./generic-renderer";
import { rendererFor } from "./registry";
import type { ToolView } from "./types";

const part: Part = {
  id: "t",
  message_id: "m",
  ordinal: 0,
  type: "tool",
  data: { tool: "mystery", status: "completed", input: { a: 1 }, output: "done", metadata: { session_id: "child1" } },
  session_id: "s",
  time_created: 1000,
  time_updated: 3000,
};

describe("rendererFor", () => {
  it("falls back to the generic renderer for unknown names, including prototype keys", () => {
    expect(rendererFor("mystery")).toBe(GenericRenderer);
    expect(rendererFor("constructor")).toBe(GenericRenderer);
  });
  it("generic renderer keeps data attributes", () => {
    const view = describePart(part) as ToolView;
    const R = rendererFor(view.tool);
    const { container } = render(() => <R part={part} view={view} sessionId="s" />);
    expect(container.querySelector('[data-part="tool"]')?.getAttribute("data-status")).toBe("completed");
    expect(container.querySelector("[data-tool-output]")?.textContent).toBe("done");
    expect(container.querySelector("[data-tool-duration]")).not.toBeNull();
  });
});
