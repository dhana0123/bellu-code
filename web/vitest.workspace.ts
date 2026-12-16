import { defineWorkspace } from "vitest/config";

// One project per package; each package carries its own vitest/vite config.
export default defineWorkspace(["packages/*"]);
