#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../../.."
echo "1) Parse failure test registers only an element-scoped subject pass, never a document-scoped pass:"
sed -n '115,123p' internal/check/passes/registry_test.go
echo
echo "2) Skip-higher-level test registers a SyntaxPass stub rather than relying on ctx.ParseDiagnostics:"
sed -n '36,47p' internal/check/passes/registry_test.go
echo
echo "3) NewRegistry cases in registry_test.go (none combines non-nil ParseDiagnostics with a document-scoped LevelType+ pass):"
grep -n "NewRegistry" internal/check/passes/registry_test.go
echo
echo "4) The missed defect is reproduced by review/repros/check/registry_parse_gate (fails as expected)."
