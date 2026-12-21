// @vitest-environment jsdom
import { render, screen, fireEvent } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { BasicBanner, BasicSummary } from "./basic-banner";
import { BASIC_BANNER_TEXT, BASIC_SUMMARY_TEXT, DISMISS_KEY, bannerVisible, createVulnSource, readDismissed, summaryVisible, writeDismissed } from "./source";

describe("pure helpers", () => {
  test("bannerVisible", () => {
    expect(bannerVisible("basic", false)).toBe(true);
    expect(bannerVisible("basic", true)).toBe(false);
    expect(bannerVisible("hosted", false)).toBe(false);
    expect(bannerVisible(null, false)).toBe(false);
  });
  test("summaryVisible ignores dismissal", () => {
    expect(summaryVisible("basic")).toBe(true);
    expect(summaryVisible("self_hosted")).toBe(false);
  });
  test("storage wrappers are safe when unavailable", () => {
    const broken = { getItem: () => { throw new Error("x"); }, setItem: () => { throw new Error("x"); } };
    expect(readDismissed(broken)).toBe(false);
    expect(() => writeDismissed(broken)).not.toThrow();
    expect(readDismissed(undefined)).toBe(false);
  });
  test("write then read uses the shared key", () => {
    const m = new Map<string, string>();
    const s = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
    writeDismissed(s);
    expect(m.has(DISMISS_KEY)).toBe(true);
    expect(readDismissed(s)).toBe(true);
  });
});

describe("createVulnSource", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());
  test("polls every 2s and reflects a source change", async () => {
    let kind = "basic";
    const source = vi.fn(async () => ({ kind, label: kind }));
    const v = createVulnSource({ source });
    await vi.advanceTimersByTimeAsync(0);
    expect(v.kind()).toBe("basic");
    kind = "hosted";
    await vi.advanceTimersByTimeAsync(2000);
    expect(v.kind()).toBe("hosted");
    expect(v.summaryVisible()).toBe(false);
    v.dispose();
    const n = source.mock.calls.length;
    await vi.advanceTimersByTimeAsync(6000);
    expect(source.mock.calls.length).toBe(n);
  });
  test("keeps last source when a poll fails", async () => {
    let fail = false;
    const v = createVulnSource({ source: async () => { if (fail) throw new Error("x"); return { kind: "basic", label: "b" }; } });
    await vi.advanceTimersByTimeAsync(0);
    fail = true;
    await vi.advanceTimersByTimeAsync(2000);
    expect(v.kind()).toBe("basic");
    v.dispose();
  });
});

describe("components", () => {
  test("banner shows exact text, sign in and dismiss", () => {
    const onSignIn = vi.fn();
    const onDismiss = vi.fn();
    render(() => <BasicBanner kind="basic" dismissed={false} onSignIn={onSignIn} onDismiss={onDismiss} />);
    expect(screen.getByText(BASIC_BANNER_TEXT)).toBeTruthy();
    fireEvent.click(screen.getByText("Sign in"));
    fireEvent.click(screen.getByText("Dismiss"));
    expect(onSignIn).toHaveBeenCalledOnce();
    expect(onDismiss).toHaveBeenCalledOnce();
  });
  test("banner hidden when dismissed or not basic; summary stays", () => {
    const { container } = render(() => (
      <>
        <BasicBanner kind="basic" dismissed={true} onSignIn={() => {}} onDismiss={() => {}} />
        <BasicSummary kind="basic" />
      </>
    ));
    expect(container.querySelector("[data-part=basic-banner]")).toBeNull();
    expect(screen.getByText(BASIC_SUMMARY_TEXT)).toBeTruthy();
  });
  test("summary hidden for hosted", () => {
    const { container } = render(() => <BasicSummary kind="hosted" />);
    expect(container.querySelector("[data-part=basic-summary]")).toBeNull();
  });
});
