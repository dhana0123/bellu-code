import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { formatWhen } from "../src/findings/text";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import { RequestError, type FindingDetail, type FindingsApi } from "@bellucode/client";
import { FindingsDock } from "../src/findings/dock";
import { FindingTab } from "../src/findings/finding-tab";
import type { Finding } from "../src/findings/store";

afterEach(cleanup);

const row = (over: Partial<Finding> = {}): Finding => ({
  id: "f1",
  ruleId: "r1",
  title: "Prototype pollution",
  description: "",
  category: "vulnerabilities",
  type: "vulnerability",
  severity: "high",
  status: "open",
  assetId: "proj-a",
  source: "scan",
  firstSeen: "2024-01-01T00:00:00Z",
  lastSeen: "2024-01-02T00:00:00Z",
  occurrences: 1,
  evidence: [],
  ...over,
});
const detail = (over: Partial<FindingDetail> = {}): FindingDetail => ({ ...row(), events: [], ...over }) as FindingDetail;

const apiOf = (over: Partial<FindingsApi> = {}): FindingsApi => ({
  list: vi.fn(),
  get: vi.fn(async (id: string) => detail({ id })),
  setStatus: vi.fn(async (id: string, body) => detail({ id, status: body.status })),
  source: vi.fn(),
  ...over,
});

const badRequest = (field: string, message: string) =>
  new RequestError("validation", "experimental.findings.setStatus", 400, {
    error: { code: "invalid_request", message, retryable: false, fields: [{ path: field, reason: message }] },
  });

