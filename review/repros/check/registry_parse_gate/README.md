# Registry.Run does not gate document-scoped passes on parse diagnostics it carries

Run (expected to FAIL while the defect exists):

    go test ./review/repros/check/registry_parse_gate -v

`Registry.Run` (`internal/check/passes/registry.go:50-60`) seeds
`byLevel[LevelSyntax]` from `ctx.ParseDiagnostics`, but leaves `failed=false`;
a custom registry without `SyntaxPass` therefore runs document-scoped
higher-tier passes despite blocking parse errors, contrary to the tier contract
(`internal/check/passes/pass.go:15-19` and `registry.go:44-50`). `DefaultRegistry`
includes `SyntaxPass`, so production `Analyze` is unaffected.

Expected failing output:

    diagnostic: late: ran despite parse error
    document-scoped LevelType pass ran despite blocking parse errors on the context (no SyntaxPass registered): [{Severity:error Span:{Offset:0 Len:0} Message:ran despite parse error Code: Source:late Fixes:[] Notation:false}]
