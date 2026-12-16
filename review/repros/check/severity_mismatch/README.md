# Severity mismatches between emitters and the diagnostic registry

Run each reproducer separately (each is expected to FAIL while the defect exists):

    go test ./review/repros/check/severity_mismatch -run TestSuccessionOrderCycleSeverityMismatch -v
    go test ./review/repros/check/severity_mismatch -run TestInvocationAmbiguousSeverityMismatch -v

- `TestSuccessionOrderCycleSeverityMismatch` analyzes a legal cyclic succession
  model. `behavior_order.go:54-58` emits `succession-order-cycle` as a warning,
  while `codes.Lookup("succession-order-cycle")` (`table_constraint.go:797`)
  and `docs/reference/diagnostics.md:1049` say error.
  Expected failing output:
  `succession-order-cycle: emitted warning but registry/documentation says error`.

- `TestInvocationAmbiguousSeverityMismatch` analyzes a genuine overload tie.
  `typecheck_expr.go:970` emits `invocation-ambiguous` as an error, while
  `table_type.go:115` and `docs/reference/diagnostics.md:518` say warning (the
  entry's contract in `codes.go:58-61` says a code emitted at both severities is
  listed at the more severe).
  Expected failing output:
  `invocation-ambiguous: emitted error but registry/documentation says warning`.
