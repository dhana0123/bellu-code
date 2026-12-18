import type { Artifact } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { applyArtifactEvent, artifactSummary, dataUrl, previewKind } from "./artifact";

const art = (over: Partial<Artifact>): Artifact => ({
  id: "art_1", session_id: "s", title: "Chart", entry: "index.html", version: 1,
  files: [{ path: "index.html", size: 2048 }, { path: "a.js", size: 100 }], time_created: 1, time_updated: 1, ...over,
});

describe("artifact logic", () => {
  it("picks the preview kind", () => {
    expect(previewKind("index.html", "text/html; charset=utf-8")).toBe("html");
    expect(previewKind("chart.svg", "image/svg+xml")).toBe("svg");
    expect(previewKind("REPORT.md", "text/plain")).toBe("markdown");
    expect(previewKind("data.csv", "text/csv")).toBe("text");
    expect(previewKind("chart.png", "image/png", "base64")).toBe("image");
    expect(previewKind("data.bin", "application/octet-stream", "base64")).toBe("binary");
    expect(dataUrl("image/png; x=1", "AAA=")).toBe("data:image/png;base64,AAA=");
  });
  it("summarises files and size", () => {
    expect(artifactSummary(art({}))).toBe("2 files · 2 KB");
    expect(artifactSummary(art({ files: [{ path: "a", size: 10 }] }))).toBe("1 file · 10 B");
  });
  it("applies events of its session only", () => {
    const a = art({});
    expect(applyArtifactEvent([], "s", { type: "artifact.updated", data: { artifact: a } })).toEqual([a]);
    const v2 = { ...a, version: 2 };
    expect(applyArtifactEvent([a], "s", { type: "artifact.updated", data: { artifact: v2 } })).toEqual([v2]);
    expect(applyArtifactEvent([a], "s", { type: "artifact.deleted", data: { artifact_id: a.id, session_id: "s" } })).toEqual([]);
    expect(applyArtifactEvent([a], "x", { type: "artifact.updated", data: { artifact: a } })).toBeNull();
  });
});
