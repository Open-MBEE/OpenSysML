# Syntax-layer reproducers

Run each from the repository root. Go programs exit `0` when the defect is
reproduced and print `BUG REPRODUCED:`; they exit non-zero if it no longer
reproduces. Shell scripts print `OBSERVATION REPRODUCED:` and exit `0` when the
observed state is present.

| Directory | Run | Expected wrong output |
|---|---|---|
| `include_terminator` | `go run ./review/repros/syntax/include_terminator` | `malformed include accepted with no diagnostic`; `include U W;` yields a second `Usage kind="attribute" name="W"` |
| `visibility_prefix` | `go run ./review/repros/syntax/visibility_prefix` | `accepted without diagnostic: 4/4`; `public private part x` parses with zero errors |
| `feature_prefix_order` | `go run ./review/repros/syntax/feature_prefix_order` | `ref derived part x` and `constant derived attribute x` have `errors: 0`, while the direction-parameter control reports the order error |
| `flow_global_name` | `go run ./review/repros/syntax/flow_global_name` | `errors: 2` on `flow $::P::a to $::P::b;` with an empty flow usage and an `ErrorNode` |
| `paren_trivia` | `go run ./review/repros/syntax/paren_trivia` | `expression: *ast.FeatureReference leadingTrivia=[]` for `( /* keep */ a )` |
| `format_line_comment_blank` | `go run ./review/repros/syntax/format_line_comment_blank` | `lostBlank=true nonIdempotent=true`; a blank line after `// c` disappears and a second format differs |
| `cr_line_endings` | `go run ./review/repros/syntax/cr_line_endings` | `PosAt(end)={Line:1 Col:27} (want line 4)` and `format="package P { part def A; }\n"` |
| `astcodec_amplification` | `go run ./review/repros/syntax/astcodec_amplification` | `input bytes: 20251`, `allocated: ~231 MB (~11400x input)` with `Allocate err: <nil>` |
| `qualified_name_segments` | `go run ./review/repros/syntax/qualified_name_segments` | `QualifiedNameSegments("a b") = ["a b"], true` (also `1x`, `a/b`, `Foo::Bar Baz`) |
| `transition_state_body` | `go run ./review/repros/syntax/transition_state_body` | state body rejects `transition t : Signalling;`, action body accepts it, `#M transition` errors, and AST shape differs: `unnamed=bare ... quoted=bare ... plain=Membership{...}` |
| `transition_short_name` | `go run ./review/repros/syntax/transition_short_name` | `errors: 2` for `transition <t> tr first a then b;` |
| `nsmerge_no_tests` | `bash review/repros/syntax/nsmerge_no_tests/check.sh` | `test files under internal/syntax/nsmerge: 0` and `[no test files]` |
| `stale_debug_tests` | `bash review/repros/syntax/stale_debug_tests/check.sh` | six old `test_*` harness files present; `t.Logf("  Context: ...")` debug occurrences |
| `missing_negative_coverage` | `bash review/repros/syntax/missing_negative_coverage/check.sh` | `(0 matches)` for each of the listed defect patterns |
| `dump_missing_fields` | `go run ./review/repros/syntax/dump_missing_fields` | `equal = true`: `ast.Dump` identical though `Visibility`, `IsConstant`, `IsEvent`, `HasDefKeyword`, `Keyword` differ |
| `encoder_reuse` | `go run ./review/repros/syntax/encoder_reuse` | `reused Encoder second-table node count: 10` vs `fresh ...: 5` |

The shell scripts must be run with `bash` or after `chmod +x`; they change to the
repository root themselves.
