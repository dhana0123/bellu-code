import type { Event, Message, SessionDiff } from "@bellucode/client";
import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { ChangedFilesRow } from "./changed-files-row";
import { DEFAULT_SETTINGS, updateTimelineSettings } from "./logic/timeline-settings";
import { Timeline } from "./timeline";

const DIFF = (): SessionDiff => ({
  mode: "git",
  files: [
    { path: "src/a.go", status: "modified", additions: 3, deletions: 1, patch: "@@ -1 +1 @@\n-old\n+new\n" },
    { path: "img/logo.png", status: "added", additions: 0, deletions: 0, binary: true },
    { path: "src/mode.sh", status: "modified", additions: 0, deletions: 0 },
  ],
});

type Diff = (id: string, q: { message_id?: string; patch?: boolean }) => Promise<SessionDiff>;
function harness(diff: Diff) {
  let emit: (e: Event) => void = () => undefined;
  const spy = vi.fn(diff);
  const client = {
    subscribe: (h: { onEvent: (e: Event) => void }) => {
      emit = h.onEvent;
      return () => undefined;
    },
    session: { diff: spy },
  } as unknown as BelluClient;
  return { client, diff: spy, emit: (e: Event) => emit(e) };
}
const diffEvent = (session_id: string, message_id: string) => ({ type: "session.diff", data: { session_id, message_id } }) as unknown as Event;
const flush = () => new Promise((r) => setTimeout(r, 0));
const q = <T extends Element = HTMLElement>(sel: string) => document.querySelector<T>(sel);

afterEach(() => {
  cleanup();
  updateTimelineSettings(() => ({ ...DEFAULT_SETTINGS, detail: JSON.parse(JSON.stringify(DEFAULT_SETTINGS.detail)) }));
});

describe("ChangedFilesRow", () => {
  const mount = (h: ReturnType<typeof harness>, ids?: string[]) =>
    render(() => (
      <AppEventsProvider client={h.client}>
        <ChangedFilesRow sessionId="s" userMessageId="u1" turnMessageIds={ids} />
      </AppEventsProvider>
    ));

  it("loads the turn-scoped diff with patches and lists each file with header totals (Req 12.2)", async () => {
    const h = harness(async () => DIFF());
    mount(h);
    await waitFor(() => expect(q("[data-changed-files]")).toBeTruthy());
    expect(h.diff).toHaveBeenCalledWith("s", { message_id: "u1", patch: true });
    const row = q("[data-changed-files]")!;
    expect(row.getAttribute("data-state")).toBe("ready");
    expect(row.textContent).toContain("3 files changed");
    expect(row.textContent).toContain("+3");
    expect(row.textContent).toContain("−1");
    const a = q('[data-changed-file="src/a.go"]')!;
    expect(a.querySelector("[data-changed-file-status]")!.getAttribute("data-changed-file-status")).toBe("modified");
    expect(a.querySelector("[data-changed-file-path]")!.textContent).toBe("src/a.go");
    expect(a.querySelector("[data-changed-file-added]")!.textContent).toBe("+3");
    expect(a.querySelector("[data-changed-file-removed]")!.textContent).toBe("−1");
  });

  it("uses the singular for one file", async () => {
    const h = harness(async () => ({ mode: "git", files: [DIFF().files![0]!] }));
    mount(h);
    await waitFor(() => expect(q("[data-changed-files]")).toBeTruthy());
    expect(q("[data-changed-files]")!.textContent).toContain("1 file changed");
  });

  it("renders nothing while loading, for zero files, and when tracking is disabled (Req 12.4)", async () => {
    let resolve: (d: SessionDiff) => void = () => undefined;
    const pending = harness(() => new Promise<SessionDiff>((r) => (resolve = r)));
    const { unmount } = mount(pending);
    await flush();
    expect(q("[data-changed-files]")).toBeNull();
    resolve({ mode: "git", files: [] });
    await flush();
    expect(q("[data-changed-files]")).toBeNull();
    unmount();

    const disabled = harness(async () => ({ mode: "disabled", files: DIFF().files }));
    mount(disabled);
    await waitFor(() => expect(disabled.diff).toHaveBeenCalled());
    await flush();
    expect(q("[data-changed-files]")).toBeNull();
  });

  it("toggles a file's diff, and shows Binary file / No text changes without a patch (Req 12.6)", async () => {
    const h = harness(async () => DIFF());
    mount(h);
    await waitFor(() => expect(q("[data-changed-files]")).toBeTruthy());
    const button = (path: string) => q(`[data-changed-file="${path}"]`)!.querySelector("button")!;
    fireEvent.click(button("src/a.go"));
    expect(button("src/a.go").getAttribute("aria-expanded")).toBe("true");
    const a = q('[data-changed-file="src/a.go"]')!;
    expect(a.textContent).toContain("new");
    expect(a.querySelector("[data-changed-file-empty]")).toBeNull();
    fireEvent.click(button("src/a.go"));
    expect(button("src/a.go").getAttribute("aria-expanded")).toBe("false");
    expect(a.textContent).not.toContain("new");

    fireEvent.click(button("img/logo.png"));
    expect(q('[data-changed-file="img/logo.png"] [data-changed-file-empty]')!.textContent).toBe("Binary file");
    fireEvent.click(button("src/mode.sh"));
    expect(q('[data-changed-file="src/mode.sh"] [data-changed-file-empty]')!.textContent).toBe("No text changes");
    // Only one file is open at a time.
    expect(q('[data-changed-file="img/logo.png"] [data-changed-file-empty]')).toBeNull();
  });

  it("reloads on session.diff for a message of the turn only", async () => {
    const h = harness(async () => DIFF());
    mount(h, ["u1", "a1", "a2"]);
    await waitFor(() => expect(h.diff).toHaveBeenCalledTimes(1));
    h.emit(diffEvent("s", "other"));
    h.emit(diffEvent("other-session", "a1"));
    await flush();
    expect(h.diff).toHaveBeenCalledTimes(1);
    h.emit(diffEvent("s", "a2"));
    await waitFor(() => expect(h.diff).toHaveBeenCalledTimes(2));
    h.emit(diffEvent("s", "u1"));
    await waitFor(() => expect(h.diff).toHaveBeenCalledTimes(3));
  });

  it("shows the failure with Retry, and Retry reloads (Req 12.7)", async () => {
    let fail = true;
    const h = harness(async () => {
      if (fail) throw new Error("disk on fire");
      return DIFF();
    });
    mount(h);
    await waitFor(() => expect(q("[data-changed-files-error]")).toBeTruthy());
    expect(q("[data-changed-files]")!.getAttribute("data-state")).toBe("error");
    expect(q("[data-changed-files-error]")!.textContent).toContain("Could not load changed files:");
    expect(q("[data-changed-files-error]")!.textContent).toContain("disk on fire");
    fail = false;
    fireEvent.click(q("[data-changed-files-retry]")!);
    await waitFor(() => expect(q("[data-changed-files]")?.getAttribute("data-state")).toBe("ready"));
    expect(q("[data-changed-files-error]")).toBeNull();
    expect(h.diff).toHaveBeenCalledTimes(2);
  });
});

