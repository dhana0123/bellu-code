import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it } from "vitest";
import { filterGroups, ModelPicker, type ComposerOptions, type ModelGroup } from "./options";
afterEach(cleanup);
const m = (provider_id: string, model_id: string, name: string) => ({ provider_id, model_id, name }) as never;
const groups: ModelGroup[] = [
  { provider: { id: "anthropic", name: "Anthropic" } as never, models: [m("anthropic", "claude-opus-4-6", "Claude Opus 4.6"), m("anthropic", "claude-haiku-4-5", "Claude Haiku 4.5")] },
  { provider: { id: "openai", name: "OpenAI" } as never, models: [m("openai", "gpt-5", "GPT-5")] },
];
describe("filterGroups", () => {
  it("matches every word against name, id and provider and drops empty groups", () => {
    expect(filterGroups(groups, "")).toHaveLength(2);
    expect(filterGroups(groups, "opus").flatMap((g) => g.models.map((x) => x.model_id))).toEqual(["claude-opus-4-6"]);
    expect(filterGroups(groups, "openai gpt").map((g) => g.provider.id)).toEqual(["openai"]);
    expect(filterGroups(groups, "zzz")).toEqual([]);
  });
});
describe("ModelPicker", () => {
  it("searches the models and picks one with Enter", async () => {
    const [model, setModel] = createSignal("");
    const options = { groups: () => groups, model, setModel, fallback: () => null, modelLabel: () => "Default model" } as unknown as ComposerOptions;
    const { container } = render(() => <ModelPicker options={options} />);
    fireEvent.click(container.querySelector("[data-model-chip]")!);
    const search = await screen.findByLabelText("Search models");
    expect(document.querySelectorAll("[data-model-option]").length).toBe(4);
    fireEvent.input(search, { target: { value: "haiku" } });
    expect(document.querySelectorAll("[data-model-option]")).toHaveLength(1);
    fireEvent.keyDown(search, { key: "Enter" });
    await waitFor(() => expect(model()).toBe("anthropic/claude-haiku-4-5"));
  });
});
