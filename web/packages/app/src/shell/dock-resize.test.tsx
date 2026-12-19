import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { clampDockWidth, createDockWidth, DOCK_MIN, DOCK_WIDTH_KEY, DockResizeHandle, MAIN_MIN } from "./dock-resize";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

describe("dock resize", () => {
  it("clamps between the minimum and the room left for the conversation", () => {
    expect(clampDockWidth(100, 1200)).toBe(DOCK_MIN);
    expect(clampDockWidth(2000, 1200)).toBe(1200 - MAIN_MIN);
    expect(clampDockWidth(500.4, 1200)).toBe(500);
  });
  it("moves with arrow keys, stores the width and resets on double-click", () => {
    let host!: HTMLDivElement;
    render(() => {
      const w = createDockWidth();
      return (
        <div ref={(el) => ((host = el), w.bind(el))}>
          <DockResizeHandle width={w} />
          <aside />
        </div>
      );
    });
    host.getBoundingClientRect = () => ({ width: 1200, right: 1200 }) as DOMRect;
    const handle = document.querySelector("[data-dock-resize]") as HTMLElement;
    (handle.nextElementSibling as HTMLElement).getBoundingClientRect = () => ({ width: 600 }) as DOMRect;
    fireEvent.keyDown(handle, { key: "ArrowLeft" });
    expect(host.style.getPropertyValue("--dock-width")).toBe("624px");
    expect(localStorage.getItem(DOCK_WIDTH_KEY)).toBe("624");
    fireEvent.keyDown(handle, { key: "ArrowRight" });
    expect(host.style.getPropertyValue("--dock-width")).toBe("600px");
    fireEvent.dblClick(handle);
    expect(host.style.getPropertyValue("--dock-width")).toBe("");
    expect(localStorage.getItem(DOCK_WIDTH_KEY)).toBeNull();
  });
});