describe("Timeline changed-files rows", () => {
  const m = (id: string, seq: number, role: string, turn_id: string, completed = true): Message =>
    ({ id, role, seq, session_id: "s", time_created: 1, turn_id, ...(completed ? { time_completed: 2 } : {}) }) as Message;
  const on = (v = true) => updateTimelineSettings((s) => ({ ...s, showTurnDiffs: v }));
  const mount = (h: ReturnType<typeof harness>, messages: () => Message[], busy?: () => boolean) =>
    render(() => (
      <AppEventsProvider client={h.client}>
        <Timeline messages={messages()} parts={{}} busy={busy?.()} />
      </AppEventsProvider>
    ));
  const rows = () => [...document.querySelectorAll("[data-changed-files]")];

  it("shows nothing while showTurnDiffs is off, and adds/removes rows when it changes (Req 12.5)", async () => {
    const h = harness(async () => DIFF());
    mount(h, () => [m("u1", 1, "user", "t1"), m("a1", 2, "assistant", "t1")]);
    await flush();
    expect(rows()).toHaveLength(0);
    expect(h.diff).not.toHaveBeenCalled();
    on();
    await waitFor(() => expect(rows()).toHaveLength(1));
    on(false);
    await flush();
    expect(rows()).toHaveLength(0);
  });

  it("places the row after the completed turn and before the next user message (Req 12.2)", async () => {
    on();
    const h = harness(async () => DIFF());
    mount(h, () => [m("u1", 1, "user", "t1"), m("a1", 2, "assistant", "t1"), m("u2", 3, "user", "t2"), m("a2", 4, "assistant", "t2")]);
    await waitFor(() => expect(rows()).toHaveLength(2));
    expect(h.diff).toHaveBeenCalledWith("s", { message_id: "u1", patch: true });
    expect(h.diff).toHaveBeenCalledWith("s", { message_id: "u2", patch: true });
    // Turns: u1, [a1], u2, [a2]. The first row closes the a1 turn, as its last child, before u2's turn.
    const turns = [...document.querySelectorAll("[data-turn]")];
    expect(turns).toHaveLength(4);
    expect(turns[1]!.lastElementChild).toBe(rows()[0]!);
    expect(turns[3]!.lastElementChild).toBe(rows()[1]!);
  });

  it("gives the running turn no row while busy, and an incomplete turn none (Req 12.4)", async () => {
    on();
    const h = harness(async () => DIFF());
    const { unmount } = mount(h, () => [m("u1", 1, "user", "t1"), m("a1", 2, "assistant", "t1"), m("u2", 3, "user", "t2"), m("a2", 4, "assistant", "t2")], () => true);
    await waitFor(() => expect(rows()).toHaveLength(1));
    expect(h.diff).toHaveBeenCalledTimes(1);
    expect(h.diff).toHaveBeenCalledWith("s", { message_id: "u1", patch: true });
    unmount();

    const h2 = harness(async () => DIFF());
    mount(h2, () => [m("u1", 1, "user", "t1"), m("a1", 2, "assistant", "t1", false)]);
    await flush();
    expect(rows()).toHaveLength(0);
    expect(h2.diff).not.toHaveBeenCalled();
  });

  it("renders one row for a turn split by a steer, after its last part, reloading for any of its messages", async () => {
    on();
    const h = harness(async () => DIFF());
    mount(h, () => [m("u1", 1, "user", "t1"), m("a1", 2, "assistant", "t1"), m("u2", 3, "user", "t1"), m("a2", 4, "assistant", "t1")]);
    await waitFor(() => expect(rows()).toHaveLength(1));
    expect(h.diff).toHaveBeenCalledTimes(1);
    expect(h.diff).toHaveBeenCalledWith("s", { message_id: "u1", patch: true });
    const turns = [...document.querySelectorAll("[data-turn]")];
    expect(turns[turns.length - 1]!.contains(rows()[0]!)).toBe(true);
    h.emit(diffEvent("s", "a1"));
    await waitFor(() => expect(h.diff).toHaveBeenCalledTimes(2));
  });
});
