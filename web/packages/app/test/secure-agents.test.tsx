import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, render, screen, waitFor } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it } from "vitest";
import { agentLabel } from "../src/composer/agent-icon";
import { AgentPicker, type ComposerOptions } from "../src/composer/options";
import type { EventListener } from "../src/events/provider";
import { FindingsPage } from "../src/findings/page";
import type { Finding, PageFetcher } from "../src/findings/store";

afterEach(cleanup);

describe("agentLabel", () => {
  it("prefers the API label, then the built-in label, then the capitalised id", () => {
    expect(agentLabel({ name: "build", label: "Secure Build" })).toBe("Secure Build");
    expect(agentLabel({ name: "build", label: "Mine" })).toBe("Mine");
    expect(agentLabel("plan")).toBe("Secure Plan");
    expect(agentLabel("general")).toBe("General");
    expect(agentLabel("custom", [{ name: "custom", label: "Custom Agent" }])).toBe("Custom Agent");
  });
});

describe("agent picker", () => {
  it("shows the label of the chosen agent and of every item, and keeps the id", async () => {
    const [agent, setAgent] = createSignal("build");
    const options = {
      agents: () => [
        { name: "build", label: "Secure Build", description: "Writes code", mode: "primary" },
        { name: "plan", label: "Secure Plan", description: "Plans first", mode: "primary" },
      ],
      agent,
      setAgent,
    } as unknown as ComposerOptions;
    render(() => <AgentPicker options={options} />);
    const chip = document.querySelector("[data-agent-chip]") as HTMLElement;
    expect(chip.textContent).toContain("Secure Build");
    expect(chip.getAttribute("data-agent")).toBe("build");
  });
});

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
  lastSeen: "2024-01-01T00:00:00Z",
  occurrences: 1,
  evidence: [{ kind: "package", ref: "pkg:npm/lodash@4.0.0" }],
  ...over,
});

describe("findings page live refresh", () => {
  it("reloads the rows when finding.updated arrives, without a loading state", async () => {
    let status: Finding["status"] = "open";
    let calls = 0;
    const fetcher: PageFetcher = async () => {
      calls += 1;
      return { items: [row({ status })], nextCursor: undefined, truncated: false };
    };
    let emit: EventListener = () => undefined;
    const listen = (l: EventListener) => {
      emit = l;
      return () => undefined;
    };
    render(() => (
      <MemoryRouter>
        <Route path="/" component={() => <FindingsPage fetcher={fetcher} listen={listen} />} />
      </MemoryRouter>
    ));
    await screen.findByText("Prototype pollution");
    const before = calls;
    status = "in_progress";
    emit({ type: "finding.updated", data: { ids: ["f1"], asset_id: "proj-a" } } as never);
    await waitFor(() => expect(calls).toBeGreaterThan(before));
    // The row stays on screen while the page reloads.
    expect(screen.getByText("Prototype pollution")).toBeTruthy();
    await waitFor(() => expect(document.body.textContent?.toLowerCase()).toContain("in progress"));
    // Other event types do nothing.
    const after = calls;
    emit({ type: "job.updated", data: { id: "j", status: "done" } } as never);
    expect(calls).toBe(after);
  });
});
