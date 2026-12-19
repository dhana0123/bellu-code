import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SettingsApi } from "./api";
import { mcpCreateBody, McpPage, validateMcpForm } from "./mcp";

window.scrollTo = () => {};
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const status = (over: Record<string, unknown> = {}) => ({ name: "docs", status: "connected", auth: "none", tools: 3, ...over });

function setup(list: unknown[] = [], extra: { create?: ReturnType<typeof vi.fn>; start?: ReturnType<typeof vi.fn>; connect?: ReturnType<typeof vi.fn> } = {}) {
  const create = extra.create ?? vi.fn(async () => status());
  const start = extra.start ?? vi.fn(async () => ({ url: "https://auth.example/authorize" }));
  const connect = extra.connect ?? vi.fn(async () => status());
  const api = { mcp: { list: async () => ({ data: list }), create, connect, auth: { start } } } as unknown as SettingsApi;
  render(() => <McpPage api={api} />);
  return { create, start, connect };
}

describe("mcp form helpers", () => {
  it("validates name, type and command or url", () => {
    expect(validateMcpForm({ name: " ", type: "local", command: "x", url: "" })).toMatch(/Name/);
    expect(validateMcpForm({ name: "a", type: "other", command: "x", url: "" })).toMatch(/Type/);
    expect(validateMcpForm({ name: "a", type: "local", command: "  ", url: "" })).toMatch(/Command/);
    expect(validateMcpForm({ name: "a", type: "remote", command: "x", url: " " })).toMatch(/URL/);
    expect(validateMcpForm({ name: "a", type: "remote", command: "", url: "https://x" })).toBeUndefined();
  });
  it("builds the create body", () => {
    expect(mcpCreateBody({ name: " a ", type: "local", command: "npx  -y srv", url: "u" })).toEqual({ name: "a", server: { type: "local", command: ["npx", "-y", "srv"] } });
    expect(mcpCreateBody({ name: "b", type: "remote", command: "c", url: " https://x " })).toEqual({ name: "b", server: { type: "remote", url: "https://x" } });
  });
});

describe("McpPage", () => {
  it("shows tool count on each card", async () => {
    setup([status(), status({ name: "one", tools: 1 })]);
    await screen.findByText("3 tools");
    expect(screen.getByText("1 tool")).toBeTruthy();
  });

  it("offers Sign in only when auth is required and opens the URL safely", async () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const { start } = setup([status({ name: "plain" }), status({ name: "remote", auth: "required" })]);
    await screen.findByText("remote");
    expect(screen.getAllByRole("button", { name: /Sign in/ })).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "Sign in to remote" }));
    await waitFor(() => expect(open).toHaveBeenCalledWith("https://auth.example/authorize", "_blank", "noopener,noreferrer"));
    expect(start).toHaveBeenCalledWith("remote");
  });

  it("blocks an invalid submit without calling mcp.create", async () => {
    const { create } = setup();
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect((await screen.findByRole("alert")).textContent).toMatch(/Name is required/);
    expect(create).not.toHaveBeenCalled();
  });

  it("submits a valid local server and clears the form", async () => {
    const { create } = setup();
    fireEvent.input(screen.getByLabelText("Name"), { target: { value: "files" } });
    fireEvent.input(screen.getByLabelText("Command"), { target: { value: "npx -y srv" } });
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ name: "files", server: { type: "local", command: ["npx", "-y", "srv"] } }));
    await waitFor(() => expect((screen.getByLabelText("Name") as HTMLInputElement).value).toBe(""));
  });

  it("submits a remote server using the URL field", async () => {
    const { create } = setup();
    fireEvent.input(screen.getByLabelText("Name"), { target: { value: "web" } });
    fireEvent.change(screen.getByLabelText("Type"), { target: { value: "remote" } });
    fireEvent.input(screen.getByLabelText("URL"), { target: { value: "https://x.example/mcp" } });
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ name: "web", server: { type: "remote", url: "https://x.example/mcp" } }));
  });

  it("shows the server error message when create fails", async () => {
    const create = vi.fn(async () => {
      throw new Error("server already exists");
    });
    setup([], { create });
    fireEvent.input(screen.getByLabelText("Name"), { target: { value: "dup" } });
    fireEvent.input(screen.getByLabelText("Command"), { target: { value: "x" } });
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect((await screen.findByText("server already exists")).getAttribute("role")).toBe("alert");
  });
});
describe("McpDialog", () => {
  const failed = (over: Record<string, unknown> = {}) => status({ name: "bad", status: "failed", tools: 0, error: "spawn ENOENT", ...over });
  const open = async (list: unknown[], extra = {}) => {
    const r = setup(list, extra);
    fireEvent.click(await screen.findByText(String((list[0] as { name: string }).name)));
    await screen.findByRole("dialog");
    return r;
  };
  it("opens from a card and shows status, auth, tools and error", async () => {
    await open([failed()]);
    const dialog = screen.getByRole("dialog");
    expect(dialog.textContent).toContain("failed");
    expect(dialog.textContent).toContain("spawn ENOENT");
    expect(dialog.querySelector('[data-slot="dialog-auth"]')?.textContent).toBe("none");
    expect(dialog.querySelector('[data-slot="dialog-tools"]')?.textContent).toBe("0");
  });
  it("copies a summary and confirms Copied for 2 s", async () => {
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    await open([failed()]);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      fireEvent.click(screen.getByRole("button", { name: "Copy details" }));
      await vi.advanceTimersByTimeAsync(0);
      expect(writeText).toHaveBeenCalledWith("Name: bad\nStatus: failed\nError: spawn ENOENT");
      expect(screen.getByRole("dialog").querySelector('[data-slot="copied"]')?.textContent).toBe("Copied");
      await vi.advanceTimersByTimeAsync(1999);
      expect(screen.getByRole("dialog").querySelector('[data-slot="copied"]')?.textContent).toBe("Copied");
      await vi.advanceTimersByTimeAsync(2);
      expect(screen.getByRole("dialog").querySelector('[data-slot="copied"]')?.textContent).toBe("");
    } finally {
      vi.useRealTimers();
    }
  });
  it("shows Retry only for failed servers and calls mcp.connect", async () => {
    const { connect } = await open([failed()]);
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(connect).toHaveBeenCalledWith("bad"));
  });
  it("hides Retry for a connected server", async () => {
    await open([status()]);
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });
  it("renders error text literally as text nodes", async () => {
    await open([failed({ error: "<b>x</b>" })]);
    const pre = screen.getByRole("dialog").querySelector('[data-slot="dialog-error"]')!;
    expect(pre.textContent).toBe("<b>x</b>");
    expect(pre.querySelector("b")).toBeNull();
  });
});
