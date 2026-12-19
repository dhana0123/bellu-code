import { createOperations, createRequester } from "@bellucode/client";
import { createResource, type Resource } from "solid-js";

type Operations = ReturnType<typeof createOperations>;

/** The Bellu_Client operations the Settings screen calls. */
export type SettingsApi = {
  config: Pick<Operations["config"], "get" | "update">;
  credential: Pick<Operations["credential"], "set" | "delete">;
  provider: Pick<Operations["provider"], "list">;
  mcp: Pick<Operations["mcp"], "list" | "create" | "connect"> & { auth: Pick<Operations["mcp"]["auth"], "start"> };
  model: Pick<Operations["model"], "list">;
  agent: Pick<Operations["agent"], "list">;
  plugin: Pick<Operations["plugin"], "list">;
  skill: Pick<Operations["skill"], "list" | "update" | "index" | "install">;
  permission: Pick<Operations["permission"], "rule">;
};

export const defaultSettingsApi = (): SettingsApi => createOperations(createRequester({ baseUrl: "" }));

/** Loads one value and reloads on demand; a failure keeps the last value readable through `error`. */
export function createLoader<T>(load: () => Promise<T>): { data: Resource<T>; error: () => unknown; reload: () => void } {
  const [data, { refetch }] = createResource(load);
  return { data, error: () => data.error as unknown, reload: () => void refetch() };
}
