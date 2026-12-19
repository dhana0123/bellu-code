import { RequestError, type ProjectInfo } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { AddDialog } from "./add-dialog";
import { NewDialog } from "./new-dialog";

window.scrollTo = (() => {}) as typeof window.scrollTo; // jsdom does not implement it; the Dialog scroll lock calls it

afterEach(cleanup);

const failure = (status: number, message: string) =>
  new RequestError(status === 404 ? "not_found" : "conflict", "op", status, { error: { code: "x", message, retryable: false } });
const proj = { id: "prj_x", name: "x", root: "/home/u/x" } as ProjectInfo;

function clientWith(dirs: () => Promise<unknown>) {
  return { subscribe: () => () => {}, fs: { dirs: vi.fn(dirs) } } as unknown as BelluClient & { fs: { dirs: ReturnType<typeof vi.fn> } };
}
const listing = (over: Record<string, unknown> = {}) => ({
  path: "/home/u", parent: "/home", truncated: false, dirs: [{ name: "repo", path: "/home/u/repo", git: true }], ...over,
});

function mountAdd(client: BelluClient, add: (p: string) => Promise<ProjectInfo>) {
  const onAdded = vi.fn();
  const onOpenChange = vi.fn();
  const store = { add: vi.fn(add) };
  render(() => (
    <AppEventsProvider client={client}>
      <AddDialog open store={store} onOpenChange={onOpenChange} onAdded={onAdded} />
    </AppEventsProvider>
  ));
  return { onAdded, onOpenChange, store };
}
function mountNew(add: (p: string, o?: unknown) => Promise<ProjectInfo>, client = clientWith(async () => listing())) {
  const onAdded = vi.fn();
  const onOpenChange = vi.fn();
  const store = { add: vi.fn(add) };
  render(() => (
    <AppEventsProvider client={client}>
      <NewDialog open store={store} onOpenChange={onOpenChange} onAdded={onAdded} />
    </AppEventsProvider>
  ));
  return { onAdded, onOpenChange, store, client };
}
const selectFolder = () => document.querySelector("[data-slot='select-folder']") as HTMLButtonElement;
const createBtn = () => document.querySelector("[data-slot='create-project']") as HTMLButtonElement;

describe("FolderBrowser in the Add dialog", () => {
  it("lists folders with a git tag and navigates into one, enabling Select folder", async () => {
    const client = clientWith(async () => listing());
    mountAdd(client, async () => proj);
    expect(await screen.findByText("repo")).toBeTruthy();
    expect(document.querySelector("[data-slot='git-tag']")).toBeTruthy();
    expect(client.fs.dirs).toHaveBeenCalledWith(undefined);
    await waitFor(() => expect(selectFolder().disabled).toBe(false));
    fireEvent.click(screen.getByText("repo"));
    await waitFor(() => expect(client.fs.dirs).toHaveBeenCalledWith({ path: "/home/u/repo" }));
  });

  it("shows the truncated notice", async () => {
    mountAdd(clientWith(async () => listing({ truncated: true })), async () => proj);
    expect(await screen.findByText(/Only the first 500 folders are listed/)).toBeTruthy();
  });

  it("shows the error and disables Select folder when the listing fails with 404", async () => {
    mountAdd(clientWith(async () => { throw failure(404, "no such folder"); }), async () => proj);
    await waitFor(() => expect(document.querySelector("[data-slot='folder-error']")?.textContent).toBe("no such folder"));
    expect(selectFolder().disabled).toBe(true);
  });

  it("opens a typed path", async () => {
    const client = clientWith(async () => listing());
    mountAdd(client, async () => proj);
    await screen.findByText("repo");
    fireEvent.input(screen.getByLabelText("Folder path"), { target: { value: "~/other" } });
    fireEvent.click(document.querySelector("[data-slot='go']")!);
    await waitFor(() => expect(client.fs.dirs).toHaveBeenCalledWith({ path: "~/other" }));
  });
});

describe("AddDialog", () => {
  it("adds the listed folder, reports the project and closes", async () => {
    const { store, onAdded, onOpenChange } = mountAdd(clientWith(async () => listing()), async () => proj);
    await waitFor(() => expect(selectFolder().disabled).toBe(false));
    fireEvent.click(selectFolder());
    await waitFor(() => expect(onAdded).toHaveBeenCalledWith(proj));
    expect(store.add).toHaveBeenCalledWith("/home/u");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("keeps the dialog open and shows the message when add fails", async () => {
    const { onAdded, onOpenChange } = mountAdd(clientWith(async () => listing()), async () => { throw failure(404, "folder is gone"); });
    await waitFor(() => expect(selectFolder().disabled).toBe(false));
    fireEvent.click(selectFolder());
    await waitFor(() => expect(document.querySelector("[data-slot='add-error']")?.textContent).toBe("folder is gone"));
    expect(onAdded).not.toHaveBeenCalled();
    expect(onOpenChange).not.toHaveBeenCalled();
  });
});

describe("NewDialog", () => {
  it("disables Create and shows the reason for an invalid name", async () => {
    mountNew(async () => proj);
    expect(createBtn().disabled).toBe(true);
    fireEvent.input(document.querySelector("[data-slot='new-name']")!, { target: { value: "a/b" } });
    await waitFor(() => expect(document.querySelector("[data-slot='name-reason']")?.textContent).toBeTruthy());
    expect(createBtn().disabled).toBe(true);
  });

  it("creates the folder under the parent with its name and closes", async () => {
    const { store, onAdded, onOpenChange } = mountNew(async () => proj);
    fireEvent.input(document.querySelector("[data-slot='new-name']")!, { target: { value: " demo " } });
    await waitFor(() => expect(createBtn().disabled).toBe(false));
    fireEvent.click(createBtn());
    await waitFor(() => expect(onAdded).toHaveBeenCalledWith(proj));
    expect(store.add).toHaveBeenCalledWith("~/demo", { create: true, name: "demo" });
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("shows the fixed message for a 409 and stays open", async () => {
    const { onOpenChange } = mountNew(async () => { throw failure(409, "server wording"); });
    fireEvent.input(document.querySelector("[data-slot='new-name']")!, { target: { value: "demo" } });
    fireEvent.click(createBtn());
    await waitFor(() => expect(document.querySelector("[data-slot='new-error']")?.textContent).toBe("A folder with that name already exists"));
    expect(onOpenChange).not.toHaveBeenCalled();
  });

  it("shows the server message for other failures such as a missing parent (404)", async () => {
    mountNew(async () => { throw failure(404, "parent folder does not exist"); });
    fireEvent.input(document.querySelector("[data-slot='new-name']")!, { target: { value: "demo" } });
    fireEvent.click(createBtn());
    await waitFor(() => expect(document.querySelector("[data-slot='new-error']")?.textContent).toBe("parent folder does not exist"));
  });

  it("Browse opens the folder browser and picking a folder sets the parent", async () => {
    const { client } = mountNew(async () => proj);
    fireEvent.click(document.querySelector("[data-slot='browse']")!);
    await waitFor(() => expect(client.fs.dirs).toHaveBeenCalledWith({ path: "~" }));
    await waitFor(() => expect((document.querySelector("[data-slot='new-parent']") as HTMLInputElement).value).toBe("/home/u"));
  });
});
