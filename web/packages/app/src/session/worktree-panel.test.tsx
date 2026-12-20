import type { SessionInfo } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { branchFromTitle, branchProblem, worktreeOf } from "./logic/worktree";
import { WorktreePanel } from "./worktree-panel";

afterEach(cleanup);

const session = (directory?: string): SessionInfo =>
  ({ id: "s1", title: "Fix login loop", ...(directory ? { directory } : {}) }) as unknown as SessionInfo;

function mount(client: Record<string, unknown>, s: SessionInfo, busy = false) {
  const full = { subscribe: () => () => {}, ...client } as unknown as BelluClient;
  return render(() => (
    <AppEventsProvider client={full}>
      <WorktreePanel session={s} busy={busy} />
    </AppEventsProvider>
  ));
}

describe("worktree helpers", () => {
  it("finds the session's worktree and suggests branches", () => {
    const list = [{ directory: "/wt/a", branch: "a" }];
    expect(worktreeOf(list, "/wt/a")?.branch).toBe("a");
    expect(worktreeOf(list, undefined)).toBeUndefined();
    expect(branchFromTitle("Fix the login loop!")).toBe("bellu/fix-the-login-loop");
    expect(branchFromTitle("")).toBe("bellu/work");
    expect(branchProblem("ok/name")).toBeNull();
    expect(branchProblem("a b")).not.toBeNull();
    expect(branchProblem("a..b")).not.toBeNull();
  });
});

describe("WorktreePanel", () => {
  it("creates a worktree for the session", async () => {
    const create = vi.fn(async () => ({ directory: "/wt/x", branch: "bellu/fix-login-loop" }));
    mount({ worktree: { list: async () => ({ data: [] }), create } }, session());
    fireEvent.click(await screen.findByText("New worktree"));
    const input = screen.getByLabelText("Branch name") as HTMLInputElement;
    expect(input.value).toBe("bellu/fix-login-loop");
    fireEvent.click(screen.getByText("Create"));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ branch: "bellu/fix-login-loop", session_id: "s1" }));
  });

  it("shows the branch and merges, discards or goes back", async () => {
    const finish = vi.fn(async () => undefined);
    const directory = vi.fn(async () => ({}));
    mount(
      { worktree: { list: async () => ({ data: [{ directory: "/wt/fix", branch: "fix" }] }), finish }, session: { directory } },
      session("/wt/fix"),
    );
    await waitFor(() => expect(document.querySelector("[data-worktree-branch]")?.textContent).toBe("fix"));
    fireEvent.click(screen.getByText("Merge"));
    await waitFor(() => expect(finish).toHaveBeenCalledWith({ directory: "/wt/fix", merge: true }));
    await waitFor(() => expect((screen.getByText("Discard") as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByText("Discard"));
    fireEvent.click(await screen.findByText("Keep"));
    expect(finish).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByText("Discard"));
    const confirm = screen.getAllByText("Discard").at(-1)!;
    fireEvent.click(confirm);
    await waitFor(() => expect(finish).toHaveBeenLastCalledWith({ directory: "/wt/fix" }));
    await waitFor(() => expect((screen.getByText("Back to project") as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByText("Back to project"));
    await waitFor(() => expect(directory).toHaveBeenCalledWith("s1", { directory: "" }));
  });

  it("works on the session's own project", async () => {
    const list = vi.fn(async () => ({ data: [{ directory: "/wt/fix", branch: "fix" }] }));
    const finish = vi.fn(async () => undefined);
    const s = { ...session("/wt/fix"), project_id: "prj_other" } as SessionInfo;
    mount({ worktree: { list, finish } }, s);
    await waitFor(() => expect(list).toHaveBeenCalledWith({ project: "prj_other" }));
    await waitFor(() => expect(document.querySelector("[data-worktree-strip]")).not.toBeNull());
    fireEvent.click(screen.getByText("Discard"));
    fireEvent.click(screen.getAllByText("Discard").at(-1)!);
    await waitFor(() => expect(finish).toHaveBeenCalledWith({ directory: "/wt/fix", project_id: "prj_other" }));
  });

  it("does not offer merge or discard for a folder that is not a worktree", async () => {
    mount({ worktree: { list: async () => ({ data: [{ directory: "/wt/fix", branch: "fix" }] }) } }, session("/home/u/project"));
    expect(await screen.findByText("New worktree")).toBeTruthy();
    expect(document.querySelector("[data-worktree-strip]")).toBeNull();
  });

  it("is hidden when the project has no worktrees", async () => {
    const list = vi.fn(async () => {
      throw new Error("not a git repository");
    });
    mount({ worktree: { list } }, session());
    await waitFor(() => expect(list).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByText("New worktree")).toBeNull());
  });

  it("shows server errors", async () => {
    const create = vi.fn(async () => {
      throw new Error("the branch is already checked out");
    });
    mount({ worktree: { list: async () => ({ data: [] }), create } }, session());
    fireEvent.click(await screen.findByText("New worktree"));
    fireEvent.click(screen.getByText("Create"));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("already checked out"));
  });
});
