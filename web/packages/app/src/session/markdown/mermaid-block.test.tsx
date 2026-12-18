import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  render: vi.fn(),
  initialize: vi.fn(),
}));
vi.mock("mermaid", () => ({ default: { render: mocks.render, initialize: mocks.initialize } }));

import { MermaidBlock } from "./mermaid-block";
import { enqueueMermaid, nextMermaidId } from "./mermaid-queue";

beforeEach(() => {
  mocks.render.mockReset();
  mocks.initialize.mockReset();
});
afterEach(cleanup);

describe("MermaidBlock", () => {
  it("renders an svg for a valid diagram with strict security", async () => {
    mocks.render.mockResolvedValue({ svg: '<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>' });
    const { container } = render(() => <MermaidBlock source="graph TD; A-->B" />);
    await waitFor(() => expect(container.querySelector('[role="img"] svg')).not.toBeNull());
    expect(container.querySelector('[role="img"]')!.getAttribute("aria-label")).toBe("Diagram");
    expect(mocks.initialize).toHaveBeenCalledWith(expect.objectContaining({ securityLevel: "strict", startOnLoad: false }));
  });

  it("shows the failure message and source when rendering fails", async () => {
    mocks.render.mockRejectedValue(new Error("parse error"));
    const { container, findByText } = render(() => <MermaidBlock source="not a diagram" />);
    await findByText("Diagram could not be drawn");
    expect(container.querySelector("[data-mermaid-source]")!.textContent).toContain("not a diagram");
  });

  it("sanitises scripts and event handler attributes", async () => {
    mocks.render.mockResolvedValue({
      svg: '<svg xmlns="http://www.w3.org/2000/svg"><script>window.x=1</script><rect onclick="alert(1)" width="1" height="1"/></svg>',
    });
    const { container } = render(() => <MermaidBlock source="graph TD; A-->B" />);
    await waitFor(() => expect(container.querySelector("svg")).not.toBeNull());
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("[onclick]")).toBeNull();
    expect(container.querySelector("rect")).not.toBeNull();
  });

  it("toggles the source view with a copy control", async () => {
    mocks.render.mockResolvedValue({ svg: "<svg xmlns='http://www.w3.org/2000/svg'></svg>" });
    const { container, getByText } = render(() => <MermaidBlock source="graph TD; A-->B" />);
    expect(container.querySelector("[data-mermaid-source]")).toBeNull();
    fireEvent.click(getByText("Source"));
    expect(container.querySelector("[data-mermaid-source]")!.textContent).toContain("A-->B");
    expect(getByText("Copy")).toBeTruthy();
  });
});

describe("mermaid queue", () => {
  it("runs tasks one at a time in order and survives failures", async () => {
    const order: string[] = [];
    let active = 0;
    const task = (name: string, fail = false) => async () => {
      active += 1;
      expect(active).toBe(1);
      await new Promise((r) => setTimeout(r, 5));
      order.push(name);
      active -= 1;
      if (fail) throw new Error(name);
      return name;
    };
    const results = await Promise.allSettled([
      enqueueMermaid(task("a")),
      enqueueMermaid(task("b", true)),
      enqueueMermaid(task("c")),
    ]);
    expect(order).toEqual(["a", "b", "c"]);
    expect(results.map((r) => r.status)).toEqual(["fulfilled", "rejected", "fulfilled"]);
  });

  it("generates unique ids", () => {
    expect(nextMermaidId()).not.toBe(nextMermaidId());
  });
});
