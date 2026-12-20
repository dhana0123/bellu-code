import { createRequester, createScansApi } from "@bellucode/client";
import { useNavigate } from "@solidjs/router";
import { toast } from "@bellucode/ui";
import { useClient } from "../events/provider";
import { localSelection } from "../projects/logic/selection";
import { startSession } from "../projects/start";
import { useShellData } from "../shell/shell-data";
import type { FixEnv } from "./fix-launcher";

const unavailable = () => new Error("The Bellu client is not available here.");

/**
 * The app's `FixEnv`, read from the router, client and shell data. Call it in a component body. A part that is
 * missing from the tree (no provider) makes launching fail with an error toast instead of throwing on render.
 */
export function useFixEnv(): FixEnv {
  const attempt = <T>(read: () => T): T | undefined => {
    try {
      return read();
    } catch {
      return undefined;
    }
  };
  const client = attempt(useClient);
  const navigate = attempt(useNavigate);
  const data = attempt(useShellData);
  const scans = createScansApi(createRequester({ baseUrl: "" }));
  return {
    start: async (selection, send) => {
      if (!client) throw unavailable();
      return startSession(
        client,
        selection.projectId ? selection : localSelection(""),
        send,
        data?.openScan ? { openScan: data.openScan, project: (id) => data.projectIndex().get(id) } : undefined,
      );
    },
    prompt: async (id, text) => {
      if (!client) throw unavailable();
      await client.session.prompt(id, { text });
    },
    navigate: (path) => navigate?.(path),
    projects: () => data?.projects() ?? [],
    roots: async () => (await scans.roots()).items ?? [],
    notify: { error: (message) => void toast.error(message), info: (message) => void toast.info(message) },
  };
}
