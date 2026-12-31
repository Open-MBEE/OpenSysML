# Syntax layer review (`internal/syntax/**`, `tests/parser`)

Reviewer: syntax area subagent. Read-only review of the tree at `0d9714d770`.
Every finding below includes a runnable reproduction under
`review/repros/syntax/` (indexed in `review/repros/syntax/README.md`), a
Reproduction/Evidence pointer, and the verification result of running it after
the audit. Reproducers are run from the repository root; Go reproducers exit `0`
when the defect is present and non-zero if it disappears.

## Findings

### 1. High — `include` reference form never checks its terminator

**Location:** `internal/syntax/parser/defusage.go:1735-1793` (the missing
`else` after the semicolon/brace switch at `1769-1789`).

**What and why it matters:** The hand-written `include <reference>` branch
parses the target, optional multiplicity, then accepts `;` or a `{...}` body,
but has no `else`. When neither terminator follows it returns silently with no
diagnostic and no error node. `include U }` is accepted clean; `include U W;`
is silently reinterpreted as `include U;` followed by a separate declaration
`W;`. Every other usage-body branch routes through `expectBodyOrEnd` /
`expectSemicolon`, so this is a false accept of malformed SysML that changes
the model.

**Reproduction/Evidence:** `go run ./review/repros/syntax/include_terminator`

```text
src: package P { use case def U; use case u { include U } }
errors: 0 []
...
src: package P { use case def U; use case def W; use case u { include U W; } }
errors: 0 []
(AST contains the include usage and a separate `Usage kind="attribute" name="W"`)
BUG REPRODUCED: malformed include accepted with no diagnostic
```

**Verification result:** Verified; command exits `0` and prints the output
above. The malformed inputs produce zero diagnostics and the second input gets
the spurious `W` declaration.

**Suggested fix:** Add the missing `else { p.expectBodyOrEnd(...) }` (or a
shared completion helper as `parseUsageBody` uses), reporting the missing
terminator and keeping the parse moving. Add negative tests for `include U }`
and `include U W;`.

---

### 2. Medium — Feature-prefix ordering is enforced only for direction parameters

**Location:** ordering check exists only in `parseDirectionOrMember`
(`internal/syntax/parser/behavior.go:320-370`); general declarations use
`parseMoreFeatureModifiers` (`internal/syntax/parser/defusage.go:1175-1365`)
which has no rank/order check. Cross-feature prefixes
(`parseCrossFeaturePrefix`, `defusage.go:464-561`) have the same gap.

**What and why it matters:** SysML `RefPrefix` fixes the modifier order
(`direction`, `derived`, `abstract`/`variation`, `constant`, `ref`), and the
parser enforces it for direction parameters (`in ref derived p : T`). The same
out-of-order prefixes on ordinary usages are accepted clean:
`ref derived part x : D;` and `constant derived attribute x;`. The same words
are therefore rejected or accepted depending on body kind and whether a
direction leads. The pilot rejects these out-of-order forms.

**Reproduction/Evidence:** `go run ./review/repros/syntax/feature_prefix_order`

```text
src: package P { part def D; ref derived part x : D; }
errors: 0 []
src: package P { part def D { constant derived attribute x; } }
errors: 0 []
src: package P { action def A { in ref derived p : T; } }
errors: 1 [ ... `derived` must come before `ref` ... ]
BUG REPRODUCED: out-of-order feature prefixes rejected on parameters but accepted on ordinary usages
```

**Verification result:** Verified; command exits `0`. (Pilot rejection fixtures
`g80-action-parameter-ref-prefix-order.sysml` and
`g81-action-parameter-modifier-order.sysml` establish the intended order; the
parser already has the message and ranks.)

**Suggested fix:** Move the prefix-order ranking into the shared modifier loop
(`parseMoreFeatureModifiers`, and cross-feature prefix parsing), driven by one
ordered prefix table, and stop duplicating it in the direction-parameter scan.
Add negative tests mirroring g80/g81 on normal usages and cross features.

---

### 3. Medium — Duplicate or misplaced visibility is silently swallowed

**Location:** `internal/syntax/parser/defusage.go:1308-1313` inside
`parseMoreFeatureModifiers`; membership visibility overwrite sites in
`parseBodyMember` (`defusage.go:3299+`, `if hasVisibility { mods.visibility = vis }`).

