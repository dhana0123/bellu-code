import { RequestError, type ProjectInfo } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../../events/provider";
import type { ProjectEntry } from "../../shell/logic/projects";
import { localSelection, type Selection } from "../logic/selection";
import { LocationPicker } from "./location-picker";

window.scrollTo = (() => {}) as typeof window.scrollTo; // jsdom does not implement it; the Dialog scroll lock calls it

afterEach(cleanup);

const entry = (key: string, over: Partial<ProjectEntry> = {}): ProjectEntry => ({
  key, name: key.toUpperCase(), hue: "blue", lastActivity: 1, root: `/work/${key}`, color: "", lastUsed: 1,
  current: false, git: false, missing: false, sessionCount: 0, ...over,
});

function mount(opts: {
  projects?: ProjectEntry[];
  used?: string[];
  selection?: Selection;
  add?: (path: string) => Promise<ProjectInfo>;
  worktreeList?: () => Promise<unknown>;
} = {}) {
  const onSelect = vi.fn();
  const add = vi.fn(opts.add ?? (async (path: string) => ({ id: "prj_new", name: "new", root: path }) as ProjectInfo));
  const list = vi.fn(opts.worktreeList ?? (async () => ({ data: [] })));
  const client = {
    subscribe: () => () => {},
    worktree: { list },
    fs: { dirs: async () => ({ path: "/home/u", parent: "/home", dirs: [], truncated: false }) },
  } as unknown as BelluClient;
  const projects = opts.projects ?? [entry("a", { current: true }), entry("b"), entry("c")];
  render(() => (
    <AppEventsProvider client={client}>
      <LocationPicker
        selection={opts.selection ?? localSelection("a")}
        projects={projects}
        used={opts.used ?? ["a", "b"]}
        store={{ add, update: vi.fn(), close: vi.fn() }}
        onSelect={onSelect}
      />
    </AppEventsProvider>
  ));
  return { onSelect, add, list };
}
const open = () => fireEvent.click(document.querySelector("[data-slot='location-chip']")!);
const search = () => screen.findByPlaceholderText("Search projects or enter ~/path…");

