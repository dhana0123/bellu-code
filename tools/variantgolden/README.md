# variantgolden

Generates golden fixtures from OpenCode's `Variant.resolve` and `GeminiJsonSchema.normalize`.

```
cd opencode-ref && bun install
cd packages/core
bun /path/to/bellu-code-next/tools/variantgolden/gen.ts /path/to/bellu-code-next
```

Writes `internal/core/provider/variant/testdata/opencode_variants.json` and
`internal/core/provider/google/testdata/opencode_schema.json`. Set `OPENCODE_REF` to use a checkout other than the one above cwd.
Name the OpenCode commit in the commit message when regenerating. `go test` reads the files and needs neither bun nor network.
