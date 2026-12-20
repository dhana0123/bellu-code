import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { FindingDetail, FindingsApi, SourceWindow } from "@bellucode/client";
import { FindingsDock } from "../src/findings/dock";
import { FileTab } from "../src/findings/file-tab";
import { sourceView } from "../src/findings/source-view";
import type { Finding } from "../src/findings/store";

afterEach(cleanup);

const row = (over: Partial<Finding> = {}): Finding => ({
  id: "f1", ruleId: "r1", title: "SQL injection", description: "", category: "vulnerabilities", type: "vulnerability",
  severity: "high", status: "open", assetId: "a", source: "scan", firstSeen: "2024-01-01T00:00:00Z",
  lastSeen: "2024-01-02T00:00:00Z", occurrences: 1,
  evidence: [{ kind: "file", ref: "src/db.ts", line: 12, excerpt: "stored(excerpt)" }],
  ...over,
});
const window_ = (over: Partial<SourceWindow> = {}): SourceWindow => ({
  path: "src/db.ts", firstLine: 10, startLine: 11, endLine: 12, lines: ["a", "b <i>x</i>", "c", "d"], truncated: false, ...over,
});
const apiOf = (source: FindingsApi["source"]): FindingsApi => ({
  list: vi.fn(), get: vi.fn(async (id: string) => ({ ...row({ id }), events: [] }) as unknown as FindingDetail), setStatus: vi.fn(), source,
});

describe("sourceView", () => {
  it("numbers lines from firstLine and highlights startLine..endLine", () => {
    const view = sourceView(window_(), row());
    expect(view.map((l) => l.number)).toEqual([10, 11, 12, 13]);
    expect(view.map((l) => l.highlighted)).toEqual([false, true, true, false]);
  });
  it("falls back to the evidence line without a range", () => {
    const view = sourceView(window_({ startLine: 0, endLine: 0 }), row());
    expect(view.filter((l) => l.highlighted).map((l) => l.number)).toEqual([12]);
  });
});

describe("FileTab", () => {
  it("asks for the whole file and marks the finding's lines, text only", async () => {
    const source = vi.fn(async () => window_());
    render(() => <FileTab id="f1" finding={row()} api={apiOf(source)} />);
    await waitFor(() => expect(document.querySelector('[data-slot="file-source"]')).not.toBeNull());
    expect(source).toHaveBeenCalledWith("f1", { full: true });
    expect([...document.querySelectorAll("[data-marked]")].map((n) => n.getAttribute("data-line"))).toEqual(["11", "12"]);
    expect(document.querySelector('[data-line="11"]')?.textContent).toContain("b <i>x</i>");
    expect(document.querySelector('[data-slot="file-source"] i')).toBeNull();
  });
  it("scrolls the first marked line into the middle of the view", async () => {
    const scrolled: string[] = [];
    const original = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (this: Element) {
      scrolled.push(this.getAttribute("data-line") ?? "");
    };
    try {
      render(() => <FileTab id="f1" finding={row()} api={apiOf(async () => window_())} />);
      await waitFor(() => expect(scrolled).toContain("11"));
    } finally {
      Element.prototype.scrollIntoView = original;
    }
  });
  it("shows the stored excerpt and a message when the read fails", async () => {
    render(() => <FileTab id="f1" finding={row()} api={apiOf(async () => { throw new Error("nope"); })} />);
    await waitFor(() => expect(screen.getByText("Could not read the file.")).toBeTruthy());
    expect(document.querySelector('[data-slot="file-excerpt"]')?.textContent).toContain("stored(excerpt)");
  });
  it("says so when the finding has no file location, without reading", () => {
    const source = vi.fn();
    render(() => <FileTab id="f1" finding={row({ evidence: [] })} api={apiOf(source)} />);
    expect(screen.getByText("This finding has no file location.")).toBeTruthy();
    expect(source).not.toHaveBeenCalled();
  });
  it("ignores a stale response after the selection changes", async () => {
    let release!: (w: SourceWindow) => void;
    const source = vi.fn((id: string) => id === "f1" ? new Promise<SourceWindow>((r) => (release = r)) : Promise.resolve(window_({ lines: ["second"], firstLine: 1, startLine: 1, endLine: 1 })));
    const [id, setId] = createSignal("f1");
    render(() => <FileTab id={id()} finding={row({ id: id() })} api={apiOf(source)} />);
    setId("f2");
    await waitFor(() => expect(document.querySelector('[data-slot="file-source"]')?.textContent).toContain("second"));
    release(window_({ lines: ["stale"] }));
    await Promise.resolve();
    expect(document.body.textContent).not.toContain("stale");
  });
});

describe("FindingsDock tab reset", () => {
  it("returns to the Finding tab when another finding is selected", async () => {
    const api = apiOf(async () => window_());
    const [id, setId] = createSignal("f1");
    render(() => <FindingsDock id={id()} finding={row({ id: id() })} api={api} />);
    fireEvent.click(screen.getByRole("tab", { name: "File" }));
    expect(screen.getByRole("tab", { name: "File" }).getAttribute("aria-selected")).toBe("true");
    setId("f2");
    await waitFor(() => expect(screen.getByRole("tab", { name: "Finding" }).getAttribute("aria-selected")).toBe("true"));
  });
});
