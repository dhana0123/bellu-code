import { describe, expect, it } from "vitest";
import { streamBadge } from "./stream-badge";

describe("streamBadge", () => {
  it("gives connected, connecting and closed distinct classes", () => {
    const classes = ["open", "connecting", "closed"].map((s) => streamBadge(s).class);
    expect(new Set(classes).size).toBe(3);
  });
  it("covers reconnecting and unknown statuses", () => {
    expect(streamBadge("reconnecting").label).toBe("Reconnecting");
    expect(streamBadge("weird").label).toBe("weird");
  });
});
