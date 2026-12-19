import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { barSegments, ContextMeter, formatCost, formatTokens, percentFull } from "./context-meter";

afterEach(cleanup);

const CTX = {
  model: "fake/m",
  limit: 256000,
  used: 21000,
  measured: true,
  parts: [
    { kind: "system", tokens: 1700 },
    { kind: "tools", tokens: 4400 },
    { kind: "rules", tokens: 2200 },
    { kind: "skills", tokens: 0 },
    { kind: "mcp", tokens: 4000 },
    { kind: "subagents", tokens: 1500 },
    { kind: "conversation", tokens: 7200 },
  ],
};

describe("context meter helpers", () => {
  it("formats tokens and percent", () => {
    expect(formatTokens(950)).toBe("950");
    expect(formatTokens(21000)).toBe("21K");
    expect(formatTokens(4400)).toBe("4.4K");
    expect(formatTokens(256000)).toBe("256K");
    expect(formatTokens(1_500_000)).toBe("1.5M");
    expect(percentFull(21000, 256000)).toBe(8);
    expect(percentFull(10, 0)).toBe(0);
    expect(percentFull(300, 200)).toBe(100);
  });
  it("formats cost as USD", () => {
    expect(formatCost(0)).toBe("$0.00");
    expect(formatCost(1.236)).toBe("$1.24");
    expect(formatCost(0.0042)).toBe("$0.0042");
    expect(formatCost(Number.NaN)).toBe("$0.00");
  });
  it("lays out non-empty segments end to end on the window scale", () => {
    const segs = barSegments(CTX);
    expect(segs.map((s) => s.kind)).not.toContain("skills");
    expect(segs[1]!.x).toBeCloseTo(segs[0]!.width);
    const end = segs.at(-1)!.x + segs.at(-1)!.width;
    expect(end).toBeCloseTo((21000 / 256000) * 1000);
  });
});

describe("ContextMeter", () => {
  it("shows the percent on the ring and the breakdown when clicked", async () => {
    const client = { subscribe: () => () => {}, session: { context: async () => CTX } } as unknown as BelluClient;
    render(() => (
      <AppEventsProvider client={client}>
        <ContextMeter sessionId="s" />
      </AppEventsProvider>
    ));
    const ring = await screen.findByRole("button", { name: "Context 8% full" });
    fireEvent.click(ring);
    await waitFor(() => expect(document.querySelector("[data-context-percent]")?.textContent).toBe("8% full"));
    const rows = [...document.querySelectorAll("[data-usage-kind]")].map((r) => r.textContent);
    expect(rows).toContain("Tool definitions4.4K");
    expect(rows).toContain("Conversation7.2K");
    expect(document.body.textContent).toContain("~21K / 256K tokens");
  });
  it("shows the session cost from session.stats next to the token counts", async () => {
    const client = {
      subscribe: () => () => {},
      session: { context: async () => CTX, stats: async () => ({ cost: 1.236 }) },
    } as unknown as BelluClient;
    render(() => (
      <AppEventsProvider client={client}>
        <ContextMeter sessionId="s" />
      </AppEventsProvider>
    ));
    fireEvent.click(await screen.findByRole("button", { name: "Context 8% full" }));
    await waitFor(() => expect(document.querySelector("[data-context-cost]")?.textContent).toBe("$1.24"));
  });
});
