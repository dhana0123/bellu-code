import { describe, expect, it } from "vitest";
import { imageSrc, MAX_BASE64_LENGTH } from "./attachments";

describe("imageSrc", () => {
  it("accepts base64 data with an allowed mime", () => {
    expect(imageSrc({ name: "a", mime: "image/png", data: "AAAA" })).toBe("data:image/png;base64,AAAA");
  });
  it("accepts a data: url", () => {
    expect(imageSrc({ name: "a", url: "data:image/webp;base64,AAAA" })).toBe("data:image/webp;base64,AAAA");
  });
  it("accepts a same-origin url", () => {
    expect(imageSrc({ name: "a", mime: "image/jpeg", url: "/files/a.jpg" })).toBe("/files/a.jpg");
  });
  it("rejects svg", () => {
    expect(imageSrc({ name: "a", mime: "image/svg+xml", data: "AAAA" })).toBeNull();
    expect(imageSrc({ name: "a", url: "data:image/svg+xml;base64,AAAA" })).toBeNull();
  });
  it("rejects oversized payloads", () => {
    const big = "A".repeat(MAX_BASE64_LENGTH + 4);
    expect(imageSrc({ name: "a", mime: "image/png", data: big })).toBeNull();
    expect(imageSrc({ name: "a", url: `data:image/png;base64,${big}` })).toBeNull();
  });
  it("rejects cross-origin and protocol-relative urls", () => {
    expect(imageSrc({ name: "a", mime: "image/png", url: "https://evil.example/x.png" })).toBeNull();
    expect(imageSrc({ name: "a", mime: "image/png", url: "//evil.example/x.png" })).toBeNull();
  });
  it("rejects a missing mime", () => {
    expect(imageSrc({ name: "a", url: "/x" })).toBeNull();
  });
});
