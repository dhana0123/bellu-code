import { describe, expect, it } from "vitest";
import { securityOpen } from "./security-group";
describe("securityOpen", () => {
  it("opens on the routes listed in the group regardless of stored value", () => {
    expect(securityOpen(false, "/security/scanners")).toBe(true);
    expect(securityOpen(false, "/security/bom")).toBe(true);
    expect(securityOpen(false, "/security/bom/x")).toBe(true);
  });
  it("does not open on Findings, which has its own top-level link", () => {
    expect(securityOpen(false, "/security/findings")).toBe(false);
    expect(securityOpen(true, "/security/findings")).toBe(true);
  });
  it("follows the stored value elsewhere", () => {
    expect(securityOpen(false, "/")).toBe(false);
    expect(securityOpen(true, "/session/1")).toBe(true);
    expect(securityOpen(false, "/security")).toBe(false);
    expect(securityOpen(false, "/security/bomb")).toBe(false);
  });
});
