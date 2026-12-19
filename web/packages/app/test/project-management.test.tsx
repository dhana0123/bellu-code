import { createMemoryHistory, MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ThemeProvider } from "@bellucode/ui";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { EditProjectDialog } from "../src/projects/edit-dialog";
import { MissingNotice } from "../src/projects/missing-notice";
import { CLOSE_CURRENT_REASON, ProjectMenu } from "../src/projects/project-menu";
import { PROJECTS_SEEN_KEY, PROJECTS_SELECTION_KEY, HOME_PROJECT_KEY } from "../src/shell/logic/storage";
import type { ProjectEntry } from "../src/shell/logic/projects";
import { Shell } from "../src/shell/shell";
import { ShellDataProvider } from "../src/shell/shell-data";
import { ProjectsPage } from "../src/settings/projects";
import { SETTINGS_PAGES } from "../src/settings/shell";

window.scrollTo = () => {}; // jsdom does not implement it; the Dialog scroll lock calls it
afterEach(() => {
  cleanup();
  localStorage.clear();
});

const proj = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
  id,
  name,
  root: `/work/${id}`,
  color: "",
  current: false,
  git: false,
  last_used: 0,
  time_created: 1,
  ...extra,
});
const entry = (extra: Partial<ProjectEntry> = {}): ProjectEntry =>
  ({ key: "prj_a", name: "Alpha", root: "/work/prj_a", color: "", hue: "blue", current: false, git: false, missing: false, sessionCount: 0, ...extra }) as unknown as ProjectEntry;

// A closed Dialog stays mounted while its exit animation runs, which never ends in jsdom.
const isClosed = (selector: string) => {
  const el = document.querySelector(selector);
  return el === null || el.hasAttribute("data-closed");
};
const enter = (el: Element) => fireEvent.keyDown(el, { key: "Enter" });
async function pick(project: string, item: string) {
  const trigger = document.querySelector(`[data-project-menu="${project}"]`) as HTMLElement;
  fireEvent.keyDown(trigger, { key: "Enter" });
  const target = await waitFor(() => {
    const el = document.querySelector(`[data-menu="${item}"]`);
    if (!el) throw new Error("menu closed");
    return el;
  });
  return target;
}

function mountShell(opts: { projects?: object[]; sessions?: object[]; path?: string; client?: Record<string, unknown> } = {}) {
  const projects = opts.projects ?? [proj("prj_1", "Alpha", { current: true }), proj("prj_2", "Beta")];
  const sessions = opts.sessions ?? [{ id: "s1", project_id: "prj_2", title: "Beta chat", time_updated: 5 }];
  const del = vi.fn(async () => undefined);
  const client = {
    subscribe: vi.fn(() => () => {}),
    session: { list: async () => ({ data: sessions }) },
    project: { list: async () => ({ data: projects }), delete: del, update: vi.fn(async (id: string, b: object) => ({ ...projects.find((p) => (p as { id: string }).id === id), ...b })), ...(opts.client ?? {}) },
  } as unknown as BelluClient;
  const history = createMemoryHistory();
  history.set({ value: opts.path ?? "/" });
  const focus = vi.fn();
  window.addEventListener("bellu:focus-search", focus);
  render(() => (
    <ThemeProvider>
      <AppEventsProvider client={client}>
        <MemoryRouter root={Shell} history={history}>
          <Route path="/" component={() => <p>home</p>} />
          <Route path="/session/:id" component={() => <p>session</p>} />
          <Route path="/other" component={() => <p>other</p>} />
        </MemoryRouter>
      </AppEventsProvider>
    </ThemeProvider>
  ));
  return { client, del, history, focus };
}

