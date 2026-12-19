import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { MemoryRouter, Route } from "@solidjs/router";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { BelluClient } from "../events/provider";
import type { ComposerOptions } from "./options";
import { attachmentText, matches, mcpRows, PlusMenu } from "./plus-menu";

afterEach(cleanup);

describe("plus menu helpers", () => {
  it("joins config servers with live status", () => {
    const rows = mcpRows({ b: { enabled: false }, a: {} }, [{ name: "a", status: "connected", auth: "none", tools: 0 }, { name: "c", status: "failed", error: "x", auth: "none", tools: 0 }]);
    expect(rows).toEqual([
      { name: "a", enabled: true, status: "connected", error: undefined },
      { name: "b", enabled: false },
      { name: "c", enabled: true, status: "failed", error: "x" },
    ]);
  });
  it("matches case-insensitively and fences attachments", () => {
    expect(matches("PL", "plan")).toBe(true);
    expect(matches("zz", "plan", undefined)).toBe(false);
    expect(attachmentText("a.md", "x\n```\ny\n")).toBe("File a.md:\n~~~~\nx\n```\ny\n~~~~");
  });
});

function setup(update = vi.fn(async () => ({}))) {
  const [agent, setAgent] = createSignal("");
  const options = {
    agents: () => [
      { name: "build", description: "Writes code", mode: "primary" },
      { name: "plan", description: "Plans first", mode: "primary" },
    ],
    agent,
    setAgent,
  } as unknown as ComposerOptions;
  const client = {
    skill: { list: async () => ({ skills: [{ name: "deploy", description: "Ships it", content: "", path: "" }], warnings: [] }) },
    mcp: { list: async () => ({ data: [{ name: "docs", status: "connected", auth: "none", tools: 0 }] }) },
    config: { get: async () => ({ mcp: { docs: {} } }), update },
  } as unknown as BelluClient;
  const close = vi.fn();
  const insert = vi.fn();
  const onFiles = vi.fn();
  render(() => (
    <MemoryRouter root={(p) => p.children}>
      <Route path="*" component={() => <PlusMenu client={client} options={options} close={close} onInsert={insert} onFiles={onFiles} />} />
    </MemoryRouter>
  ));
  return { agent, close, insert, update, onFiles };
}

describe("PlusMenu", () => {
  it("picks an agent and closes", async () => {
    const s = setup();
    fireEvent.click(await screen.findByText("plan"));
    expect(s.agent()).toBe("plan");
    expect(s.close).toHaveBeenCalled();
  });
  it("filters by the search text and inserts a skill request", async () => {
    const s = setup();
    await screen.findByText("deploy");
    fireEvent.input(screen.getByLabelText("Search agents, skills and tools"), { target: { value: "ship" } });
    expect(screen.queryByText("build")).toBeNull();
    fireEvent.click(screen.getByText("deploy"));
    expect(s.insert).toHaveBeenCalledWith("/deploy ");
  });
  it("opens MCP servers and switches one off through the config", async () => {
    const s = setup();
    fireEvent.click(await screen.findByText("MCP servers"));
    const sw = await screen.findByRole("switch", { name: "Use docs" });
    expect(sw.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(sw);
    await waitFor(() => expect(s.update).toHaveBeenCalledWith({ mcp: { docs: { enabled: false } } }));
    expect(screen.getByText("Manage").closest("a")?.getAttribute("href")).toBe("/customize?tab=mcp");
  });
  it("Attach hands picked files to onFiles and never inserts text", async () => {
    const s = setup();
    await screen.findByText("plan");
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;
    const f = new File(["hi"], "a.txt", { type: "text/plain" });
    fireEvent.change(input, { target: { files: [f] } });
    expect(s.onFiles).toHaveBeenCalledWith([f]);
    expect(s.insert).not.toHaveBeenCalled();
    expect(s.close).toHaveBeenCalled();
  });
});