**What and why it matters:** `parseBodyMember`/`parseMember` consume one
visibility indicator first (`parseVisibility`), then `parseFeatureModifiers`
accepts `public`/`private`/`protected` again anywhere among the modifiers. The
second visibility is dropped or replaces the first with no diagnostic:

- `public private part x : D;` is accepted clean.
- `ref public part x : D;` (visibility after a modifier) is accepted clean.
- `public private part def D;` produces a `Membership` with public visibility
  wrapping a `Definition` whose own `Visibility` is private — inconsistent AST
  for one declaration.

The grammar allows one visibility prefix, first (`VisibilityIndicator` in
`RefPrefix`/`MemberPrefix`), and the pilot rejects a second or misplaced one.

**Reproduction/Evidence:** `go run ./review/repros/syntax/visibility_prefix`

```text
src: package P { part def D; public private part x : D; }
errors: 0 []
...
src: package P { part def D { public private attribute x; } }
errors: 0 []
accepted without diagnostic: 4/4
BUG REPRODUCED: misplaced/duplicate visibility accepted with no diagnostic
```

**Verification result:** Verified; command exits `0` and all four malformed
cases are accepted with zero diagnostics; the AST print confirms the
visibility fields are applied/inconsistent.

**Suggested fix:** Remove visibility keywords from `parseMoreFeatureModifiers`
(visibility belongs only to the leading `parseVisibility`), or diagnose any
visibility there, including repeated visibility and visibility after a
modifier. Record the single visibility in exactly one place consistently.

---

### 4. Medium — State-body `transition` dispatch diverges from `parseBodyMember`

**Location:** `internal/syntax/parser/behavior.go:2659-2668`
(`parseStateMember`) vs `internal/syntax/parser/defusage.go:3273-3297`
(`parseBodyMember`).

**What and why it matters:** `parseBodyMember` has a deliberate rule: only a
`transition` with ends is a state-machine transition; `transition t :
Signalling;` is an ordinary usage parsed by the normal declaration path
(`defusage.go:3275-3276`). `parseStateMember` intercepts every `transition`
keyword except the narrow `Identifier first` lookahead and always calls
`parseTransitionMember`. This causes:

1. `state def S { transition t : Signalling; }` is rejected with
   `a transition states its ends as ...`, while the identical declaration in
   an action body parses clean.
2. `#M transition first a then b;` in a state body takes the hash branch of
   `parseBodyMember`, becomes `Usage kind="transition"` plus a stray
   `Usage kind="succession"`, and emits `expected '{' or ';' after declaration`.
3. Named transitions have inconsistent AST shape: `transition tr first a then b;`
   returns `Membership{TransitionMember}`, while
   `transition 'tr' first a then b;` and unnamed transitions return a bare
   `TransitionMember`.

**Reproduction/Evidence:** `go run ./review/repros/syntax/transition_state_body`

```text
package P { state def S { transition t : Signalling; } }
  errors=1 [ a transition states its ends as `transition first <source> … then <target>;` ]
package P { action def A { transition t : Signalling; } }
  errors=0 []
package P { metadata def M; state def S { state a; state b; #M transition first a then b; } }
  errors=1 [ expected '{' or ';' after declaration ]
transition AST shapes: unnamed=bare TransitionMember(name="") quoted=bare TransitionMember(name="tr") plain=Membership{TransitionMember}
BUG REPRODUCED: state-body transition dispatch diverges from parseBodyMember
```

**Verification result:** Verified; command exits `0`, printing the rejected
state-body form, accepted action-body form, failing prefixed form and the
quoted/plain shape difference.

**Suggested fix:** Let `parseStateMember` delegate `transition` to the same
path as `parseBodyMember` (remove the special case, or base it on
`atTransitionEnds` and route ends-less forms to `parseBodyMember`), so one
return convention applies to named, quoted, unnamed and prefixed forms. Ensure
the hash-prefix branch checks `atTransitionEnds` before `parseDefUsage`.

---

### 5. Medium — Global-name flow shorthand is rejected

**Location:** `internal/syntax/parser/defusage.go:5079-5091`, shorthand case
`!hasOf && p.atName()` at line `5086`; `skipIdentification` recognizes the
form via `atFlowShorthand`/`endThenAt`, which handles `$::`.

