import type { PermissionRequest, PermissionRule } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { PermissionDock } from "../session/permission-dock";
import { AutoApproveRow } from "./auto-approve-row";
import { projectWideRule, setProjectAutoApprove, type RuleApi } from "./project-approval";

afterEach(cleanup);

const rule = (over: Partial<PermissionRule> = {}): PermissionRule => ({
  id: "prl_1", project_id: "p", tool: "*", pattern: "*", time_created: 1, time_updated: 1, ...over,
});

function memoryApi(initial: PermissionRule[] = []) {
  let rules = [...initial];
  const api = {
    list: vi.fn(async (q?: { project?: string }) => ({ data: rules.filter((r) => !q?.project || r.project_id === q.project) })),
    create: vi.fn(async (b: { project_id: string; tool: string; pattern: string }) => {
      const r = rule({ id: `prl_${rules.length + 1}`, project_id: b.project_id, tool: b.tool, pattern: b.pattern });
      rules = [...rules, r];
      return r;
    }),
    delete: vi.fn(async (id: string) => {
      rules = rules.filter((r) => r.id !== id);
    }),
  } satisfies RuleApi;
  return { api, rules: () => rules };
}

describe("project-wide approval", () => {
  it("finds only the * * rule of the project", () => {
    expect(projectWideRule([rule({ tool: "shell", pattern: "go *" }), rule({ id: "x" })], "p")?.id).toBe("x");
    expect(projectWideRule([rule({ project_id: "q" })], "p")).toBeUndefined();
  });

  it("turns on by saving the rule and off by revoking it", async () => {
    const { api, rules } = memoryApi([rule({ id: "keep", tool: "shell", pattern: "go *" })]);
    expect(await setProjectAutoApprove(api, "p", true)).toBe(true);
    expect(api.create).toHaveBeenCalledWith({ project_id: "p", tool: "*", pattern: "*" });
    expect(await setProjectAutoApprove(api, "p", false)).toBe(false);
    expect(rules().map((r) => r.id)).toEqual(["keep"]);
  });

  it("shows the switch state from the saved rule and toggles it", async () => {
    const { api } = memoryApi([rule()]);
    render(() => <AutoApproveRow projectId="p" api={api} />);
    const sw = await screen.findByRole("switch", { name: "Auto-approve permissions" });
    await waitFor(() => expect(sw.getAttribute("aria-checked")).toBe("true"));
    fireEvent.click(sw);
    await waitFor(() => expect(api.delete).toHaveBeenCalledWith("prl_1"));
    await waitFor(() => expect(sw.getAttribute("aria-checked")).toBe("false"));
  });
});

describe("permission card", () => {
  it("replies allow-project from the menu next to Allow always", async () => {
    const reply = vi.fn(async () => undefined);
    const client = { subscribe: () => () => {}, permission: { reply } } as unknown as BelluClient;
    const request = { id: "per_1", session_id: "s", tool: "shell", target: "go build ./..." } as PermissionRequest;
    render(() => (
      <AppEventsProvider client={client}>
        <PermissionDock sessionId="s" requests={[request]} />
      </AppEventsProvider>
    ));
    const trigger = screen.getByRole("button", { name: "More ways to allow" });
    fireEvent.keyDown(trigger, { key: "Enter" });
    const item = await waitFor(() => {
      const el = document.querySelector<HTMLElement>("[data-permission-allow-project]");
      expect(el).not.toBeNull();
      return el!;
    });
    fireEvent.keyDown(item, { key: "Enter" });
    fireEvent.keyUp(item, { key: "Enter" });
    await waitFor(() => expect(reply).toHaveBeenCalledWith("s", "per_1", { reply: "allow-project" }));
  });
});