describe("ProjectMenu", () => {
  const renderMenu = (project: ProjectEntry) => {
    const calls = { newSession: vi.fn(), edit: vi.fn(), clear: vi.fn(), close: vi.fn() };
    render(() => (
      <ThemeProvider>
        <ProjectMenu project={project} onNewSession={calls.newSession} onEdit={calls.edit} onClearNotifications={calls.clear} onClose={calls.close} />
      </ThemeProvider>
    ));
    return calls;
  };
  const open = async () => {
    fireEvent.keyDown(document.querySelector("[data-project-menu]")!, { key: "Enter" });
    await waitFor(() => expect(document.querySelector('[data-menu="edit"]')).toBeTruthy());
  };

  it("offers the four actions and calls the matching handler", async () => {
    const calls = renderMenu(entry());
    await open();
    expect([...document.querySelectorAll("[data-menu]")].map((e) => e.textContent)).toEqual(["New session", "Edit project", "Clear notifications", "Close project"]);
    enter(document.querySelector('[data-menu="new-session"]')!);
    expect(calls.newSession).toHaveBeenCalledTimes(1);
    await open();
    enter(document.querySelector('[data-menu="edit"]')!);
    expect(calls.edit).toHaveBeenCalledTimes(1);
    await open();
    enter(document.querySelector('[data-menu="clear"]')!);
    expect(calls.clear).toHaveBeenCalledTimes(1);
    await open();
    enter(document.querySelector('[data-menu="close"]')!);
    expect(calls.close).toHaveBeenCalledTimes(1);
  });

  it("disables Close for the current project and says why", async () => {
    const calls = renderMenu(entry({ current: true }));
    await open();
    const close = document.querySelector('[data-menu="close"]')!;
    expect(close.hasAttribute("data-disabled")).toBe(true);
    expect(close.textContent).toContain(CLOSE_CURRENT_REASON);
    enter(close);
    expect(calls.close).not.toHaveBeenCalled();
  });
});

describe("sidebar wiring", () => {
  it("shows the unread dot and clears it with Clear notifications", async () => {
    localStorage.setItem(PROJECTS_SEEN_KEY, JSON.stringify({ prj_1: 10, prj_2: 1 }));
    mountShell();
    await screen.findByText("Beta chat");
    const section = () => document.querySelector('section[data-project="prj_2"]')!;
    expect(section().querySelector('[data-slot="unread"]')).toBeTruthy();
    expect(document.querySelector('section[data-project="prj_1"] [data-slot="unread"]')).toBeNull();
    enter(await pick("prj_2", "clear"));
    await waitFor(() => expect(section().querySelector('[data-slot="unread"]')).toBeNull());
    expect(JSON.parse(localStorage.getItem(PROJECTS_SEEN_KEY)!).prj_2).toBeGreaterThan(5);
  });

  it("New session writes the selection, remembers the project and focuses the prompt on Home", async () => {
    const { focus, history } = mountShell({ path: "/other" });
    await screen.findByText("Beta");
    enter(await pick("prj_2", "new-session"));
    await waitFor(() => expect(focus).toHaveBeenCalled());
    expect(JSON.parse(localStorage.getItem(PROJECTS_SELECTION_KEY)!)).toEqual({ location: "local", projectId: "prj_2", target: { kind: "local-repo" } });
    expect(localStorage.getItem(HOME_PROJECT_KEY)).toBe("prj_2");
    expect(history.get()).toBe("/");
  });

  it("disables Close project for the current project", async () => {
    mountShell();
    await screen.findByText("Beta chat");
    const close = await pick("prj_1", "close");
    expect(close.hasAttribute("data-disabled")).toBe(true);
    expect(close.textContent).toContain(CLOSE_CURRENT_REASON);
  });

  it("confirms before closing, keeps files and sessions, and leaves the open session for Home", async () => {
    localStorage.setItem(PROJECTS_SELECTION_KEY, JSON.stringify({ location: "local", projectId: "prj_2", target: { kind: "local-repo" } }));
    localStorage.setItem(HOME_PROJECT_KEY, "prj_2");
    const { del, history } = mountShell({ path: "/session/s1" });
    await screen.findByText("Beta chat");
    enter(await pick("prj_2", "close"));
    const dialog = await waitFor(() => {
      const el = document.querySelector('[data-slot="close-project-dialog"]');
      if (!el) throw new Error("no dialog");
      return el;
    });
    expect(dialog.textContent).toContain("Close Beta?");
    expect(dialog.textContent).toContain("Its folder and its sessions are kept");
    expect(del).not.toHaveBeenCalled();
    fireEvent.click(dialog.querySelector('[data-action="confirm-close"]')!);
    await waitFor(() => expect(del).toHaveBeenCalledWith("prj_2"));
    await waitFor(() => expect(history.get()).toBe("/"));
    expect(JSON.parse(localStorage.getItem(PROJECTS_SELECTION_KEY)!).projectId).toBe("prj_1");
    expect(localStorage.getItem(HOME_PROJECT_KEY)).toBe("prj_1");
    await waitFor(() => expect(document.querySelector('section[data-project="prj_2"]')).toBeNull());
  });

  it("Cancel in the close dialog closes nothing", async () => {
    const { del } = mountShell();
    await screen.findByText("Beta chat");
    enter(await pick("prj_2", "close"));
    const dialog = await waitFor(() => document.querySelector('[data-slot="close-project-dialog"]')!);
    fireEvent.click([...dialog.querySelectorAll("button")].find((b) => b.textContent === "Cancel")!);
    await waitFor(() => expect(isClosed('[data-slot="close-project-dialog"]')).toBe(true));
    expect(del).not.toHaveBeenCalled();
  });

  it("Edit project from the menu opens the dialog and saves only the changed name", async () => {
    const { client } = mountShell();
    await screen.findByText("Beta chat");
    enter(await pick("prj_2", "edit"));
    const dialog = await waitFor(() => document.querySelector('[data-slot="edit-project-dialog"]')!);
    const name = dialog.querySelector('[data-field="name"]') as HTMLInputElement;
    fireEvent.input(name, { target: { value: "  Gamma " } });
    fireEvent.submit(dialog.querySelector("form")!);
    await waitFor(() => expect(client.project.update).toHaveBeenCalledWith("prj_2", { name: "Gamma" }));
  });
});