**What and why it matters:** `parseFlowEnds` recognizes shorthand `x to y`
only when `p.atName()`, which excludes a global qualified name (`$::P::a`).
The earlier `atFlowShorthand()` check already recognizes `$::`, so
`flow $::P::a to $::P::b;` skips identification and then leaves the ends clause
unparsed, producing an empty flow usage followed by an error node. The
`from` spelling (`flow from $::P::a to $::P::b;`) and ordinary qualified names
(`flow P::a to P::b;`) both work, so only shorthand + `$::` fails.

**Reproduction/Evidence:** `go run ./review/repros/syntax/flow_global_name`

```text
src: package P { part a; part b; flow $::P::a to $::P::b; }
errors: 2 [ expected '{' or ';' after declaration ; expected a namespace member ]
(AST contains an empty Usage kind="flow" plus an ErrorNode)
BUG REPRODUCED: global-name flow shorthand rejected
```

**Verification result:** Verified; command exits `0` and prints two diagnostics
plus the empty flow usage/error node.

**Suggested fix:** Replace the shorthand condition with the same
`atFlowShorthand()`/`p.atName()` check used by identification, or introduce a
shared `atNameOrGlobalName()` helper and use it in `parseFlowEnds`. Add tests
for both `$::` forms and the shorthand in `.sysml`/`.kerml`.

---

### 6. Medium — Formatter drops a blank line after a `//` line comment and is not idempotent

**Location:** `internal/syntax/format/format.go:109-160` (`pendingNL` and
`trailingNewlines` interaction), `format.go:200-208` (`trailingNewlines`).

**What and why it matters:** An `SLNote` token includes its terminating newline
in its span (`lexer.scanSLNote`), so after emitting it the buffer already ends
in one newline. For following whitespace containing `k` newlines, `pendingNL`
counts only `k`, while `trailingNewlines()` already reports 1. The loop writes
until `have >= want` with `want=1` when `k==1`, so a single blank line after a
`//` comment disappears (`// c\n\npart a;` -> `// c\npart a;`). With two blank
lines the first format keeps one blank line (`want=2`, writes one more), but
formatting that output again sees `pendingNL==1` and removes it. The formatter
both loses author layout and violates its own idempotence expectation
(`Source(Source(x)) != Source(x)`); the safety net only checks the token
stream.

**Reproduction/Evidence:** `go run ./review/repros/syntax/format_line_comment_blank`

```text
single-blank src="package P {\n// c\n\npart a;\n}\n"
  out="package P {\n    // c\n    part a;\n}\n" (expected a blank line after // c)
double-blank src="package P {\n// c\n\n\npart a;\n}\n"
  out1="package P {\n    // c\n\n    part a;\n}\n"
  out2="package P {\n    // c\n    part a;\n}\n"
lostBlank=true nonIdempotent=true errs=<nil>,<nil>,<nil>
BUG REPRODUCED: blank line after a // comment is dropped and formatting is not idempotent
```

**Verification result:** Verified; command exits `0`; both the single-blank
loss and the double-blank non-idempotence are observed.

**Suggested fix:** Account for newlines already present at the buffer end
(e.g. compute desired total line breaks as `min(trailingNewlines()+pendingNL,
2)` when `pendingNL > 0`, or exclude the line-comment terminator from
`trailingNewlines` and count it explicitly). Add tests for one and two blank
lines after a line comment and assert `Source(Source(x)) == Source(x)`.

---

### 7. Medium — Bare CR line endings are ignored by `LineIndex` and destroyed by the formatter

**Location:** `internal/syntax/source/lineindex.go:26-35` (`NewLineIndex`
counts only `'\n'`) and `:71-87` (`Splice` counts only `'\n'`);
`internal/syntax/format/format.go:114-122` (whitespace newlines counted with
`strings.Count(text, "\n")`); `source/comment.go:108-111` documents KerML line
terminators as `\r\n`, `\r` or `\n`.

**What and why it matters:** `source.CommentBody`/`CommentProse` explicitly
support bare CR as a line terminator, but `LineIndex` and the formatter do
not. For a CR-only file, `PosAt` reports every token on line 1, so all
parser/semantic diagnostics, quick-fix indentation and LSP positions are
wrong; the default formatter treats the CRs as same-line whitespace and joins
all lines into one. `DominantNewline` only counts LF/CRLF.

**Reproduction/Evidence:** `go run ./review/repros/syntax/cr_line_endings`

```text
PosAt(end)={Line:1 Col:27} (want line 4)
format="package P { part def A; }\n" err=<nil>
BUG REPRODUCED: bare CR line terminators are not counted by LineIndex and are collapsed by the formatter
```

