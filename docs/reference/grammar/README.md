# Grammar Reference

**This directory does not contain grammar files.** The parser in `internal/syntax/parser/` is hand-written recursive descent.

## OMG Grammar Reference

For reference, the official Xtext grammar files from OMG are available at:

**KerML Grammar:**
- https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation/blob/master/org.omg.kerml.xtext/src/org/omg/kerml/xtext/KerML.xtext

**SysML v2 Grammar:**
- https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation/blob/master/org.omg.sysml.xtext/src/org/omg/sysml/xtext/SysML.xtext

These files are licensed under the Eclipse Public License 2.0 (EPL-2.0), so they are not included in this repository. When you need them, `./scripts/download-pilot-grammars.sh` fetches them at the pinned release into `build/pilot-grammars/`.

[grammar-coverage.md](../../project/grammar-coverage.md) reports which grammar productions the project's test inputs exercise. It measures whether an input for each production is present, not whether the parser code for it ran.

## Conformance Audit

The OpenSysML extensions outside state machines are the indexed connector end (`connect s.y#(1) to k.u`, one element of a collection-valued feature as an end — see the audit's extension table and [spec-compliance.md](https://runtime.opensysml.org/project/spec-compliance/#structural-interface-and-analysis-notation-sysml-v2-712-ports-82214-interfaces-82219-analysis-cases-839-occurrences)) and the view-body `frame` and `expose` members.

[conformance-audit.md](conformance-audit.md) goes through every keyword and construct OpenSysML accepts and sorts it into one of three groups: standard notation (accepted silently), OpenSysML extensions (accepted with a `nonstandard-notation` warning), and KerML notation used in a `.sysml` file (reported as `kerml-notation`: an error for `namespace` and for a declaration keyword only KerML spells, a warning for the rest). Each entry cites the `file:line` in the pinned OMG grammar that justifies it.

## State Machine Notation Beyond the OMG Grammar

The OMG textual notation covers state definitions and usages, `entry`/`do`/`exit`
subactions, and transitions (`SysML.xtext`, `StateDefinition` through `TransitionUsage`,
near the `/* STATES */` section). That is all it says about state machines: there
is no production for any kind of pseudostate, and none for event deferral.
Some of these concepts do have semantics in the bundled KerML semantic
library or the Systems Library, and where they do, that library is the governing reference.
For the rest we cite UML 2.5.1 §14.2.3.4 (Pseudostates), but UML's notation for them is
diagrammatic, so there is no textual syntax to borrow.

OpenSysML covers the pseudostates with metadata definitions in its bundled
`StateMachines` library package: a pseudostate is an ordinary state usage
carrying a metadata annotation. Writing `private import StateMachines::*;` brings the annotation
names into scope. These are standard SysML v2 spellings — a metadata usage is
ordinary notation — and produce no diagnostic:

| Form | Meaning | Semantic reference |
|------|---------|-------------|
| `#choice state <name>;` | dynamic conditional branch | KerML `ControlPerformances::DecisionPerformance` — selects one of the successions leaving it, `outgoingHBLink: HappensBefore[1]` |
| `#junction state <name>;` | static branch/merge | KerML `DecisionPerformance::outgoingHBLink[1]` / `MergePerformance::incomingHBLink[1]` |
| `fork <name>;` | parallel split | UML `fork` pseudostate (a state-body fork has no SysML v2 or KerML counterpart; the action-level one is `Actions::ForkAction`) |
| `join <name>;` | parallel synchronization | UML `join` pseudostate (a state-body join has no SysML v2 or KerML counterpart; the action-level one is `Actions::JoinAction`) |
| `#shallowHistory state <name>;` | shallow history (UML `H`) | UML `shallowHistory` pseudostate |
| `#deepHistory state <name>;` | deep history (UML `H*`) | UML `deepHistory` pseudostate |

The earlier OpenSysML-only keyword spellings — `choice <name>;`,
`junction <name>;`, `history <name>;` / `shallow history <name>;` and
`deep history <name>;` — still parse, each lowering to exactly what the
metadata spelling lowers to, but they are deprecated: every one is a
`nonstandard-notation` warning whose message names the metadata replacement,
with a quick-fix that rewrites the member and adds the import. Under
`-strict` the warnings are errors.

**Removed:** `defer <event> [, <event>]*;`, a state member that named the events the state
retained while active, was an OpenSysML extension and is no longer notation. `defer` is an
ordinary name (`state defer;`, `attribute defer : Real;`, `defer.x`), and a legacy `defer` member
is one `defer-notation-removed` parse error in either conformance mode. A deferred signal is
modelled in standard SysML v2 instead: an ordered buffer (`item deferred : Sig[*] ordered;`), a
do action whose accept loop keeps each occurrence while the state is active, and an exit action
that sends each kept occurrence to `self` — the encoding the SysML v1 migrator writes, described
with its limits in [sysml-v1-migration.md § Deferred signals](../sysml-v1-migration.md#deferred-signals).
It does not recreate the removed extension's priority of a deferring substate over a transition
of an enclosing state or a sibling region (a transition that is enabled fires), does not order the
replay of different signals against each other, and cannot defer an operation call.

The action-level `fork` and `join` control nodes are SysML v2's `Actions::ForkAction`
and `JoinAction`. The library gives them no behavior of their own (a
`ControlAction` has "no inherent behavior"); their effect "results from requiring that the target
[respectively source] multiplicity of all outgoing [incoming] succession
connectors be 1..1".

Notes:

- `fork` and `join` are the exception in the table above. Both are action node
  literals that a state body already admits (`SysML.xtext:1684`, `:1678`, `:1761-1763`), so
  they count as standard and are not warned about.
- None of `choice`, `decision`, `deep`, `done`, `final`, `history`,
  `initial`, `junction` or `shallow` is a reserved word. None of them appears as a literal
  in the pinned grammars, so they remain ordinary names and are recognized only in the
  positions where the notation above needs them.
- `on` and `var` are **not** reserved, for the same reason and on the
  pilot implementation's authority: `on` is not a literal in any of its grammars,
  and `var` appears only in `KerML.xtext`'s `BasicFeaturePrefix` (`isVariable ?= 'var'`).
  So `state on { … }`, `then on;` (the OMG training corpus writes both) and
  `attribute var : Integer;` all declare and name features, while `var` before a
  kind keyword (`var feature x`, `var attribute total : Integer;`) still marks a
  variable feature. `var` without a kind keyword is not supported and is
  reported. See [pilot-differential.md](../../project/pilot-differential.md).
- A `choice` reads its outgoing guards on arrival, after the effect of the transition
  into it has run, so `transition first idle do assign x := 1 then pick; transition first
  pick if x == 1 then seen;` reaches `seen`; several holding is a reported choice point,
  none holding is a runtime error naming the choice. A `junction` reads its guards before the
  transition into it fires, so its branch cannot depend on that transition's effect, and a
  junction with no holding guard leaves the transition not enabled. On a chain, each
  pseudostate follows its own rule at the point the route reaches it.
- A `history` (shallow or deep) with no recorded configuration takes its own outgoing
  transition when it has one and otherwise performs the owning state's ordinary entry — its
  `entry; then <state>;` — as a first entry would; an owner with neither is a runtime error. A
  region left through `done` records no history, so a history into it is such an entry.
- A transition without a source part (`accept go then s;`, `if c then s;`, `then s;`,
  `transition if c then s;`) is parsed with no source; the state declared before it in
  the same body is its source (SysML v2 §7.18.3, `TargetTransitionUsage`), derived by
  `ast.ImplicitTransitionSource` for validation and lowering. It is a member of the body
  that declares that state, written after it — the pilot's grammar does not accept it
  inside the state's own body — and one written first in its body or after a member that
  is not a state is reported.
- The same shorthand written right after the body's entry action (`entry; then s;`,
  `entry; if c then s;`, `entry action boot { … } if c then s;`) is an entry transition
  (SysML v2 §7.18.3, `EntryTransitionMember`), naming a state the body starts in. It
  carries a guard at most; `lower.ToStateGraph` reports one with a trigger or an effect,
  or whose target is not a state, as does the constraint tier.
- Unreserved does not mean invisible to editors. `lexer.ContextualWords(kind)`
  lists these words for the two places that want them, the VS Code grammars
  (`keywords-contextual`) and LSP keyword completion, without the lexer
  reserving any of them. `var` is in the `.kerml` list only, and `on` is in
  neither, since it is never syntax. The two lists are checked to be disjoint when
  the grammars are generated, so listing a word cannot make it reserved.

## Validation

Grammar conformance is validated by parsing **OMG's own files**:

1. **Stdlib conformance gate** - all 116 bundled library files (94 OMG standard library files and 22 OpenSysML extensions) must parse with zero diagnostics
   - See: `internal/workspace/libs/stdlib_conformance_test.go`
   - These files are the **source of truth** for correct parsing

2. **Training examples** - 100 OMG training files (the current result is on the page below)
   - See: `docs/project/training-examples.md`

3. **Golden AST tests** - 259 fixtures (`.sysml` and `.kerml`) with expected AST output
   - See: `tests/parser/testdata/parse/`

4. **Negative tests** - 364 malformed inputs (`TestNegative` and `TestNegativeKerML`) for error recovery
   - See: `tests/parser/negative_test.go`

## Hand-Written Parser

The parser is hand-written rather than generated because that gives us:
- **Performance** - 10-100x faster than generated parsers
- **Error recovery** - custom `ErrorNode` insertion for fault tolerance
- **Control** - full control over diagnostic messages
- **Incremental parsing** - a path to future LSP support
