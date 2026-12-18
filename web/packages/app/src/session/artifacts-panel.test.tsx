import type { Artifact, Event } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { ArtifactsPanel } from "./artifacts-panel";

afterEach(cleanup);

const art = (over: Partial<Artifact>): Artifact => ({
  id: "art_1", session_id: "s", title: "Sales chart", entry: "index.html", version: 1,
  files: [{ path: "index.html", size: 120 }], time_created: 1, time_updated: 1, ...over,
});

function mount(api: Record<string, unknown>) {
  let emit: (e: Event) => void = () => {};
  const client = {
    subscribe: (o: { onEvent: (e: Event) => void }) => {
      emit = o.onEvent;
      return () => {};
    },
    artifact: api,
  } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <ArtifactsPanel sessionId="s" />
    </AppEventsProvider>
  ));
  return { emit: (e: Event) => emit(e) };
}

describe("ArtifactsPanel", () => {
  it("opens an HTML artifact in a sandboxed frame without same-origin access", async () => {
    const preview = vi.fn(async () => ({ entry: "index.html", content_type: "text/html; charset=utf-8", content: "<h1>Hi</h1>", version: 1 }));
    mount({ list: async () => ({ data: [art({})] }), preview });
    await waitFor(() => expect(screen.getByText("Sales chart")).toBeTruthy());
    fireEvent.click(screen.getByText("Sales chart"));
    await waitFor(() => expect(document.querySelector("[data-artifact-frame]")).toBeTruthy());
    const frame = document.querySelector("iframe")!;
    expect(frame.getAttribute("sandbox")).toBe("allow-scripts");
    expect(frame.getAttribute("srcdoc")).toBe("<h1>Hi</h1>");
    expect(preview).toHaveBeenCalledWith("art_1");
  });

  it("shows text entries as text and opens a new artifact from its event", async () => {
    const preview = vi.fn(async () => ({ entry: "data.csv", content_type: "text/csv", content: "a,b\n1,2", version: 1 }));
    const { emit } = mount({ list: async () => ({ data: [] as Artifact[] }), preview });
    await waitFor(() => expect(screen.getByText(/has not made any artifacts/)).toBeTruthy());
    emit({ id: 1, type: "artifact.updated", data: { artifact: art({ id: "art_2", title: "Numbers", entry: "data.csv" }) } } as unknown as Event);
    await waitFor(() => expect(document.querySelector("[data-artifact-text]")?.textContent).toBe("a,b\n1,2"));
    expect(screen.getByText("Numbers")).toBeTruthy();
  });

  it("shows an image entry", async () => {
    mount({
      list: async () => ({ data: [art({ entry: "chart.png", files: [{ path: "chart.png", size: 4, binary: true }] })] }),
      preview: async () => ({ entry: "chart.png", content_type: "image/png", content: "iVBORw==", encoding: "base64", version: 1 }),
    });
    await waitFor(() => expect(screen.getByText("Sales chart")).toBeTruthy());
    fireEvent.click(screen.getByText("Sales chart"));
    await waitFor(() => expect(document.querySelector("[data-artifact-image]")).toBeTruthy());
    expect(document.querySelector("img")!.getAttribute("src")).toBe("data:image/png;base64,iVBORw==");
  });

  it("deletes the open artifact", async () => {
    const del = vi.fn(async () => undefined);
    mount({
      list: async () => ({ data: [art({})] }),
      preview: async () => ({ entry: "index.html", content_type: "text/html", content: "x", version: 1 }),
      delete: del,
    });
    await waitFor(() => expect(screen.getByText("Sales chart")).toBeTruthy());
    fireEvent.click(screen.getByText("Sales chart"));
    await waitFor(() => expect(screen.getByLabelText("Delete artifact")).toBeTruthy());
    fireEvent.click(screen.getByLabelText("Delete artifact"));
    await waitFor(() => expect(del).toHaveBeenCalledWith("art_1"));
    await waitFor(() => expect(screen.getByText(/has not made any artifacts/)).toBeTruthy());
  });
});