**Verification result:** Verified; command exits `0`; `PosAt` reports line 1
instead of line 4 and the formatted output is one line.

**Suggested fix:** Treat lone `\r` (not followed by `\n`) as a line break in
`NewLineIndex`, `Splice`, `format` whitespace accounting and
`DominantNewline` (or normalize consistently at input boundaries). Add tests
for CR-only sources in `source`, `lexer`, `format` and diagnostics.

---

### 8. Medium — Corrupt pack stream causes large allocation amplification in `astcodec.Decoder.Allocate`

**Location:** `internal/syntax/ast/astcodec/codec.go:244-263` (`Allocate` sums
76 per-kind counts and allocates all node slices before validating the fields
section); `internal/syntax/pack/pack.go:279-310` (`Reader.Len` checks each
length against bytes left across *all* streams with `holds`, without
accounting for prior lengths or reserving bytes for elements).

**What and why it matters:** A tiny pack stream can claim large counts for
every one of 76 node kinds. Each `Len()` individually satisfies `holds(v)`
because the same bytes on other streams are counted again for every call.
`Allocate` then builds the node table for the sum of all counts (each node is
a concrete AST struct) before `Fill` discovers the fields section is empty. A
20,251-byte stream allocates ~231.6 MB (11,435x) before returning an error.
Pack records are read from workspace/snapshot files, so a corrupt or hostile
record can exhaust memory before corruption is reported.

**Reproduction/Evidence:** `go run ./review/repros/syntax/astcodec_amplification`

```text
input bytes: 20251
Allocate err: <nil>
allocated: 231.6 MB (11435x input)
BUG REPRODUCED: corrupt node counts allocate far more than the input before the field section is validated
```

**Verification result:** Verified; command exits `0` and reports ~231.6 MB
allocated from 20,251 input bytes, with `Allocate` returning no error.

**Suggested fix:** Validate the total node count against the bytes actually
available in the field section before allocating (each node requires at least
one byte of field data; in practice a per-kind minimum is much larger). Make
`pack.Reader.Len`/`holds` account for cumulative consumption (or bound a
single stream's length by its own remaining bytes where the encoding
guarantees it), and reject counts whose sum overflows or exceeds a sane cap.
Add a malformed-stream test asserting an error before large allocation.

---

### 9. Low — Parenthesized single expression loses its leading trivia

**Location:** `internal/syntax/parser/expr.go:482-515`
(`parseParenOrSequence` returns `elems[0]`) combined with `parseBase`
`setBase` at `expr.go:365-374` and the `LParen` case at `expr.go:417-418`.

**What and why it matters:** The inner expression is parsed and acquires its
leading comment/note trivia from `p.takeTrivia()` inside its own `parseBase`.
The outer `parseBase` then calls `setBase` on the node returned by
`parseParenOrSequence`, overwriting `LeadingTrivia` with the outer (normally
empty) trivia. A regular comment between `(` and the expression is lost from
the AST even though comments elsewhere (and after backtracking, as covered by
`TestConnectorFirstEndMissingKeepsTrivia`) are preserved as trivia.

**Reproduction/Evidence:** `go run ./review/repros/syntax/paren_trivia`

```text
src: package P { attribute x = ( /* keep */ a ); attribute a; }
expression: *ast.FeatureReference leadingTrivia=[]
BUG REPRODUCED: trivia between '(' and the expression was dropped
```

**Verification result:** Verified; command exits `0` and shows empty leading
trivia on the parenthesized expression.

**Suggested fix:** In `parseParenOrSequence`, do not let the outer `setBase`
overwrite existing leading trivia: merge trivia (outer + inner) or have
`setBase` prepend rather than replace when the node already has leading trivia
(check the same for other `parseBase` wrappers that reuse a child node). Add
tests for `( /* c */ a )` and nested parens.

---

### 10. Low — `source.QualifiedNameSegments` accepts malformed unquoted names

**Location:** `internal/syntax/source/name.go:181-193` (`readName`).

**What and why it matters:** `readName` accepts any non-empty text containing
no `'` as a bare segment up to `::` without checking `IsIdentifier`/keyword
rules. Given the function's contract (“reads a qualified name back into its
names … false for malformed text”), it accepts `"a b"`, `"1x"`, `"a/b"`, and
`"Foo::Bar Baz"` as valid; `MetadataPathSegments("Foo::Bar Baz")` returns a
feature name containing a space. `MemberPathSegments` uses the stricter
`readBasicOrQuotedName`, so the two notation readers disagree.

