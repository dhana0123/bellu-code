import { render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup } from "@solidjs/testing-library";
import { CodeView, langFromPath, prettyJson } from "./code-view";

afterEach(cleanup);

describe("langFromPath", () => {
  it("reads extensions and well-known file names", () => {
    expect(langFromPath("src/a.ts")).toBe("ts");
    expect(langFromPath("infra/Dockerfile")).toBe("docker");
    expect(langFromPath("build/Makefile")).toBe("make");
    expect(langFromPath(".env.local")).toBe("env");
    expect(langFromPath("README")).toBeUndefined();
  });
});

describe("prettyJson", () => {
  it("formats minified JSON and leaves formatted or other files alone", () => {
    const minified = [JSON.stringify({ name: "x", list: Array.from({ length: 40 }, (_, i) => `item-${i}`) })];
    expect(prettyJson("a/config.json", minified)?.[0]).toBe("{");
    expect(prettyJson("a/config.json", ["{", '  "a": 1', "}"])).toBeNull();
    expect(prettyJson("a/notes.txt", minified)).toBeNull();
    expect(prettyJson("a/bad.json", ["{" + "x".repeat(300)])).toBeNull();
  });
});

describe("CodeView", () => {
  it("syntax-highlights a JSON file and marks the given lines", async () => {
    render(() => <CodeView path="pkg/package.json" lines={["{", '  "name": "x",', '  "n": 1', "}"]} mark={{ start: 2, end: 3 }} />);
    await waitFor(() => expect(document.querySelectorAll("[data-highlighted]").length).toBe(4));
    expect([...document.querySelectorAll("[data-marked]")].map((n) => n.getAttribute("data-line"))).toEqual(["2", "3"]);
  });
  it("shows minified JSON formatted, with a note and no mark", async () => {
    const minified = [JSON.stringify({ a: "x".repeat(250), b: [1, 2] })];
    render(() => <CodeView path="c.json" lines={minified} mark={{ start: 1 }} />);
    expect(screen.getByText(/Formatted for reading/)).toBeTruthy();
    expect(document.querySelectorAll("[data-line]").length).toBeGreaterThan(3);
    expect(document.querySelector("[data-marked]")).toBeNull();
  });
});
