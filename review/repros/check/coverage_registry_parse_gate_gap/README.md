# Coverage gap: no registry test runs a document-scoped pass with parse diagnostics and a registry lacking SyntaxPass

Run:

    ./review/repros/check/coverage_registry_parse_gate_gap/check.sh

`registry_test.go` covers a registered syntax pass error, an element-scoped pass
after parse failure, and same-level non-skipping, but never a custom
`NewRegistry()` containing a document-scoped pass at `LevelType` with blocking
`ctx.ParseDiagnostics` and no `SyntaxPass`. The missed defect is reproduced by
`../registry_parse_gate` (expected to fail).