**Reproduction/Evidence:** `go run ./review/repros/syntax/qualified_name_segments`

```text
QualifiedNameSegments("a b") = ["a b"], true
QualifiedNameSegments("1x") = ["1x"], true
QualifiedNameSegments("a/b") = ["a/b"], true
QualifiedNameSegments("Foo::Bar Baz") = ["Foo" "Bar Baz"], true
BUG REPRODUCED: malformed qualified name accepted as ["a b"]
```

**Verification result:** Verified; command exits `0` and prints all four
malformed inputs accepted with `true`.

**Suggested fix:** Validate bare segments in `readName` with the same rule as
`readBasicOrQuotedName` (basic identifier and not a keyword, or quoted
unrestricted name), and add malformed cases to `name_test.go`. Check existing
callers that may pass non-notation text to this helper.

---

### 11. Medium (suspected spec gap) — Named `transition` short names are rejected

**Location:** `internal/syntax/parser/behavior.go:3278-3287`
(`parseTransitionMember` reads only `NameSegment`, and only if followed by
`first`); `internal/syntax/parser/defusage.go:5129-5146` (`atTransitionEnds`
lookahead only accepts `Identifier`/`UnrestrictedName` before `first`);
`internal/syntax/ast/behavior.go:781-785` (`TransitionMember` has no field for
a short name).

**What and why it matters:** `transition <t> tr first a then b;` — a named
transition using SysML `Identification`'s short-name form — is rejected with
`expected the target of the transition after 'then'` and a follow-on
`expected a body member`. The parser accepts quoted names and plain
identifiers; to support the short-name form `TransitionMember` also needs a
short name/span for symbol identity. Whether the pinned `TransitionUsage`
production admits short names follows from its use of Identification, so this
is marked suspected.

**Reproduction/Evidence:** `go run ./review/repros/syntax/transition_short_name`

```text
src: package P { state def S { state a; state b; transition <t> tr first a then b; } }
errors: 2 [ expected the target of the transition after 'then' ; expected a body member ]
BUG REPRODUCED: transition short name rejected
```

**Verification result:** Verified parser behavior (command exits `0`, two
diagnostics); specification permissibility is suspected pending grammar check.

**Suggested fix:** Parse a transition's declaration with the same
`Identification` helper as other usages (including short name), teach
`atTransitionEnds` to skip `<short>` + optional name before `first`, and add
`ShortName`/`ShortNameSpan` to `TransitionMember` (updating the codec and
consumers) so symbol naming and duplicate detection see it.

---

### 12. Low — `internal/syntax/nsmerge` has no tests

**Location:** `internal/syntax/nsmerge/nsmerge.go` (entire 484-line package:
`declOf`, `MergeEdits`, `Apply`, `memberCut`, `insertion`, etc.).

**What and why it matters:** The package performs byte-offset source text
surgery used by the REPL and gRPC recording (`MergeEdits`/`Apply` rewrite
member spans, carry leading trivia, cut members with line ownership and lay
out insertions). It has zero `*_test.go` files; only frontend integration paths
exercise it indirectly, so boundary cases (same-line members, CRLF, nested
namespace merges, overlapping edits) have no direct contract tests.

**Reproduction/Evidence:** `bash review/repros/syntax/nsmerge_no_tests/check.sh`

```text
internal/syntax/nsmerge implementation files:
internal/syntax/nsmerge/nsmerge.go
test files under internal/syntax/nsmerge: 0
?   	github.com/Open-MBEE/OpenSysML/internal/syntax/nsmerge	[no test files]
OBSERVATION REPRODUCED: nsmerge has no tests (go test reports [no test files])
```

**Verification result:** Verified at this commit; script exits `0` and `go test`
reports `[no test files]`.

**Suggested fix:** Add a package test suite covering `SoleNamespace`, `Named`,
`MergeEdits` (replacement, nested merge, empty-body clear, trivia carry),
`Apply` (multiple edits/insertions, overlapping ranges), and CRLF/same-line
member cutting, with round-trip idempotence and parse-clean assertions.

---

### 13. Low — Stale debug-style parser tests remain committed

