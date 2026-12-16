# Dependency report

OpenCode-named dependencies present in the Reference_Repo manifests, one entry each.
`tools/namecheck/reference-deps.txt` is the source list; `go run ./tools/namecheck`
fails when an entry is missing or incomplete.

Columns: dependency, Reference_Repo dependent, replacement or `dropped`, reason (required when dropped).

| Dependency | Reference_Repo dependent | Replacement | Reason |
|---|---|---|---|
| `@brendonovich/vite-plugin-opencode` | `@bellucode/desktop` (`packages/desktop/package.json`, devDependency; root `package.json` `patchedDependencies` and `patches/` carry its patch) | dropped | Dev-only element picker for the desktop Vite build. No Main_Screen calls it at runtime; the New_Project no longer provides the in-dev click-to-source picker. |
| `@textjs/opencode` | `@bellucode/site` (`services/site/package.json`) | dropped | Declared in the site manifest but imported by no source file. The site is not part of the New_Project and no Main_Screen uses it. |
| `@opencode-ai/client` | `@brendonovich/vite-plugin-opencode` (transitive, `bun.lock`) | dropped | Pulled in only by the dropped Vite picker plugin. No Main_Screen uses it. |
| `@opencode-ai/protocol` | `@opencode-ai/client` (transitive, `bun.lock`) | dropped | Pulled in only through the dropped picker plugin. No Main_Screen uses it. |
| `@opencode-ai/schema` | `@opencode-ai/client`, `@opencode-ai/protocol` (transitive, `bun.lock`) | dropped | Pulled in only through the dropped picker plugin. No Main_Screen uses it. |
