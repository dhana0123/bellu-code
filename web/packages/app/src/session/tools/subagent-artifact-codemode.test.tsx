import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";
import { DockProvider, useDock } from "../../shell/right-dock";
import { describePart } from "../parts";
import { rendererFor } from "./registry";
import type { ToolView } from "./types";

function mount(tool: string, input: unknown, output = "", metadata?: Record<string, unknown>, extra?: Record<string, unknown>) {
  const part: Part = {
    id: "t", message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1000, time_updated: 2000,
    data: { tool, status: "completed", input, output, ...(metadata ? { metadata } : {}), ...extra },
  };
  const view = describePart(part) as ToolView;
  const R = rendererFor(tool);
  let dock: ReturnType<typeof useDock>;
  const Probe = () => {
    dock = useDock();
    return null;
  };
  const c = render(() => (
    <DockProvider>
      <Probe />
      <R part={part} view={view} sessionId="s" />
    </DockProvider>
  )).container;
  return { c, dock: () => dock! };
}

describe("subagent renderer", () => {
  it("shows a single row with the subagent label", () => {
    const { c } = mount("subagent", { description: "Scan repo", subagent_type: "explore" }, "done", { session_id: "child1" });
    const label = c.querySelector("[data-inline-label]")?.textContent ?? "";
    expect(c.querySelectorAll("[data-inline-label]").length).toBe(1);
    expect(label).toContain("Scan repo");
  });
  it("keeps the Open session link", () => {
    const { c } = mount("subagent", { prompt: "x" }, "done", { session_id: "child1" });
    const link = c.querySelector("[data-child-session]");
    expect(link?.textContent).toContain("Open session");
    expect(link?.getAttribute("href")).toContain("child1");
  });
});

describe("artifact renderer", () => {
  it("shows title and version, and Open selects the artifact in the dock", () => {
    const { c, dock } = mount("artifact", { action: "create" }, "Created", { artifact_id: "a1", version: 2, title: "Report" });
    expect(c.querySelector("[data-artifact-title]")?.textContent).toBe("Report");
    expect(c.querySelector("[data-artifact-version]")?.textContent).toBe("v2");
    fireEvent.click(c.querySelector("[data-artifact-open]")!);
    expect(dock().tool()).toBe("artifacts");
    expect(dock().open()).toBe(true);
    expect(dock().artifactId()).toBe("a1");
  });
});

describe("codemode renderer", () => {
  it("shows the program source and the result", () => {
    const { c } = mount("codemode", { code: "return 1+1" }, "Result:\n2");
    expect(c.querySelector("[data-codemode-source] pre")?.textContent).toBe("return 1+1");
    expect(c.querySelector("[data-codemode-output]")?.textContent).toBe("Result:\n2");
  });
});
