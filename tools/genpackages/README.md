# genpackages

Generates the provider package tables from OpenCode's
`packages/core/src/provider-packages.generated.ts`:

- `internal/core/provider/route/packages_gen.go` (`route.Packages`)
- `internal/core/provider/variant/packages_generated.go` (`generatedPackageSpecs`)

```
go run ./tools/genpackages -ref /path/to/opencode
```

Both files carry a `Code generated ... DO NOT EDIT.` header. Run it from the
repository root (or pass `-root`) after updating the OpenCode checkout.
