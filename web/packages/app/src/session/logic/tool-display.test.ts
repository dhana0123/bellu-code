import { describe, expect, it } from "vitest";
import { collapseShellOutput, shellCommandLine, stoppedShell } from "./shell-display";
import { blockHeader, inlineToolLabel, isDenied } from "./tool-display";

const fmt = (p: string | undefined) => p ?? "";

describe("tool-display", () => {
  it("labels read ranges, glob counts and websearch providers", () => {
    expect(inlineToolLabel("read", { path: "a.ts", offset: 5, limit: 3 }, {}, fmt).label).toBe("Read a.ts:5-7");
    expect(inlineToolLabel("glob", { pattern: "*.ts", path: "src" }, { count: 1 }, fmt).label).toBe(
      'Glob "*.ts" in src (1 match)',
    );
    expect(inlineToolLabel("websearch", { query: "q" }, { provider: "opencode" }, fmt).label).toBe(
      'Web Search via OpenCode "q"',
    );
  });
  it("detects denied tools and headers", () => {
    expect(isDenied("boom")).toBe(false);
    expect(isDenied("user dismissed this")).toBe(true);
    expect(blockHeader("edit", {}, {}, "running", fmt)).toBe("# Preparing edit…");
  });
});

describe("shell-display", () => {
  it("formats the command line and collapses to the tail", () => {
    expect(shellCommandLine("ls", "/x", false)).toBe("$ cd /x && ls");
    expect(shellCommandLine("ls", ".", true)).toBe("ls");
    const out = Array.from({ length: 30 }, (_, i) => `l${i}`).join("\n");
    const c = collapseShellOutput("ls", out, 10, 1000);
    expect(c.overflow).toBe(true);
    expect(c.output.startsWith("(")).toBe(true);
    expect(c.output.endsWith("l29")).toBe(true);
  });
  it("splits a stopped shell", () => {
    expect(stoppedShell("error", "out\n\nStopped", { interrupted: true, notice: "Stopped" })).toEqual({
      output: "out",
      notice: "Stopped",
    });
  });
});
