import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi, type Mock } from "vitest";
import type { FindingDetail, FindingsApi } from "@bellucode/client";
import { FindingsDock } from "../src/findings/dock";
import type { FixEnv } from "../src/findings/fix-launcher";
import type { StartResult } from "../src/projects/start";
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
  assetId: "asset-a",
  source: "scan",
  firstSeen: "2024-01-01T00:00:00Z",
  lastSeen: "2024-01-02T00:00:00Z",
  occurrences: 1,
  evidence: [],
  ...over,
});
const api = (details?: unknown): FindingsApi =>
  ({
    list: vi.fn(),
    get: vi.fn(async (id: string) => ({ ...row(), id, events: [], details }) as unknown as FindingDetail),
    setStatus: vi.fn(),
    source: vi.fn(),
  }) as unknown as FindingsApi;

type Start = FixEnv["start"];
const env = (over: Partial<FixEnv> & { start?: Mock<Start> } = {}) => {
  const e = {
    start: vi.fn<Start>(async (_s, send) => {
      await send("ses_1");
      return { session: { id: "ses_1" } };
    }),
    prompt: vi.fn(async () => undefined),
    navigate: vi.fn(),
    projects: () => [{ key: "prj_a", root: "/work/a" }],
    roots: async () => [{ path: "/work/a", assetId: "asset-a" }],
    notify: { error: vi.fn(), info: vi.fn() },
    ...over,
  } satisfies FixEnv;
  return e;
};
const mount = (e: FixEnv, finding = row(), findingsApi = api()) =>
  render(() => <FindingsDock id={finding.id} finding={finding} api={findingsApi} fix={e} />);
const click = () => fireEvent.click(screen.getByRole("button", { name: "Fix" }));

describe("Fix with Bellu Code", () => {
  it("creates a session in the matching project, sends the prompt with the fetched remediation, and navigates", async () => {
    const e = env();
    mount(e, row(), api({ remediation: "Upgrade lodash to 4.17.21" }));
    await waitFor(() => expect(screen.getByText("Upgrade lodash to 4.17.21")).toBeTruthy());
    click();
    await waitFor(() => expect(e.navigate).toHaveBeenCalledWith("/session/ses_1"));
    expect(e.start.mock.calls[0][0]).toMatchObject({ projectId: "prj_a" });
    expect(e.prompt).toHaveBeenCalledWith("ses_1", expect.stringContaining("Upgrade lodash to 4.17.21"));
    expect(e.notify.error).not.toHaveBeenCalled();
    expect(e.notify.info).not.toHaveBeenCalled();
  });

  it("navigates and shows an error toast when the prompt cannot be sent", async () => {
    const e = env({ start: vi.fn<Start>(async () => ({ session: { id: "ses_1" }, error: new Error("boom") })) });
    mount(e);
    click();
    await waitFor(() => expect(e.navigate).toHaveBeenCalledWith("/session/ses_1"));
    expect(e.notify.error).toHaveBeenCalledWith(expect.stringContaining("boom"));
  });

  it("stays on the page with an error toast when the session cannot be created", async () => {
    const e = env({ start: vi.fn<Start>(async () => Promise.reject(new Error("down"))) });
    mount(e);
    click();
    await waitFor(() => expect(e.notify.error).toHaveBeenCalledWith(expect.stringContaining("down")));
    expect(e.navigate).not.toHaveBeenCalled();
    await waitFor(() => expect((screen.getByRole("button", { name: "Fix" }) as HTMLButtonElement).disabled).toBe(false));
  });

  it("still creates a session without a project when none matches, and names the situation", async () => {
    const e = env({ roots: async () => [] });
    mount(e);
    click();
    await waitFor(() => expect(e.navigate).toHaveBeenCalledWith("/session/ses_1"));
    expect(e.start.mock.calls[0][0]).toMatchObject({ projectId: "" });
    expect(e.notify.info).toHaveBeenCalledWith(expect.stringContaining("asset-a"));
  });

  it("disables the action while a launch is in flight", async () => {
    let release: () => void = () => undefined;
    const e = env({
      start: vi.fn<Start>(
        () =>
          new Promise<StartResult>((resolve) => {
            release = () => resolve({ session: { id: "ses_1" } });
          }),
      ),
    });
    mount(e);
    click();
    await waitFor(() => expect((screen.getByRole("button", { name: /Starting/ }) as HTMLButtonElement).disabled).toBe(true));
    release();
    await waitFor(() => expect(e.navigate).toHaveBeenCalled());
  });

  it("still allows Fix for an ignored finding", async () => {
    const e = env();
    mount(e, row({ status: "ignored" }));
    click();
    await waitFor(() => expect(e.navigate).toHaveBeenCalled());
  });

  it("keeps Fix in the finding's action bar next to Ignore and Close", () => {
    mount(env());
    const bar = screen.getByRole("group", { name: "Finding actions" });
    expect([...bar.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Fix", "Ignore", "Close"]);
  });
});