describe("LocationPicker", () => {
  it("shows the title, search placeholder and This computer, with no Remote entry", async () => {
    mount();
    open();
    expect(await screen.findByText("Run session in", { selector: "[data-slot='popover-title'], h2, p, div, span" })).toBeTruthy();
    expect(await search()).toBeTruthy();
    expect(screen.getByText("This computer")).toBeTruthy();
    expect(screen.queryByText(/remote/i)).toBeNull();
    expect(screen.getByText("Add project")).toBeTruthy();
    expect(screen.getByText("New project")).toBeTruthy();
  });

  it("lists used projects, collapses Other projects with a count, and expands on click", async () => {
    const { onSelect } = mount();
    open();
    await search();
    expect(document.querySelector("[data-project='a']")).toBeTruthy();
    expect(document.querySelector("[data-project='b']")).toBeTruthy();
    expect(document.querySelector("[data-project='c']")).toBeNull();
    const others = screen.getByText("Other projects");
    expect(others.closest("[role]")?.textContent).toContain("1");
    fireEvent.click(others);
    // The project icon also shows the initial, so pick the row itself.
    const row = await waitFor(() => {
      const el = document.querySelector("[data-project='c'] button, [data-project='c'] [role]");
      if (!el) throw new Error("row c not shown");
      return el as HTMLElement;
    });
    fireEvent.click(row);
    expect(onSelect).toHaveBeenCalledWith(localSelection("c"));
  });

  it("hides the Other projects row when every project is used", async () => {
    mount({ used: ["a", "b", "c"] });
    open();
    await search();
    expect(screen.queryByText("Other projects")).toBeNull();
  });

  it("offers an Add row for a typed path, selects the added project and closes", async () => {
    const { onSelect, add } = mount();
    open();
    fireEvent.input(await search(), { target: { value: " ~/code/x " } });
    fireEvent.click(await screen.findByText("Add ~/code/x"));
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith(localSelection("prj_new")));
    expect(add).toHaveBeenCalledWith("~/code/x");
    await waitFor(() => expect(document.querySelector("[data-slot='location-chip']")?.getAttribute("aria-expanded")).toBe("false"));
  });

  it("shows the error of a failed add and keeps the selection", async () => {
    const body = { error: { code: "not_found", message: "folder does not exist", retryable: false } };
    const { onSelect } = mount({ add: async () => { throw new RequestError("not_found", "project.create", 404, body); } });
    open();
    fireEvent.input(await search(), { target: { value: "/nope" } });
    fireEvent.click(await screen.findByText("Add /nope"));
    await waitFor(() => expect(document.querySelector("[data-slot='picker-error']")?.textContent).toBe("folder does not exist"));
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("opens the Add project dialog on Mod+O", async () => {
    mount();
    open();
    await search();
    const mac = /mac/i.test(navigator.platform);
    fireEvent.keyDown(window, { key: "o", ctrlKey: !mac, metaKey: mac });
    expect(await screen.findByText("Choose a folder to run sessions in.")).toBeTruthy();
  });

  it("opens the New project dialog from its row", async () => {
    mount();
    open();
    await search();
    fireEvent.click(screen.getByText("New project"));
    expect(await screen.findByText("Create a folder and open it as a project.")).toBeTruthy();
  });

  it("moves into the worktree step with the arrow and offers the options", async () => {
    const { onSelect, list } = mount({
      projects: [entry("a", { current: true, git: true }), entry("b")],
      worktreeList: async () => ({ data: [{ branch: "feat", directory: "/work/a-feat" }] }),
    });
    open();
    await search();
    expect(document.querySelectorAll("[data-action='drill']")).toHaveLength(1);
    fireEvent.click(document.querySelector("[data-action='drill']")!);
    expect(await screen.findByText("Local repository")).toBeTruthy();
    expect(screen.getByText("New worktree")).toBeTruthy();
    expect(await screen.findByText("feat")).toBeTruthy();
    expect(list).toHaveBeenCalledWith({ project: "a" });
    fireEvent.click(screen.getByText("feat"));
    expect(onSelect).toHaveBeenCalledWith({ location: "local", projectId: "a", target: { kind: "worktree", directory: "/work/a-feat" } });
  });

  it("goes back from the worktree step to the project list", async () => {
    mount({ projects: [entry("a", { current: true, git: true })] });
    open();
    await search();
    fireEvent.click(document.querySelector("[data-action='drill']")!);
    fireEvent.click(await screen.findByLabelText("Back to projects"));
    expect(await search()).toBeTruthy();
  });

  it("still offers Local repository when worktree.list fails", async () => {
    const body = { error: { code: "conflict", message: "not a git repository", retryable: false } };
    const { onSelect } = mount({
      projects: [entry("a", { current: true, git: true })],
      worktreeList: async () => { throw new RequestError("conflict", "worktree.list", 409, body); },
    });
    open();
    await search();
    fireEvent.click(document.querySelector("[data-action='drill']")!);
    await waitFor(() => expect(document.querySelector("[data-slot='worktree-error']")?.textContent).toBe("not a git repository"));
    fireEvent.click(screen.getByText("Local repository"));
    expect(onSelect).toHaveBeenCalledWith(localSelection("a"));
  });

  it("marks a missing project with a notice and does not select it", async () => {
    const { onSelect } = mount({ projects: [entry("a", { current: true }), entry("b", { missing: true })] });
    open();
    await search();
    expect(screen.getByText("Folder missing")).toBeTruthy();
    fireEvent.click(document.querySelector("[data-project='b'] button, [data-project='b'] [role]")!);
    expect(onSelect).not.toHaveBeenCalled();
  });
});