**Location:** `internal/syntax/parser/test_chains_test.go`,
`test_connection_debug_test.go`, `test_connection_simple_test.go`,
`test_succession_first_test.go`, `test_task54_debug_test.go`,
`test_task54_test.go`.

**What and why it matters:** These are leftover exploratory harnesses rather
than focused tests: `test_connection_debug_test.go` and
`test_task54_debug_test.go` log context snippets on failure, `test_task54_test.go`
duplicates cases already in `test_connection_simple_test.go`/`negative_test.go`,
and `test_chains_test.go` checks relationships only inside `if len(file.Members)
> 0`, so it can pass vacuously. They clutter the parser package, make test
intent unclear, and some assertions are weaker than the rest of the suite.

**Reproduction/Evidence:** `bash review/repros/syntax/stale_debug_tests/check.sh`

```text
present: internal/syntax/parser/test_chains_test.go
...
files named debug/simple/old-task harnesses: 6 present, 0 missing
internal/syntax/parser/test_connection_debug_test.go:29: t.Logf("  Context: %q", ...)
internal/syntax/parser/test_task54_debug_test.go:18: t.Logf("Offset %d: %s", ...)
OBSERVATION REPRODUCED: leftover debug-style parser test files remain committed
```

**Verification result:** Verified; script exits `0` with all six files present
and debug logging lines observed.

**Suggested fix:** Delete the redundant debug harnesses or fold their unique
cases into focused table tests (negative/golden tests) with unconditional
assertions; remove leftover `t.Logf` context helpers and commented debug code.

---

### 14. Low — Missing negative regression coverage for confirmed defects

**Location:** `internal/syntax/parser/*_test.go`, `internal/syntax/format/*_test.go`,
`internal/syntax/source/name_test.go`, `tests/parser/testdata/parse`.

**What and why it matters:** Findings 1–11 are not locked by any direct test
fixture or assertion. A future parser/formatter change can reintroduce any of
them without a test failing. This matters because several sit in hand-written
special-case branches that existing broad tests do not reach with malformed
input.

**Reproduction/Evidence:** `bash review/repros/syntax/missing_negative_coverage/check.sh`

```text
--- no test fixture or test assertion for: include U W
    (0 matches)
...
--- no test fixture or test assertion for: transition t : Signalling
    (0 matches)
OBSERVATION REPRODUCED: the confirmed defects have no direct regression fixture in the syntax tests
```

**Verification result:** Verified; script exits `0` and reports zero matches for
each listed defect pattern in parser/formatter/source tests and
`tests/parser/testdata`.

**Suggested fix:** Add the negative/golden cases listed in each finding's fix
above, including formatter idempotence (blank line after `//`), CR line-ending
positions, malformed qualified-name refusal, `include` terminator recovery,
visibility/prefix-order rejection, global flow shorthand, transition short
names/state-body dispatch, and AST/trivia preservation.

---

### 15. Low — `ast.Dump` omits parser-assigned fields, weakening golden coverage

**Location:** `internal/syntax/ast/dump.go:349-365` (`Definition`) and the
`Usage` dump around `371-430`.

**What and why it matters:** `ast.Dump` is the comparator for every golden test
under `tests/parser/testdata/parse`. It does not print several fields the
parser sets or can assign: for `Definition` it omits `Visibility`, `IsConstant`,
`IsEvent`, `HasDefKeyword`, `Keyword`; for `Usage` it omits `Visibility`,
`IsAccept`, `IsBodyParameter`, `Terminates` and others. Two ASTs differing only
in those fields render identically, so a parser regression changing them would
pass the golden suite.

**Reproduction/Evidence:** `go run ./review/repros/syntax/dump_missing_fields`

```text
a: Visibility=1 IsConstant=true IsEvent=true HasDefKeyword=true Keyword="part"
b: Visibility=2 IsConstant=false IsEvent=false HasDefKeyword=false Keyword=""
Dump(a) = "(Definition kind=\"part\" abstract=false variation=false name=\"D\")"
Dump(b) = "(Definition kind=\"part\" abstract=false variation=false name=\"D\")"
equal = true
BUG REPRODUCED: ast.Dump omits fields that differ between the two definitions
```

**Verification result:** Verified; command exits `0` and shows identical dumps
for definitions with differing visibility/constant/event/keyword fields.

**Suggested fix:** Render the remaining parser-assigned flags in `Dump`
(at least those fields) or add direct field assertions/goldens; keep dump
compact by emitting only non-default flags where preferred.

---

