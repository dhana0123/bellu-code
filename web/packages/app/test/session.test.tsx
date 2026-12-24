import { MemoryRouter, Route, Router } from "@solidjs/router";
import { RequestError, type Event, type InboxItem, type Message, type Part, type PermissionRequest, type SessionInfo } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { sortSessions } from "../src/home/home";
import { Composer } from "../src/session/composer";
import { createSessionInbox } from "../src/session/inbox-strip";
import { QueuePanel } from "../src/session/queue-panel";
import { SessionHeader } from "../src/session/header";
import { PermissionDock } from "../src/session/permission-dock";
import { SessionScreen } from "../src/session/screen";
import { ShellDataProvider } from "../src/shell/shell-data";
import { Timeline } from "../src/session/timeline";

afterEach(cleanup);
const info = (id: string, updated: number): SessionInfo => ({
  agent: "build", busy: false, cost: 0, id, project_id: "p", time_created: 1, time_updated: updated,
  title: `T-${id}`, tokens_input: 0, tokens_output: 0, tokens_cache_read: 0, tokens_cache_write: 0, title_auto: false,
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
    expect(container.querySelector('[data-part="tool"][data-status="completed"] [data-shell-output]')?.textContent).toBe("file.txt");
    expect(container.querySelector('[data-part="tool-error"]')).toBeNull();
    fireEvent.click(container.querySelector("[data-error-toggle]")!);
    expect(container.querySelector('[data-part="tool-error"] [data-error-message]')?.textContent).toBe("denied");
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

describe("session header", () => {
  it("shows the title with an idle or running status", () => {
    const session = info("s", 1);
    const header = (busy: boolean) => () => (
      <MemoryRouter>
        <Route path="/" component={() => <SessionHeader session={session} messages={[]} busy={busy} />} />
      </MemoryRouter>
    );
    const { container, unmount } = withClient({}, header(false));
    expect(screen.getByText("T-s")).toBeTruthy();
    expect(container.querySelector("[data-session-status]")?.textContent).toBe("Idle");
    unmount();
    const busy = withClient({}, header(true));
    expect(busy.container.querySelector("[data-session-status] .text-shimmer")?.textContent).toBe("Running");
  });
});
describe("composer error banner", () => {
  const client = (prompt: () => Promise<unknown>) => ({
    agent: { list: async () => ({ data: [] }) },
    model: {
      list: async () => ({ data: [] }),
      default: async () => ({ provider_id: "fake", model_id: "m", name: "M", source: "fallback" }),
    },
    provider: { list: async () => ({ data: [] }) },
    session: { prompt, interrupt: async () => ({}) },
  });
  it("keeps the unsent input and shows the server's 409 message", async () => {
    const prompt = vi.fn(async () => {
      throw new RequestError("conflict", "op", 409, errBody("session is running in another process"));
    });
    withClient(client(prompt), () => <Composer sessionId="s" busy={false} />);
    const box = screen.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "do it" } });
    fireEvent.click(screen.getByLabelText("Send"));
    await waitFor(() => expect(document.querySelector("[data-composer-error]")?.textContent).toContain("another process"));
    expect(document.querySelector("[data-composer-error]")?.textContent).not.toContain("already running");
    expect(box.value).toBe("do it");
  });
  it("sends while busy without delivery so the server steers", async () => {
    const prompt = vi.fn(async () => ({ inbox_id: "i1" }));
    withClient(client(prompt), () => <Composer sessionId="s" busy={true} />);
    const box = screen.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "also check tests" } });
    fireEvent.click(screen.getByLabelText("Send"));
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s", { agent: "build", text: "also check tests" }));
    await waitFor(() => expect(box.value).toBe(""));
  });
  it("clears the input after a successful send", async () => {
    const prompt = vi.fn(async () => ({}));
    withClient(client(prompt), () => <Composer sessionId="s" busy={false} />);
    const box = screen.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "hi" } });
    fireEvent.click(screen.getByLabelText("Send"));
    await waitFor(() => expect(box.value).toBe(""));
    expect(prompt).toHaveBeenCalledWith("s", { agent: "build", text: "hi" });
  });
});

