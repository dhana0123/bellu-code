import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cacheAgeLine, FindingCard, FIX_FAILED_TEXT } from "./finding-card";
import type { FixEnv } from "./fix-launcher";
import type { Finding } from "./model";

afterEach(cleanup);

const finding: Finding = {
  id: "f1", ruleId: "vuln.advisory", title: "lodash is vulnerable", description: "Prototype pollution in lodash.",
  category: "vuln", type: "vuln", severity: "high", status: "open", assetId: "a", source: "s", firstSeen: "", lastSeen: "",
  occurrences: 1, evidence: [],
};
const details = {
  vuln_source: "hosted", installed_version: "1.0.0", fixed_versions: ["1.0.2"], cvss: 7.5, epss: 0.1, cve: ["CVE-2024-1"],
  risk_reason: "Reachable from user input.",
};

/** An env whose session start is controlled by the test. */
function env(start: FixEnv["start"]): FixEnv {
  return {
    start,
    prompt: async () => undefined,
    navigate: () => undefined,
    projects: () => [],
    roots: async () => [],
    notify: { error: () => undefined, info: () => undefined },
  };
}
const ok = env(async () => ({ session: { id: "s1" } }) as never);

describe("FindingCard", () => {
  it("shows what, risk and fix without interaction, details collapsed", () => {
    render(() => <FindingCard finding={finding} details={details} fix={ok} />);
    expect(screen.getByText("Prototype pollution in lodash.")).toBeTruthy();
    expect(screen.getByText("High")).toBeTruthy();
    expect(screen.getByText(/Reachable from user input/)).toBeTruthy();
    expect(screen.getByText("Upgrade to 1.0.2")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Fix" })).toBeTruthy();
    expect(screen.queryByText("CVE-2024-1")).toBeNull();
  });

  it("expands the details", async () => {
    render(() => <FindingCard finding={finding} details={details} fix={ok} />);
    await fireEvent.click(screen.getByText("Show details"));
    expect(screen.getByText("CVE-2024-1")).toBeTruthy();
    expect(screen.getByText("7.5")).toBeTruthy();
    expect(screen.getByText("Hide details").getAttribute("aria-expanded")).toBe("true");
  });

  it("shows no severity for a basic finding", () => {
    render(() => <FindingCard finding={finding} details={{ ...details, vuln_source: "basic" }} fix={ok} />);
    expect(screen.getByText("Unrated")).toBeTruthy();
    expect(screen.queryByText("High")).toBeNull();
  });

  it("shows 'No fix available yet' and no Fix button without a fixed version", () => {
    render(() => <FindingCard finding={finding} details={{ ...details, fixed_versions: [] }} fix={ok} />);
    expect(screen.getByText("No fix available yet")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Fix/ })).toBeNull();
  });

  it("disables Fix while running, then re-enables it with an error on failure", async () => {
    let reject!: (e: Error) => void;
    const failing = env(() => new Promise((_, r) => (reject = r)));
    render(() => <FindingCard finding={finding} details={details} fix={failing} />);
    await fireEvent.click(screen.getByRole("button", { name: "Fix" }));
    const button = await screen.findByRole("button", { name: "Fixing…" });
    expect((button as HTMLButtonElement).disabled).toBe(true);
    reject(new Error("boom"));
    expect(await screen.findByText(FIX_FAILED_TEXT)).toBeTruthy();
    await waitFor(() => expect((screen.getByRole("button", { name: "Fix" }) as HTMLButtonElement).disabled).toBe(false));
  });

  it("starts the session once on success", async () => {
    const start = vi.fn(ok.start);
    render(() => <FindingCard finding={finding} details={details} fix={env(start)} />);
    await fireEvent.click(screen.getByRole("button", { name: "Fix" }));
    await waitFor(() => expect(start).toHaveBeenCalledTimes(1));
    expect(screen.queryByText(FIX_FAILED_TEXT)).toBeNull();
  });

  it("shows the cache age line only for cached results", () => {
    const fetched = Date.now() - 3 * 3600 * 1000;
    render(() => <FindingCard finding={finding} details={{ ...details, from_cache: true, fetched_at: fetched }} fix={ok} />);
    expect(screen.getByText("Updated 3h ago")).toBeTruthy();
  });

  it("cacheAgeLine accepts RFC 3339 and ignores uncached results", () => {
    const now = Date.parse("2024-01-02T00:00:00Z");
    expect(cacheAgeLine({ from_cache: true, fetched_at: "2024-01-01T00:00:00Z" }, now)).toBe("Updated 1d ago");
    expect(cacheAgeLine({ from_cache: false, fetched_at: "2024-01-01T00:00:00Z" }, now)).toBeUndefined();
    expect(cacheAgeLine({ from_cache: true }, now)).toBeUndefined();
  });
});
