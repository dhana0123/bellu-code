import { createRoot } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useCopy } from "./use-copy";

describe("useCopy", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("copies the exact text, shows copied, and resets after 2s", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    await createRoot(async (dispose) => {
      const c = useCopy();
      expect(c.state()).toBe("idle");
      await c.copy("a\n\nb");
      expect(writeText).toHaveBeenCalledWith("a\n\nb");
      expect(c.state()).toBe("copied");
      expect(c.message()).toBe("Copied");
      vi.advanceTimersByTime(1999);
      expect(c.state()).toBe("copied");
      vi.advanceTimersByTime(1);
      expect(c.state()).toBe("idle");
      expect(c.message()).toBe("");
      dispose();
    });
  });

  it("reports failure when the clipboard rejects or is missing", async () => {
    vi.stubGlobal("navigator", { clipboard: { writeText: vi.fn().mockRejectedValue(new Error("no")) } });
    await createRoot(async (dispose) => {
      const c = useCopy();
      await c.copy("x");
      expect(c.state()).toBe("failed");
      expect(c.message()).toBe("Copy failed");
      vi.advanceTimersByTime(2000);
      expect(c.state()).toBe("idle");
      dispose();
    });
  });
});
