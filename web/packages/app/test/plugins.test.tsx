import { cleanup, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import type { SettingsApi } from "../src/settings/api";
import { PluginsPage } from "../src/settings/plugins";

afterEach(cleanup);

const api = (parts: Record<string, unknown>) => parts as unknown as SettingsApi;

describe("plugins page", () => {
  it("shows each plugin with its tools, hooks and error", async () => {
    render(() => (
      <PluginsPage
        api={api({
          plugin: {
            list: async () => ({
              data: [
                { name: "lint", status: "running", tools: ["lint_run"], hooks: ["tool.after"], providers: ["echo-llm"], config: ["agents", "providers"], restarts: 0 },
                { name: "broken", status: "failed", tools: [], hooks: [], providers: [], config: [], restarts: 5, error: "exited: exit status 3: boom" },
              ],
            }),
          },
        })}
      />
    ));
    await waitFor(() => expect(document.querySelector('[data-plugin="lint"]')).toBeTruthy());
    expect(document.querySelector('[data-plugin="lint"] [data-slot="plugin-tools"]')?.textContent).toBe("lint_run");
    expect(document.querySelector('[data-plugin="lint"] [data-slot="plugin-hooks"]')?.textContent).toBe("tool.after");
    expect(document.querySelector('[data-plugin="lint"] [data-slot="plugin-providers"]')?.textContent).toBe("echo-llm");
    expect(document.querySelector('[data-plugin="lint"] [data-slot="plugin-config"]')?.textContent).toBe("agents, providers");
    expect(document.querySelector('[data-plugin="broken"] [data-slot="plugin-error"]')?.textContent).toMatch(/boom/);
    expect(screen.getByText("Restarted 5 times")).toBeTruthy();
  });

  it("says when none are configured", async () => {
    render(() => <PluginsPage api={api({ plugin: { list: async () => ({ data: [] }) } })} />);
    await waitFor(() => expect(screen.getByText("No plugins configured.")).toBeTruthy());
  });
});
