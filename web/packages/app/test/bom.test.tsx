import { Route, Router } from "@solidjs/router";
import { cleanup, render, screen, waitFor, fireEvent } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { BomPage } from "../src/bom/page";
import { createBomStore, filterItems, parseTab, type BomFetch } from "../src/bom/store";

const get: BomFetch = async (path) => {
  if (path.endsWith("/sbom")) return { items: [{ assetId: "a1" }] };
  if (path.endsWith("/sbom/{assetId}"))
    return { items: [{ name: "left-pad", version: "1.0.0", purl: "pkg:npm/left-pad@1.0.0", ecosystem: "npm", licenses: [], locations: [] }] };
  if (path.endsWith("/bom/ai")) return { components: [{ type: "model", name: "gpt", version: "4" }], incomplete: [], findings: [] };
  return { components: [], incomplete: [{ provider: "aws", cause: "denied" }], findings: [] };
};

function mount(url: string, fetcher: BomFetch = get) {
  window.history.pushState({}, "", url);
  const store = createBomStore(fetcher);
  render(() => (
    <Router>
      <Route path="/security/bom" component={() => <BomPage store={store} />} />
    </Router>
  ));
}

describe("BOM page", () => {
  afterEach(cleanup);
  it("shows no Bellu Intel strip; it appears only on Findings and Scanners", async () => {
    mount("/security/bom");
    await new Promise((r) => setTimeout(r, 20));
    expect(document.querySelector("[data-part='basic-strip'], [data-part='intel']")).toBeNull();
  });
  it("parses the tab parameter, defaulting to sbom", () => {
    expect(parseTab("cloudbom")).toBe("cloudbom");
    expect(parseTab("nope")).toBe("sbom");
    expect(parseTab(undefined)).toBe("sbom");
  });

  it("filters by name or purl", () => {
    const item = { id: "x", name: "Foo", version: "", type: "", ecosystem: "", purl: "pkg:npm/bar", licenses: [], locations: [], properties: {} };
    expect(filterItems([item], "foo")).toHaveLength(1);
    expect(filterItems([item], "bar")).toHaveLength(1);
    expect(filterItems([item], "zzz")).toHaveLength(0);
  });

  it("lists SBOM components, then switches to AI-BOM and Cloud-BOM", async () => {
    mount("/security/bom?tab=sbom");
    expect(await screen.findByText("left-pad")).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: "AI-BOM" }));
    expect(await screen.findByText("gpt")).toBeTruthy();
    expect(window.location.search).toContain("tab=aibom");
    fireEvent.click(screen.getByRole("tab", { name: "Cloud-BOM" }));
    expect(await screen.findByText("aws: denied")).toBeTruthy();
  });

  it("keeps the list and shows a banner when a load fails", async () => {
    let fail = false;
    const flaky: BomFetch = async (p, r) => {
      if (fail) throw new Error("boom");
      return get(p, r);
    };
    mount("/security/bom?tab=sbom", flaky);
    await screen.findByText("left-pad");
    fail = true;
    fireEvent.click(screen.getByRole("tab", { name: "AI-BOM" }));
    await waitFor(() => expect(screen.getByText("boom")).toBeTruthy());
  });

  it("opens the dock for a selected component on each tab", async () => {
    const withDetail: BomFetch = async (path, req) => {
      if (path.endsWith("/bom/ai"))
        return {
          components: [{ type: "model", name: "gpt", version: "4", licenses: ["MIT"], locations: ["ai/model.yaml"] }],
          incomplete: [],
          findings: [],
        };
      if (path.endsWith("/bom/cloud"))
        return { components: [{ type: "bucket", name: "logs-bucket", version: "" }], incomplete: [], findings: [] };
      return get(path, req);
    };
    mount("/security/bom?tab=sbom", withDetail);
    const open = async (name: string, heading: string) => {
      fireEvent.click((await screen.findByText(name)).closest("tr")!);
      const dock = await waitFor(() => {
        const el = document.querySelector('[data-component="bom-dock"]');
        expect(el).toBeTruthy();
        return el as HTMLElement;
      });
      expect(dock.querySelector("h2")?.textContent).toBe(heading);
      expect(dock.textContent).toContain("No known vulnerabilities.");
    };
    await open("left-pad", "left-pad");
    fireEvent.click(screen.getByRole("tab", { name: "AI-BOM" }));
    await open("gpt", "gpt");
    expect(document.querySelector('[data-component="bom-dock"]')?.textContent).toContain("ai/model.yaml");
    fireEvent.click(screen.getByRole("tab", { name: "Cloud-BOM" }));
    await open("logs-bucket", "logs-bucket");
  });
  it("renders a table with Name, Kind, Version and License columns, a count and a licence badge", async () => {
    mount("/security/bom?tab=aibom", async () => ({
      components: [{ type: "model", name: "gpt", version: "4", licenses: ["MIT"] }],
      incomplete: [],
      findings: [],
    }));
    await screen.findByText("gpt");
    expect(screen.getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["Name", "Kind", "Version", "License"]);
    expect(screen.getByText("1 components")).toBeTruthy();
    expect(document.querySelector('[data-component="badge"]')?.textContent).toBe("MIT");
    fireEvent.input(screen.getByLabelText("Search components"), { target: { value: "zzz" } });
    expect(await screen.findByText("No components match.")).toBeTruthy();
  });
});
