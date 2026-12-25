import { render } from "@solidjs/testing-library";
import { describe, expect, it, vi } from "vitest";
import { FollowContext } from "../follow-context";
import { BodyQueueContext } from "./body-queue";
import { Collapsible } from "./collapsible";
describe("Collapsible follow anchor", () => {
  it("runs the toggle through the provided anchor with the pressed header", () => {
    const anchor = vi.fn((_h: HTMLElement, run: () => void) => run());
    const { container } = render(() => (
      <FollowContext.Provider value={anchor}>
        <Collapsible part="x" header="h">body</Collapsible>
      </FollowContext.Provider>
    ));
    const btn = container.querySelector("button") as HTMLButtonElement;
    btn.click();
    expect(anchor).toHaveBeenCalledTimes(1);
    expect(anchor.mock.calls[0][0]).toBe(btn);
    expect(btn.getAttribute("aria-expanded")).toBe("true");
  });
  it("still toggles without a provider", () => {
    const { container } = render(() => <Collapsible part="x" header="h">body</Collapsible>);
    const btn = container.querySelector("button") as HTMLButtonElement;
    btn.click();
    expect(btn.getAttribute("aria-expanded")).toBe("true");
  });
});
describe("Collapsible deferred body", () => {
  const manual = () => {
    const jobs: Array<() => void> = [];
    const queue = {
      request: (_o: number, mount: () => void) => {
        jobs.push(mount);
        return () => { const i = jobs.indexOf(mount); if (i >= 0) jobs.splice(i, 1); };
      },
    };
    return { jobs, queue };
  };
  it("shows a placeholder then mounts the body on the frame", () => {
    const { jobs, queue } = manual();
    const { container } = render(() => (
      <BodyQueueContext.Provider value={queue}>
        <Collapsible part="x" header="h" open>body-text</Collapsible>
      </BodyQueueContext.Provider>
    ));
    const ph = container.querySelector("[data-body-placeholder]") as HTMLElement;
    expect(ph.style.height).toBe("120px");
    expect(container.textContent).not.toContain("body-text");
    jobs[0]!();
    expect(container.querySelector("[data-body-placeholder]")).toBeNull();
    expect(container.textContent).toContain("body-text");
  });
  it("mounts at once on a user open and cancels the request", () => {
    const { jobs, queue } = manual();
    const { container } = render(() => (
      <BodyQueueContext.Provider value={queue}>
        <Collapsible part="x" header="h" open>body-text</Collapsible>
      </BodyQueueContext.Provider>
    ));
    const btn = container.querySelector("button") as HTMLButtonElement;
    btn.click(); // closes
    btn.click(); // opens
    expect(container.textContent).toContain("body-text");
    expect(jobs.length).toBe(0);
  });
  it("cancels the request on unmount", () => {
    const { jobs, queue } = manual();
    const { unmount } = render(() => (
      <BodyQueueContext.Provider value={queue}>
        <Collapsible part="x" header="h" open>body-text</Collapsible>
      </BodyQueueContext.Provider>
    ));
    expect(jobs.length).toBe(1);
    unmount();
    expect(jobs.length).toBe(0);
  });
  it("mounts the body immediately without a provider", () => {
    const { container } = render(() => <Collapsible part="x" header="h" open>body-text</Collapsible>);
    expect(container.textContent).toContain("body-text");
    expect(container.querySelector("[data-body-placeholder]")).toBeNull();
  });
});