describe("queue panel on the session screen", () => {
  const item = (id: string, seq: number, over: Partial<InboxItem> = {}): InboxItem => ({
    id, seq, session_id: "s", kind: "prompt", delivery: "steer", status: "pending", text: `text ${id}`, time_created: 1, time_updated: 1, ...over,
  });
  function mount(inbox: object) {
    let emit: (e: Event) => void = () => {};
    const client = {
      subscribe: (h: { onEvent: (e: Event) => void }) => {
        emit = h.onEvent;
        return () => {};
      },
      inbox,
    } as unknown as BelluClient;
    const Strip = () => {
      const inbox = createSessionInbox(() => "s");
      return <QueuePanel sessionId="s" inbox={inbox} />;
    };
    const view = render(() => (
      <AppEventsProvider client={client}>
        <Strip />
      </AppEventsProvider>
    ));
    return { view, emit: (e: Event) => emit(e) };
  }
  const rows = () => [...document.querySelectorAll("[data-inbox-item]")].map((r) => r.getAttribute("data-inbox-item"));

  it("lists pending items and follows inbox events", async () => {
    const { emit } = mount({ list: async () => ({ data: [item("a", 1)] }) });
    await waitFor(() => expect(rows()).toEqual(["a"]));
    expect(screen.getByText("text a")).toBeTruthy();
    expect(document.querySelector("[data-delivery-chip]")?.textContent).toBe("Steer");
    emit({ type: "inbox.added", data: { item: item("b", 2, { delivery: "queue" }) } } as Event);
    await waitFor(() => expect(rows()).toEqual(["a", "b"]));
    emit({ type: "inbox.delivered", data: { item: item("a", 1, { status: "delivered" }) } } as Event);
    await waitFor(() => expect(rows()).toEqual(["b"]));
    expect(document.querySelector("[data-delivery-chip]")?.textContent).toBe("Queued");
    emit({ type: "inbox.removed", data: { item: item("b", 2, { status: "cancelled" }) } } as Event);
    await waitFor(() => expect(document.querySelector("[data-component=queue-panel]")).toBeNull());
  });

  it("switches the mode and cancels an item", async () => {
    const update = vi.fn(async (_s: string, id: string, body: { delivery?: string }) => item(id, 1, { delivery: body.delivery ?? "steer" }));
    const cancel = vi.fn(async () => undefined);
    mount({ list: async () => ({ data: [item("a", 1)] }), update, cancel });
    await waitFor(() => expect(rows()).toEqual(["a"]));
    fireEvent.click(screen.getByLabelText("Switch to queue: text a"));
    await waitFor(() => expect(update).toHaveBeenCalledWith("s", "a", { delivery: "queue" }));
    await waitFor(() => expect(document.querySelector("[data-delivery-chip]")?.textContent).toBe("Queued"));
    fireEvent.click(screen.getByLabelText("Remove: text a"));
    await waitFor(() => expect(cancel).toHaveBeenCalledWith("s", "a"));
    await waitFor(() => expect(rows()).toEqual([]));
  });

  it("keeps the item and shows the error when cancel fails", async () => {
    const cancel = vi.fn(async () => {
      throw new RequestError("conflict", "inbox.cancel", 409, errBody("already delivered"));
    });
    mount({ list: async () => ({ data: [item("a", 1)] }), cancel });
    await waitFor(() => expect(rows()).toEqual(["a"]));
    fireEvent.click(screen.getByLabelText("Remove: text a"));
    await waitFor(() => expect(screen.getByText("already delivered")).toBeTruthy());
    expect(rows()).toEqual(["a"]);
  });
});

describe("resume", () => {
  function mountScreen(opts: { messages: Message[]; inbox: InboxItem[]; resume: ReturnType<typeof vi.fn> }) {
    window.history.pushState({}, "", "/session/s");
    const client = {
      subscribe: () => () => {},
      session: {
        list: async () => ({ data: [info("s", 1)] }),
        get: async () => info("s", 1),
        resume: opts.resume,
        prompt: async () => ({}),
        interrupt: async () => ({}),
      },
      message: { list: async () => ({ data: opts.messages.map((message) => ({ message, parts: [] })) }) },
      permission: { list: async () => ({ data: [] }) },
      inbox: { list: async () => ({ data: opts.inbox }) },
      agent: { list: async () => ({ data: [] }) },
      model: { list: async () => ({ data: [] }), default: async () => ({ provider_id: "f", model_id: "m", name: "M", source: "fallback" }) },
      provider: { list: async () => ({ data: [] }) },
    } as unknown as BelluClient;
    return render(() => (
      <AppEventsProvider client={client}>
        <ShellDataProvider>
          <Router>
            <Route path="/session/:id" component={SessionScreen} />
          </Router>
        </ShellDataProvider>
      </AppEventsProvider>
    ));
  }
  const parked: InboxItem = {
    id: "i1", seq: 1, session_id: "s", kind: "prompt", delivery: "queue", status: "pending", text: "next", time_created: 1, time_updated: 1,
  };

  it("shows Resume when the queue is parked and calls session.resume", async () => {
    const resume = vi.fn(async () => ({ inbox_id: "i1", turn_id: "t1" }));
    mountScreen({ messages: [msg("u1", 1, "user")], inbox: [parked], resume });
    const button = await waitFor(() => screen.getByText("Resume"));
    fireEvent.click(button);
    await waitFor(() => expect(resume).toHaveBeenCalledWith("s", {}));
  });

  it("hides Resume when the last turn completed and nothing waits", async () => {
    const done = { ...msg("a1", 2), outcome: "completed" } as Message;
    mountScreen({ messages: [msg("u1", 1, "user"), done], inbox: [], resume: vi.fn() });
    await waitFor(() => expect(document.querySelector("[data-screen=Session]")).toBeTruthy());
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByText("Resume")).toBeNull();
  });

  it("shows the server error when resume fails", async () => {
    const resume = vi.fn(async () => {
      throw new RequestError("validation", "session.resume", 400, errBody("nothing to continue"));
    });
    const stopped = { ...msg("a1", 2), outcome: "aborted" } as Message;
    mountScreen({ messages: [msg("u1", 1, "user"), stopped], inbox: [], resume });
    fireEvent.click(await waitFor(() => screen.getByText("Resume")));
    await waitFor(() => expect(document.querySelector("[data-action-error]")?.textContent).toBe("nothing to continue"));
  });
});
