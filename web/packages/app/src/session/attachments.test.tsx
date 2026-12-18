import { fireEvent, render } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";
import { AttachmentView } from "./attachments";
import { MAX_BASE64_LENGTH } from "./logic/attachments";

describe("AttachmentView", () => {
  it("renders an image preview for a valid image", () => {
    const { container } = render(() => <AttachmentView attachment={{ name: "a.png", mime: "image/png", data: "AAAA" }} />);
    const img = container.querySelector('[data-kind="image"] img');
    expect(img?.getAttribute("src")).toBe("data:image/png;base64,AAAA");
  });
  it.each([
    ["svg", { name: "a.svg", mime: "image/svg+xml", data: "AAAA" }],
    ["oversized", { name: "big.png", mime: "image/png", data: "A".repeat(MAX_BASE64_LENGTH + 4) }],
    ["cross-origin", { name: "x.png", mime: "image/png", url: "https://evil.example/x.png" }],
  ])("renders a card, not an image, for %s", (_n, attachment) => {
    const { container } = render(() => <AttachmentView attachment={attachment} />);
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector('[data-part="attachment"]')?.textContent).toBe(attachment.name);
  });
  it("falls back to the card when the image fails to load", () => {
    const { container } = render(() => <AttachmentView attachment={{ name: "a.png", mime: "image/png", data: "AAAA" }} />);
    fireEvent.error(container.querySelector("img") as HTMLImageElement);
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector('[data-part="attachment"]')?.textContent).toBe("a.png");
  });
  it("opens the full image in a dialog on click", async () => {
    const { container } = render(() => <AttachmentView attachment={{ name: "a.png", mime: "image/png", data: "AAAA" }} />);
    const trigger = container.querySelector('[data-kind="image"]') as HTMLElement;
    fireEvent.click(trigger);
    const dialog = await waitForEl(() => document.querySelector('[role="dialog"]'));
    expect(dialog.querySelector("img")?.getAttribute("src")).toBe("data:image/png;base64,AAAA");
    expect(dialog.textContent).toContain("a.png");
  });
});

async function waitForEl<T>(fn: () => T | null): Promise<T> {
  const { waitFor } = await import("@solidjs/testing-library");
  return waitFor(() => {
    const v = fn();
    if (!v) throw new Error("not yet");
    return v;
  });
}
