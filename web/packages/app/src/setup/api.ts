import { createOperations, createRequester } from "@bellucode/client";
import type { SetupApi } from "./state";
import type { SetupStatus } from "./logic";

type Operations = ReturnType<typeof createOperations>;

/**
 * Adapts the generated setup operations to SetupApi.
 * The generated SetupStatus types `intel.state` and `source.kind` as plain strings; logic.ts keeps the narrower
 * unions the Go server guarantees, so the status is narrowed here once.
 */
export function setupApiFrom(ops: Pick<Operations, "setup">): SetupApi {
  return {
    status: async () => (await ops.setup.status()) as SetupStatus,
    finish: () => ops.setup.finish(),
    skipIntel: () => ops.setup.intel.skip(),
    dismiss: () => ops.setup.dismiss(),
  };
}

/** Empty base URL: requests are relative to the page origin, so forwarded ports work. */
export const defaultSetupApi = (): SetupApi => setupApiFrom(createOperations(createRequester({ baseUrl: "" })));
