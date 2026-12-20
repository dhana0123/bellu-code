import { cleanup, fireEvent, render, screen, waitFor, within } from "@solidjs/testing-library";
import { MemoryRouter, Route } from "@solidjs/router";
import { FileText, SquareTerminal } from "lucide-solid";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { matchTools, NewTabMenu } from "./new-tab-menu";
import { DockProvider, RightDock, useDock } from "./right-dock";
import { ShellDataProvider } from "./shell-data";
import { terminalResize as resizeMessage, terminalUrl } from "@bellucode/client";
import { terminalTheme } from "../session/logic/terminal";

afterEach(cleanup);

const client = (find = vi.fn(async () => ({ paths: [] as string[] }))) =>
  ({
    subscribe: () => () => undefined,
    session: { list: async () => ({ data: [] }), diff: async () => ({ mode: "git", files: [] }), stats: async () => ({}), context: async () => ({}) },
    project: { list: async () => ({ data: [] }) },
    fs: { find },
  }) as unknown as BelluClient;

function mountDock(onReady: (dock: NonNullable<ReturnType<typeof useDock>>) => void) {
  const Grab = () => {
    onReady(useDock()!);
    return <RightDock />;
  };
  render(() => (
    <AppEventsProvider client={client()}>
      <ShellDataProvider>
        <DockProvider>
          <MemoryRouter>
            <Route path="/" component={Grab} />
          </MemoryRouter>
        </DockProvider>
      </ShellDataProvider>
    </AppEventsProvider>
  ));
}

describe("dock tabs", () => {
  it("opens each tool as a tab, switches between them and falls back to the launcher", async () => {
    let dock!: NonNullable<ReturnType<typeof useDock>>;
    mountDock((d) => (dock = d));
    dock.openTool("changes");
    dock.openTool("context");
    const tabs = () => screen.getAllByRole("tab").map((t) => t.textContent);
    await waitFor(() => expect(tabs()).toEqual(["Changes", "Context"]));
    expect(screen.getAllByRole("tab")[1]!.getAttribute("aria-selected")).toBe("true");
    fireEvent.click(screen.getAllByRole("tab")[0]!);
    expect(dock.tool()).toBe("changes");
    // Opening an open tool selects its tab instead of adding another.
    dock.openTool("context");
    expect(tabs()).toEqual(["Changes", "Context"]);
    fireEvent.click(screen.getByLabelText("Close Context"));
    expect(dock.tool()).toBe("changes");
    fireEvent.click(screen.getByLabelText("Close Changes"));
    expect(dock.tool()).toBeNull();
    expect(screen.queryAllByRole("tab")).toHaveLength(0);
    expect(document.querySelector('[data-dock-tool="terminal"]')).not.toBeNull();
    expect(document.querySelector('[data-dock-tool="browser"]')).toBeNull();
  });
});

describe("new tab menu", () => {
  const tools = [
    { id: "file", label: "File", icon: FileText },
    { id: "terminal", label: "Terminal", icon: SquareTerminal },
  ];
  it("filters tools by label", () => {
    expect(matchTools(tools, "term").map((t) => t.id)).toEqual(["terminal"]);
    expect(matchTools(tools, " ")).toHaveLength(2);
  });
  it("opens a tool with Enter and a file found in the session", async () => {
    const find = vi.fn(async () => ({ paths: ["cmd/bellu/main.go"] }));
    const onOpenTool = vi.fn();
    const onOpenFile = vi.fn();
    render(() => (
      <AppEventsProvider client={client(find)}>
        <NewTabMenu sessionId="s" tools={tools} onOpenTool={onOpenTool} onOpenFile={onOpenFile} />
      </AppEventsProvider>
    ));
    fireEvent.click(screen.getByRole("button", { name: "New tab" }));
    const input = await screen.findByRole("textbox", { name: "Open a file or tool" });
    fireEvent.input(input, { target: { value: "term" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onOpenTool).toHaveBeenCalledWith("terminal");

    fireEvent.click(screen.getByRole("button", { name: "New tab" }));
    const again = await screen.findByRole("textbox", { name: "Open a file or tool" });
    fireEvent.input(again, { target: { value: "main" } });
    await waitFor(() => expect(find).toHaveBeenCalledWith("s", { query: "main", limit: 8 }));
    const menu = await screen.findByRole("menu", { name: "New tab" });
    fireEvent.click(await within(menu).findByText("main.go"));
    expect(onOpenFile).toHaveBeenCalledWith("cmd/bellu/main.go");
  });
});

describe("terminal helpers", () => {
  it("builds the socket address, the resize frame and the theme", () => {
    expect(terminalUrl({ protocol: "http:", host: "127.0.0.1:3000" }, "ses_1", 80, 24)).toBe(
      "ws://127.0.0.1:3000/api/session/ses_1/terminal?cols=80&rows=24",
    );
    expect(terminalUrl({ protocol: "https:", host: "x" }, "a b", 1, 2)).toBe("wss://x/api/session/a%20b/terminal?cols=1&rows=2");
    expect(JSON.parse(resizeMessage(120, 40))).toEqual({ type: "resize", cols: 120, rows: 40 });
    const theme = terminalTheme((n) => ({ "--color-background": " rgb(1, 2, 3) ", "--ansi-bright-red": "red" })[n] ?? "");
    expect(theme).toEqual({ background: "rgb(1, 2, 3)", brightRed: "red" });
  });
});