### 16. Low — Reusing `astcodec.Encoder` retains the previous tree's node table

**Location:** `internal/syntax/ast/astcodec/codec.go:18-65` (`Encoder.Encode`
never resets `ids`, `byKind`, `err`) and `:77-96` (`node` consults stale
`e.ids`).

**What and why it matters:** `Encoder` is an exported type and its docs do not
declare it one-shot. Calling `Encode(root1)` then `Encode(root2)` with the
same encoder/writer leaves `root1`'s nodes in `byKind`/`ids`, so the second
table contains both trees (verified second table has 10 nodes where a fresh
encoder for `root2` has 5). This wastes space, changes node IDs and can expose
stale nodes to a decoder.

**Reproduction/Evidence:** `go run ./review/repros/syntax/encoder_reuse`

```text
reused Encoder second-table node count: 10
fresh Encoder second-table node count:  5
expected fresh count == len(Reachable(root2)): 5
BUG REPRODUCED: reusing astcodec.Encoder retains the first tree's nodes in the second table
```

**Verification result:** Verified; command exits `0` after decoding both tables
from the same stream and comparing counts.

**Suggested fix:** Reset `ids`, `byKind` and `err` at the start of `Encode` (or
document/enforce one-shot use with an error), and add a test encoding two
independent roots with one encoder.

---

## Coverage summary

### Examined

- `internal/syntax/lexer/**`: scanner loops, comments/notes, quoted
  strings/escapes, numbers, keyword tables, contextual words.
- `internal/syntax/parser/**`: recursive-descent entry points, backtracking
  checkpoints/trivia replay, token window compaction, language-specific keyword
  handling (`Scanner`), `expr.go`, `namespace.go`, `defusage.go`,
  `behavior.go`, `succession.go`, `notation.go`, recovery paths, diagnostics,
  quick fixes and syntax-error wrapper.
- `internal/syntax/ast/**` and `astcodec/**`: node helpers, name
  rendering/parsing, `ExprPrinter`, `Dump`, `Inspect`, codec allocate/fill.
- `internal/syntax/source/**`: spans, line index and splice, comments,
  escapes, string/name text helpers.
- `internal/syntax/format/**`: layout token classifier, indentation, newline
  handling, token-stream safety net.
- `internal/syntax/pack/**`: varint streams, section reader, string table,
  arena.
- `internal/syntax/nsmerge/**`, `semtok/**`, `diag/**`.
- Tests and fixtures under `tests/parser`, parser/Syntax unit tests, and
  related hygiene/perf shape (size cap, existing benchmark).

### Commands run

- `go test ./internal/syntax/... ./tests/parser/...` — all packages passed.
- `go vet ./internal/syntax/... ./tests/parser/...` — clean.
- `gofmt -l internal/syntax tests/parser` — empty.
- `go test -race ./internal/syntax/... ./tests/parser/...` — environment
  toolchain could not link the race runtime (`__tsan_*` symbols missing); not a
  test failure in this tree.
- Temporary probes (removed after use) fuzzed: 70k+ token-soup / byte inputs
  through parser, `ast.Dump`, `format.Source` (both option sets) and AST codec
  round-trip; 20k mutated/random pack streams through `pack.NewReader` +
  `astcodec.Decoder`; 20k random token/span cases through `semtok.Encode`;
  200k random token streams through the formatter for idempotence; nested
  parentheses/calls/members up to 64k deep for stack/performance; and a
  reflection walk asserting no nil/typed-nil AST children across 100k parses.
  No panics or hangs were found in those probes.
- All 16 reproducers under `review/repros/syntax/` were run during this audit;
  each exited `0` with the expected failing/wrong output quoted above.

### Positive observations

- Parser never-fails contract held under all fuzzing: malformed tokens always
  produced a tree and diagnostics, never a panic; timeout/progress guards are
  present in most body loops.
- Lexer number/name/string escape handling is well-tested and the escape table
  is centralized; comment body round-trip fuzzing is a good pattern.
- Backtracking state/trivia restoration and token-window compaction have
  focused tests and behaved correctly under fuzzing; `ast.ExprPrinter` and
  `ExprPrinter` precedence round trips are well covered.
- Formatter token-stream safety net (`ErrNotIdempotent`) is a sound guard;
  CRLF/LF handling and literal preservation have good tests.
- `go vet`/`gofmt` clean; no panic in parser/semtok/lexer paths exercised.
