import { createRequester } from "@bellucode/client";
import { createStore, reconcile } from "solid-js/store";

/** Tab ids in the `tab` search parameter, in display order. */
export const BOM_TABS = ["sbom", "aibom", "cloudbom"] as const;
export type BomTab = (typeof BOM_TABS)[number];
export const DEFAULT_TAB: BomTab = "sbom";

export const TAB_LABELS: Record<BomTab, string> = { sbom: "SBOM", aibom: "AI-BOM", cloudbom: "Cloud-BOM" };

/** Reads the `tab` search parameter; anything unknown selects the default tab. */
export function parseTab(value: unknown): BomTab {
  const v = Array.isArray(value) ? value[0] : value;
  return (BOM_TABS as readonly string[]).includes(v as string) ? (v as BomTab) : DEFAULT_TAB;
}

/** One row of a component list, whichever document it came from. */
export interface BomItem {
  id: string;
  name: string;
  version: string;
  type: string;
  ecosystem: string;
  purl: string;
  licenses: string[];
  locations: string[];
  properties: Record<string, string>;
}

export interface BomGap {
  provider: string;
  cause: string;
}

export interface BomFinding {
  id: string;
  rule: string;
  severity: string;
  component: string;
  version: string;
  message: string;
}

export interface BomData {
  items: BomItem[];
  incomplete: BomGap[];
  findings: BomFinding[];
}

interface WireSbomSummary {
  assetId: string;
}
interface WireSbomPackage {
  type?: string;
  name: string;
  version?: string;
  purl?: string;
  ecosystem?: string;
  licenses?: string[];
  locations?: string[];
  properties?: Record<string, string>;
}
interface WireDocComponent {
  type?: string;
  name: string;
  version?: string;
  licenses?: string[];
  locations?: string[];
  properties?: Record<string, string>;
}
interface WireDoc {
  components?: WireDocComponent[];
  incomplete?: BomGap[];
  findings?: Record<string, string>[];
}

/** Reads JSON from a BOM route; failures reject with the client's RequestError. */
export interface BomRequest {
  params?: Record<string, string>;
  query?: Record<string, unknown>;
}
export type BomFetch = (path: string, req?: BomRequest) => Promise<unknown>;

export const SBOM_PAGE_LIMIT = 1000;

// The generated client has no operations for the BOM, SBOM and AI-BOM routes yet (they are not in
// api/openapi.json), so these paths go through the client's own requester until they are generated.
/* eslint-disable no-restricted-syntax */
const SBOM_PATH = "/api/experimental/sbom";
const BOM_PATH = "/api/experimental/bom";
/* eslint-enable no-restricted-syntax */

export function defaultFetch(baseUrl = ""): BomFetch {
  const request = createRequester({ baseUrl });
  // Without a decoder the requester drops the response body.
  return (path, req) =>
    request<unknown>({ operation: "bom.get", method: "GET", path, decode: (value) => ({ ok: true, value }), ...req });
}

const str = (v: string | undefined) => v ?? "";

/** Component id: the purl when present, else tab, name and version. Stable across reloads. */
export function itemId(tab: BomTab, c: { name: string; version?: string; purl?: string; type?: string }): string {
  return c.purl ? c.purl : `${tab}:${c.type ?? ""}:${c.name}@${c.version ?? ""}`;
}

export function fromPackage(tab: BomTab, p: WireSbomPackage): BomItem {
  return {
    id: itemId(tab, p),
    name: p.name,
    version: str(p.version),
    type: str(p.type),
    ecosystem: str(p.ecosystem),
    purl: str(p.purl),
    licenses: p.licenses ?? [],
    locations: p.locations ?? [],
    properties: p.properties ?? {},
  };
}

export function fromFinding(f: Record<string, string>): BomFinding {
  const pick = (a: string, b: string) => f[a] ?? f[b] ?? "";
  return {
    id: pick("id", "ID"),
    rule: pick("rule", "Rule"),
    severity: pick("severity", "Severity"),
    component: pick("component", "Component"),
    version: pick("version", "Version"),
    message: pick("message", "Message"),
  };
}

/** Merges duplicate ids (one package reported from several files) keeping every location. */
export function dedupe(items: BomItem[]): BomItem[] {
  const by = new Map<string, BomItem>();
  for (const item of items) {
    const seen = by.get(item.id);
    if (!seen) {
      by.set(item.id, { ...item, locations: [...item.locations], licenses: [...item.licenses] });
      continue;
    }
    for (const l of item.locations) if (!seen.locations.includes(l)) seen.locations.push(l);
    for (const l of item.licenses) if (!seen.licenses.includes(l)) seen.licenses.push(l);
  }
  return [...by.values()];
}

/** Items whose name or purl contains `search`, case-insensitive. */
export function filterItems(items: readonly BomItem[], search: string): BomItem[] {
  const needle = search.trim().toLowerCase();
  if (needle === "") return [...items];
  return items.filter((i) => i.name.toLowerCase().includes(needle) || i.purl.toLowerCase().includes(needle));
}

export async function loadSbom(get: BomFetch): Promise<BomData> {
  const list = (await get(SBOM_PATH)) as { items?: WireSbomSummary[] };
  const assets = list.items ?? [];
  const pages = await Promise.all(
    assets.map(
      (a) =>
        get(`${SBOM_PATH}/{assetId}`, {
          params: { assetId: a.assetId },
          query: { limit: String(SBOM_PAGE_LIMIT) },
        }) as Promise<{ items?: WireSbomPackage[] }>,
    ),
  );
  const items = dedupe(pages.flatMap((p) => (p.items ?? []).map((pkg) => fromPackage("sbom", pkg))));
  return { items, incomplete: [], findings: [] };
}

export async function loadDocument(kind: "ai" | "cloud", get: BomFetch): Promise<BomData> {
  const tab: BomTab = kind === "ai" ? "aibom" : "cloudbom";
  const doc = (await get(`${BOM_PATH}/${kind}`)) as WireDoc;
  return {
    items: dedupe((doc.components ?? []).map((c) => fromPackage(tab, c))),
    incomplete: doc.incomplete ?? [],
    findings: (doc.findings ?? []).map(fromFinding),
  };
}

export type TabStatus = "idle" | "loading" | "ready" | "error";

export interface TabState {
  status: TabStatus;
  data: BomData;
  error?: Error;
}

const emptyTab = (): TabState => ({ status: "idle", data: { items: [], incomplete: [], findings: [] } });

/** Per-tab component lists. A failed load keeps the data last loaded for that tab. */
export function createBomStore(get: BomFetch = defaultFetch()) {
  const [state, setState] = createStore<Record<BomTab, TabState>>({
    sbom: emptyTab(),
    aibom: emptyTab(),
    cloudbom: emptyTab(),
  });
  const loaders: Record<BomTab, () => Promise<BomData>> = {
    sbom: () => loadSbom(get),
    aibom: () => loadDocument("ai", get),
    cloudbom: () => loadDocument("cloud", get),
  };
  const seq: Record<BomTab, number> = { sbom: 0, aibom: 0, cloudbom: 0 };
  async function load(tab: BomTab): Promise<void> {
    const n = ++seq[tab];
    setState(tab, { status: "loading", error: undefined });
    try {
      const data = await loaders[tab]();
      if (n !== seq[tab]) return;
      setState(tab, { status: "ready", error: undefined });
      setState(tab, "data", reconcile(data));
    } catch (e) {
      if (n !== seq[tab]) return;
      setState(tab, { status: "error", error: e instanceof Error ? e : new Error(String(e)) });
    }
  }
  return { state, load };
}
export type BomStore = ReturnType<typeof createBomStore>;