describe("EditProjectDialog", () => {
  const renderEdit = (update: (id: string, body: object) => Promise<unknown>, project = entry({ color: "" })) => {
    const onClose = vi.fn();
    render(() => (
      <ThemeProvider>
        <EditProjectDialog project={project} store={{ update } as never} onClose={onClose} />
      </ThemeProvider>
    ));
    return onClose;
  };

  it("shows the root read-only, disables Save until something changes and offers Automatic plus nine colours", () => {
    renderEdit(vi.fn());
    expect(document.querySelector('[data-slot="project-root"]')?.textContent).toBe("/work/prj_a");
    expect(document.querySelectorAll("[data-color]").length).toBe(10);
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("sends only the colour when only the colour changed", async () => {
    const update = vi.fn(async () => ({}));
    const onClose = renderEdit(update);
    fireEvent.click(document.querySelector('[data-color="teal"], [data-color]:not([data-color=""])')!);
    const hue = document.querySelector('[data-color][aria-checked="true"]')!.getAttribute("data-color");
    fireEvent.submit(document.querySelector("form")!);
    await waitFor(() => expect(update).toHaveBeenCalledWith("prj_a", { color: hue }));
    expect(onClose).toHaveBeenCalled();
  });

  it("sends only the name, trimmed, when only the name changed, and can return to Automatic", async () => {
    const update = vi.fn(async () => ({}));
    renderEdit(update, entry({ color: "blue" }));
    fireEvent.input(document.querySelector('[data-field="name"]')!, { target: { value: " Renamed " } });
    fireEvent.click(document.querySelector('[data-color=""]')!);
    fireEvent.submit(document.querySelector("form")!);
    await waitFor(() => expect(update).toHaveBeenCalledWith("prj_a", { name: "Renamed", color: "" }));
  });

  it("does not save an empty name", () => {
    const update = vi.fn();
    renderEdit(update);
    fireEvent.input(document.querySelector('[data-field="name"]')!, { target: { value: "   " } });
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.submit(document.querySelector("form")!);
    expect(update).not.toHaveBeenCalled();
  });

  it("keeps the dialog open and shows the error when saving fails", async () => {
    const onClose = renderEdit(vi.fn().mockRejectedValue(new Error("name taken")));
    fireEvent.input(document.querySelector('[data-field="name"]')!, { target: { value: "Other" } });
    fireEvent.submit(document.querySelector("form")!);
    await waitFor(() => expect(document.querySelector('[data-slot="edit-error"]')?.textContent).toContain("name taken"));
    expect(onClose).not.toHaveBeenCalled();
  });
});

describe("MissingNotice", () => {
  const renderNotice = (store: { update: ReturnType<typeof vi.fn>; close: ReturnType<typeof vi.fn> }, dirs?: ReturnType<typeof vi.fn>) => {
    const client = {
      subscribe: vi.fn(() => () => {}),
      fs: { dirs: dirs ?? vi.fn(async (a?: { path?: string }) => ({ path: a?.path ?? "/home/u", parent: "/", entries: [], truncated: false })) },
    } as unknown as BelluClient;
    render(() => (
      <ThemeProvider>
        <AppEventsProvider client={client}>
          <MissingNotice project={{ key: "prj_a", name: "Alpha", root: "/gone/alpha" }} store={store as never} />
        </AppEventsProvider>
      </ThemeProvider>
    ));
  };

  it("shows the missing root as text", () => {
    renderNotice({ update: vi.fn(), close: vi.fn() });
    expect(screen.getByText("Folder missing")).toBeTruthy();
    expect(screen.getByText("/gone/alpha")).toBeTruthy();
  });

  it("Remove closes the project", async () => {
    const store = { update: vi.fn(), close: vi.fn(async () => undefined) };
    renderNotice(store);
    fireEvent.click(document.querySelector('[data-action="remove"]')!);
    await waitFor(() => expect(store.close).toHaveBeenCalledWith("prj_a"));
  });

  it("Remove shows the error when closing fails", async () => {
    renderNotice({ update: vi.fn(), close: vi.fn().mockRejectedValue(new Error("nope")) });
    fireEvent.click(document.querySelector('[data-action="remove"]')!);
    await waitFor(() => expect(document.querySelector('[data-slot="missing-error"]')?.textContent).toContain("nope"));
  });

  it("Locate lists folders, then saves the chosen folder as the root", async () => {
    const store = { update: vi.fn(async () => ({})), close: vi.fn() };
    renderNotice(store);
    fireEvent.click(document.querySelector('[data-action="locate"]')!);
    const confirm = await waitFor(() => document.querySelector('[data-action="confirm-locate"]') as HTMLButtonElement);
    await waitFor(() => expect(confirm.disabled).toBe(false));
    fireEvent.click(confirm);
    await waitFor(() => expect(store.update).toHaveBeenCalledWith("prj_a", { root: "/gone/alpha" }));
    await waitFor(() => expect(isClosed('[data-slot="locate-dialog"]')).toBe(true));
  });
});

describe("Settings projects page", () => {
  function mountPage(projects: object[], sessions: object[] = []) {
    const update = vi.fn(async (id: string, b: object) => ({ ...projects.find((p) => (p as { id: string }).id === id), ...b }));
    const client = {
      subscribe: vi.fn(() => () => {}),
      session: { list: async () => ({ data: sessions }) },
      project: { list: async () => ({ data: projects }), update, delete: vi.fn(async () => undefined) },
      fs: { dirs: async (a?: { path?: string }) => ({ path: a?.path ?? "/home/u", parent: "/", entries: [], truncated: false }) },
    } as unknown as BelluClient;
    const history = createMemoryHistory();
    history.set({ value: "/" });
    render(() => (
      <ThemeProvider>
        <AppEventsProvider client={client}>
          <MemoryRouter
            history={history}
            root={(p) => (
              <ShellDataProvider>
                <ProjectsPage />
                {p.children}
              </ShellDataProvider>
            )}
          >
            <Route path="/" component={() => null} />
          </MemoryRouter>
        </AppEventsProvider>
      </ThemeProvider>
    ));
    return { update };
  }
  const rows = () => [...document.querySelectorAll('[data-slot="projects-list"] [data-project]')].map((e) => e.getAttribute("data-project"));

  it("lists projects with name, root and session count, and filters by name or root", async () => {
    mountPage(
      [proj("prj_1", "Alpha", { current: true, git: true }), proj("prj_2", "Beta", { root: "/srv/web" })],
      [{ id: "s1", project_id: "prj_1", title: "t", time_updated: 1 }],
    );
    await waitFor(() => expect(rows()).toEqual(["prj_1", "prj_2"]));
    expect(screen.getByText("1 session")).toBeTruthy();
    expect(screen.getByText("0 sessions")).toBeTruthy();
    expect(document.querySelectorAll('[data-slot="git-tag"]').length).toBe(1);
    const search = screen.getByLabelText("Search projects");
    fireEvent.input(search, { target: { value: "SRV" } });
    expect(rows()).toEqual(["prj_2"]);
    fireEvent.input(search, { target: { value: "alp" } });
    expect(rows()).toEqual(["prj_1"]);
  });

  it("shows an empty state when nothing matches", async () => {
    mountPage([proj("prj_1", "Alpha", { current: true })]);
    await waitFor(() => expect(rows()).toEqual(["prj_1"]));
    fireEvent.input(screen.getByLabelText("Search projects"), { target: { value: "zzz" } });
    expect(document.querySelector('[data-slot="projects-empty"]')?.textContent).toBe("No projects match");
  });

  it("opens the detail of the selected project, saves only the changed field and blocks Close for the current one", async () => {
    const { update } = mountPage([proj("prj_1", "Alpha", { current: true }), proj("prj_2", "Beta")]);
    await waitFor(() => expect(rows().length).toBe(2));
    expect(document.querySelector('[data-slot="project-detail"]')).toBeNull();
    fireEvent.click(document.querySelector('[data-slot="projects-list"] [data-project="prj_1"]')!);
    const detail = await waitFor(() => document.querySelector('[data-slot="project-detail"]')!);
    expect(detail.getAttribute("data-project")).toBe("prj_1");
    expect(detail.querySelector('[data-slot="project-root"]')?.textContent).toBe("/work/prj_1");
    expect((detail.querySelector('[data-action="close-project"]') as HTMLButtonElement).disabled).toBe(true);
    expect(detail.querySelector('[data-slot="close-reason"]')).toBeTruthy();
    fireEvent.input(detail.querySelector('[data-field="name"]')!, { target: { value: "Alpha 2" } });
    fireEvent.submit(detail.querySelector("form")!);
    await waitFor(() => expect(update).toHaveBeenCalledWith("prj_1", { name: "Alpha 2" }));
    fireEvent.click(document.querySelector('[data-slot="projects-list"] [data-project="prj_2"]')!);
    await waitFor(() => expect(document.querySelector('[data-slot="project-detail"]')?.getAttribute("data-project")).toBe("prj_2"));
    expect((document.querySelector('[data-action="close-project"]') as HTMLButtonElement).disabled).toBe(false);
  });

  it("marks a missing project and offers Locate and Remove in its detail", async () => {
    mountPage([proj("prj_1", "Alpha", { current: true }), proj("prj_3", "Lost", { missing: true })]);
    await waitFor(() => expect(rows().length).toBe(2));
    expect(document.querySelectorAll('[data-slot="missing-badge"]').length).toBe(1);
    fireEvent.click(document.querySelector('[data-slot="projects-list"] [data-project="prj_3"]')!);
    await waitFor(() => expect(document.querySelector('[data-slot="project-detail"] [data-slot="missing-notice"]')).toBeTruthy());
    expect(document.querySelector('[data-action="locate"]')).toBeTruthy();
    expect(document.querySelector('[data-action="remove"]')).toBeTruthy();
  });

  it("is registered in SETTINGS_PAGES", () => {
    expect(SETTINGS_PAGES.some((p) => p.id === "projects")).toBe(true);
  });
});

describe("source rules for the project files", () => {
  const app = resolve(__dirname, "../src");
  const files = [
    ...readdirSync(join(app, "projects")).filter((f) => /\.tsx?$/.test(f) && !/\.test\./.test(f)).map((f) => join(app, "projects", f)),
    join(app, "settings/projects.tsx"),
  ];
  it("uses no inline style and no hex colour", () => {
    expect(files.length).toBeGreaterThan(6);
    for (const f of files) {
      const text = readFileSync(f, "utf8");
      expect(text, f).not.toMatch(/\bstyle=/);
      expect(text, f).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
    }
  });
});
