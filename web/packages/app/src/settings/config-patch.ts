import type { Config } from "@bellucode/client";
import { toast } from "@bellucode/ui";
import { createEffect, createSignal } from "solid-js";
import { describeError } from "../shell/errors";
import { createLoader, type SettingsApi } from "./api";

/** The web search choice of a config: ask (unset), off, or a backend. */
export function webSearchChoice(c: Config | undefined): string {
  const w = c?.websearch;
  if (w === false) return "off";
  if (w && typeof w === "object") return w.provider;
  return "ask";
}

/** The config patch of a web search choice. */
export function webSearchPatch(choice: string): Record<string, unknown> {
  if (choice === "off") return { websearch: false };
  if (choice === "ask") return { websearch: null };
  return { websearch: { provider: choice } };
}

/**
 * The resolved config with a patch function that writes a JSON merge patch and shows the new value at
 * once. A failed write shows the error and loads the config again.
 */
export function createConfigEditor(api: SettingsApi) {
  const loader = createLoader(() => api.config.get());
  const [config, setConfig] = createSignal<Config | undefined>();
  createEffect(() => {
    const c = loader.data();
    if (c) setConfig(c);
  });
  const patch = async (body: Record<string, unknown>, shown?: (c: Config) => Config) => {
    const before = config();
    if (before && shown) setConfig(shown(before));
    try {
      const next = await api.config.update(body);
      if (next) setConfig(next);
      return true;
    } catch (error) {
      setConfig(before);
      toast.error(describeError(error));
      loader.reload();
      return false;
    }
  };
  return { config, loader, patch };
}
