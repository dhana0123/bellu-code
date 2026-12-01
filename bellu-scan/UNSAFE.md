# Unsafe code register

The workspace denies `unsafe_code` (see `[workspace.lints.rust]` in
`Cargo.toml`). A module may use `unsafe` only if it is listed below with a
review note: the reason, the invariants the code relies on, and the reviewer.

| Module | Reason | Invariants | Reviewed by |
| ------ | ------ | ---------- | ----------- |

No modules are listed. bellu-scan currently contains no `unsafe` code.