describe("FindingTab", () => {
  it("renders server strings as text nodes and only http(s) references as links", async () => {
    const hostile = "<img src=x onerror=alert(1)>";
    const api = apiOf({
      get: vi.fn(async () =>
        detail({
          details: {
            cve: ["CVE-2024-0001"],
            cwe: "CWE-79",
            remediation: hostile,
            references: ["https://example.com/a", "javascript:alert(1)"],
          },
          verificationState: "confirmed",
          aiAssessment: { label: "model-label", verdict: "true_positive", reason: hostile, evidence: [], model: "m", reviewedAt: "" },
          events: [{ seq: 1, at: "2024-01-03T00:00:00Z", actor: "alice", prevStatus: "open", newStatus: "ignored", reason: hostile }],
        }),
      ),
    });
    render(() => <FindingTab finding={row({ title: hostile })} api={api} />);
    await waitFor(() => expect(screen.getByText("CVE-2024-0001")).toBeTruthy());
    expect(document.querySelector("img")).toBeNull();
    expect(screen.getByText("CWE-79")).toBeTruthy();
    expect(screen.getByText("How to fix")).toBeTruthy();
    expect(screen.getByText("AI assessment")).toBeTruthy();
    expect(screen.getByText("State: confirmed")).toBeTruthy();
    const link = screen.getByText("https://example.com/a") as HTMLAnchorElement;
    expect(link.tagName).toBe("A");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    expect(screen.getByText("javascript:alert(1)").tagName).toBe("SPAN");
    expect(screen.getByText(`alice · ${formatWhen("2024-01-03T00:00:00Z")}`)).toBeTruthy();
  });

  it("loads the history once per open, not on later row updates", async () => {
    const api = apiOf();
    const [finding, setFinding] = createSignal(row());
    render(() => <FindingTab finding={finding()} api={api} />);
    await waitFor(() => expect(screen.getByText("No status changes yet.")).toBeTruthy());
    expect(api.get).toHaveBeenCalledTimes(1);
    setFinding(row({ status: "resolved" }));
    expect(api.get).toHaveBeenCalledTimes(1);
  });

  it("offers only Fix, Ignore and Close", async () => {
    render(() => <FindingTab finding={row()} api={apiOf()} onFix={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("No status changes yet.")).toBeTruthy());
    const bar = screen.getByRole("group", { name: "Finding actions" });
    expect([...bar.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Fix", "Ignore", "Close"]);
    expect(screen.queryByLabelText("Status")).toBeNull();
    expect(screen.queryByRole("button", { name: /Copy/ })).toBeNull();
  });

  it("closes the finding, disables the actions while saving, and reopens on a second click", async () => {
    let resolve!: (d: FindingDetail) => void;
    const setStatus = vi.fn(() => new Promise<FindingDetail>((r) => (resolve = r)));
    const api = apiOf({ setStatus });
    const onSaved = vi.fn();
    render(() => <FindingTab finding={row()} api={api} onSaved={onSaved} />);
    await waitFor(() => expect(screen.getByText("No status changes yet.")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await waitFor(() => expect((screen.getByRole("button", { name: "Close" }) as HTMLButtonElement).disabled).toBe(true));
    expect((screen.getByRole("button", { name: "Ignore" }) as HTMLButtonElement).disabled).toBe(true);
    expect(setStatus).toHaveBeenCalledWith("f1", { status: "resolved" });
    resolve(detail({ status: "resolved" }));
    const closed = await screen.findByRole("button", { name: "Closed" });
    expect(closed.getAttribute("aria-pressed")).toBe("true");
    expect(onSaved).toHaveBeenCalledTimes(1);
    expect(document.querySelector('[data-badge="status"]')?.getAttribute("data-status")).toBe("resolved");
    fireEvent.click(closed);
    expect(setStatus).toHaveBeenLastCalledWith("f1", { status: "open" });
  });

  it("ignores the finding without a reason and shows a rejected change", async () => {
    const api = apiOf({ setStatus: vi.fn(async () => Promise.reject(badRequest("status", "status is locked"))) });
    render(() => <FindingTab finding={row()} api={api} />);
    await waitFor(() => expect(screen.getByText("No status changes yet.")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Ignore" }));
    await waitFor(() => expect(document.querySelector('[data-slot="status-error"]')?.textContent).toBe("status is locked"));
    expect(api.setStatus).toHaveBeenCalledWith("f1", { status: "ignored" });
    expect((screen.getByRole("button", { name: "Ignore" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("updates a stale saved finding's row but leaves the newly opened finding unchanged", async () => {
    let resolve!: (d: FindingDetail) => void;
    const api = apiOf({ setStatus: vi.fn(() => new Promise<FindingDetail>((r) => (resolve = r))) });
    const onSaved = vi.fn();
    const [finding, setFinding] = createSignal(row());
    render(() => <FindingTab finding={finding()} api={api} onSaved={onSaved} />);
    await waitFor(() => expect(screen.getByText("No status changes yet.")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    setFinding(row({ id: "f2", title: "Other" }));
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("f2"));
    resolve(detail({ id: "f1", status: "resolved" }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
    expect(onSaved.mock.calls[0]![0].id).toBe("f1");
    expect(document.querySelector('[data-badge="status"]')?.getAttribute("data-status")).toBe("open");
    expect((screen.getByRole("button", { name: "Close" }) as HTMLButtonElement).disabled).toBe(false);
  });
});

describe("FindingsDock fallback", () => {
  it("loads the finding by id when no row matches", async () => {
    const api = apiOf({ get: vi.fn(async () => detail({ id: "zz", title: "Loaded by id" })) });
    render(() => <FindingsDock id="zz" finding={undefined} api={api} />);
    await waitFor(() => expect(screen.getByText("Loaded by id")).toBeTruthy());
    expect(api.get).toHaveBeenCalledWith("zz");
  });

  it("says the finding was not found on a 404", async () => {
    const notFound = new RequestError("not_found", "experimental.findings.get", 404, {
      error: { code: "not_found", message: "no such finding", retryable: false },
    });
    const api = apiOf({ get: vi.fn(async () => Promise.reject(notFound)) });
    render(() => <FindingsDock id="zz" finding={undefined} api={api} />);
    await waitFor(() => expect(screen.getByText("Finding not found")).toBeTruthy());
  });

  it("does not request by id when the row is loaded", async () => {
    const api = apiOf();
    render(() => <FindingsDock id="f1" finding={row()} api={api} />);
    await waitFor(() => expect(screen.getByText("No status changes yet.")).toBeTruthy());
    expect(api.get).toHaveBeenCalledTimes(1);
  });
});
