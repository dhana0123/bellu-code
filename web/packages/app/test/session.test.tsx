import { RequestError, type Message, type Part, type PermissionRequest, type SessionInfo } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { sortSessions } from "../src/home/home";
import { Composer } from "../src/session/composer";
import { PermissionDock } from "../src/session/permission-dock";
import { Timeline } from "../src/session/timeline";

afterEach(cleanup);
const info = (id: string, updated: number): SessionInfo => ({
  agent: "build", busy: false, cost: 0, id, project_id: "p", time_created: 1, time_updated: updated,
  title: `T-${id}`, tokens_input: 0, tokens_output: 0,
});
const msg = (id: string, seq: number, role = "assistant"): Message => ({ id, role, seq, session_id: "s", time_created: 1 });
const part = (id: string, ordinal: number, type: string, data: unknown): Part => ({
  id, message_id: "m1", ordinal, type, data, session_id: "s", time_created: 1, time_updated: 1,
});
const withClient = (client: object, ui: () => unknown) =>
  render(() => <AppEventsProvider client={{ subscribe: () => () => {}, ...client } as unknown as BelluClient}>{ui() as never}</AppEventsProvider>);
const errBody = (message: string) => ({ error: { code: "x", message, retryable: false } });

describe("session list order", () => {
  it("puts the newest update first", () => {
    expect(sortSessions([info("a", 1), info("b", 9), info("c", 4)]).map((s) => s.id)).toEqual(["b", "c", "a"]);
  });
});

describe("timeline part rendering", () => {
  it("renders each part type", () => {
    const parts: Part[] = [
      part("p1", 0, "text", { text: "hello **world**" }),
      part("p2", 1, "reasoning", { text: "thinking" }),
      part("p3", 2, "tool", { tool: "shell", status: "completed", input: { cmd: "ls" }, output: "file.txt" }),
      part("p4", 3, "tool", { tool: "edit", status: "error", error: "denied" }),
      part("p5", 4, "attachment", { name: "a.png" }),
      part("p6", 5, "compaction", { summary: "short" }),
      part("p7", 6, "finish", { reason: "stop" }),
    ];
    const { container } = render(() => <Timeline messages={[msg("m1", 1)]} parts={{ m1: parts }} />);
    expect(container.querySelector("strong")?.textContent).toBeTruthy();
    expect(container.querySelector("[data-markdown] strong")?.textContent).toBe("world");
    expect(container.querySelector('[data-part="reasoning"]')).toBeTruthy();
    expect(container.querySelector('[data-part="tool"][data-status="completed"] [data-tool-output]')?.textContent).toBe("file.txt");
    expect(container.querySelector('[data-part="tool"][data-status="error"] [data-tool-error]')?.textContent).toBe("denied");
    expect(container.querySelector('[data-part="attachment"]')?.textContent).toContain("a.png");
    expect(container.querySelector('[data-part="compaction"]')).toBeTruthy();
    expect(container.querySelector('[data-part="finish"]')?.textContent).toContain("stop");
  });
});

describe("permission dock", () => {
  const request: PermissionRequest = { id: "r1", session_id: "s", tool: "shell", target: "ls" };
  it("replies with the chosen answer", async () => {
    const reply = vi.fn(async () => ({}));
    withClient({ permission: { reply } }, () => <PermissionDock sessionId="s" requests={[request]} />);
    fireEvent.click(screen.getByText("Allow always"));
    await waitFor(() => expect(reply).toHaveBeenCalledWith("s", "r1", { reply: "allow-always" }));
  });
  it("keeps the request and shows the error when the reply fails", async () => {
    const reply = vi.fn(async () => {
      throw new RequestError("server", "op", 500, errBody("nope"));
    });
    withClient({ permission: { reply } }, () => <PermissionDock sessionId="s" requests={[request]} />);
    fireEvent.click(screen.getByText("Reject"));
    await waitFor(() => expect(screen.getByText("nope")).toBeTruthy());
    expect(screen.getByText("Allow once")).toBeTruthy();
  });
});

describe("composer error banner", () => {
  const client = (prompt: () => Promise<unknown>) => ({
    agent: { list: async () => ({ data: [] }) },
    model: { list: async () => ({ data: [] }) },
    provider: { list: async () => ({ data: [] }) },
    session: { prompt, interrupt: async () => ({}) },
  });
  it("keeps the unsent input and explains a 409", async () => {
    const prompt = vi.fn(async () => {
      throw new RequestError("conflict", "op", 409, errBody("busy"));
    });
    withClient(client(prompt), () => <Composer sessionId="s" busy={false} />);
    const box = screen.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "do it" } });
    fireEvent.click(screen.getByText("Send"));
    await waitFor(() => expect(document.querySelector("[data-composer-error]")?.textContent).toContain("already running"));
    expect(box.value).toBe("do it");
  });
  it("clears the input after a successful send", async () => {
    const prompt = vi.fn(async () => ({}));
    withClient(client(prompt), () => <Composer sessionId="s" busy={false} />);
    const box = screen.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "hi" } });
    fireEvent.click(screen.getByText("Send"));
    await waitFor(() => expect(box.value).toBe(""));
    expect(prompt).toHaveBeenCalledWith("s", { text: "hi" });
  });
});
