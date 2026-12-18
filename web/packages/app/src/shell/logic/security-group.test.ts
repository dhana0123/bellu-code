import { describe, expect, it } from "vitest";
import { securityOpen } from "./security-group";

describe("securityOpen", () => {
  it("opens on security routes regardless of stored value", () => {
    expect(securityOpen(false, "/security/findings")).toBe(true);
  });
  it("follows the stored value elsewhere", () => {
    expect(securityOpen(false, "/")).toBe(false);
    expect(securityOpen(true, "/session/1")).toBe(true);
    expect(securityOpen(false, "/security")).toBe(false);
  });
});
