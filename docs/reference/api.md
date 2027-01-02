# API Documentation

Complete API reference for OpenSysML packages.

## The public Go API

`github.com/Open-MBEE/OpenSysML/client/opensysml` is what a Go program outside this repository
imports: parse, symbol lookup, evaluation and instantiation, answered in process by the engine the
importing binary already links, or over Connect against a service someone else runs. It is the
only package covered by a compatibility commitment; everything under `internal/` below is
documented for contributors and may change without notice.

```sh
go get github.com/Open-MBEE/OpenSysML@latest
```

```go
client, err := opensysml.New()          // in process; Dial(address) for a remote service
defer client.Close()

model, err := client.ParseFile(ctx, "vehicle.sysml")
mass, err := client.Evaluate(ctx, model, "mass", opensysml.WithSubject("Demo::sedan"))
```

Nothing else is installed — the standard library is embedded in the module and the v1 operations
never shell out — and a `Client` is safe to share across goroutines, so one per process is the
intended shape. `ParseFile` and `ParseSource` each parse one document; `ParseFiles` and
`ParseDocuments` parse several as one model, each keeping its own name, so an import between them
resolves and a diagnostic locates itself in the file it came from. `ParseDocuments` given
`WithBaseModel(previous)` fills the model's `Affected` with the documents whose results may differ
from the base model's, under the `parse_sources_affected` capability. `WithKeep(false)` answers a
transient parse — a derived union read for its results — without evicting or promoting a model the
caller holds, under the `parse_sources_keep` capability; its answer is otherwise the one a kept
parse gives.

`ExecuteAction`, `ExecuteState` and `RunAnalysis` answer one run, under the scheduling policy
`WithSchedule`/`Schedule` names (`declared`, `reverse`, `seed:<n>`), on the object
`PerformedBy`/`Subject` names — a part definition or usage, or a path from one into its parts
such as `Mission::mission.vehicle`, made anew for the run. `ExploreAction`,
`ExploreState` and `ExploreAnalysis` answer every run: they take the `explore` policy — the
default when none is given, or `explore:runs=N,depth=D` to set its budget — and report an
`Exploration`, one `Outcome` per distinct result with the number of linearizations that reached
it and one run's choices as its `Witness`. A committed weighted model choice gives each outcome a
`ProbabilityRange` over schedulers; an unweighted exploration has no outcome probabilities.
`FailedLinearizations` counts runs represented by error outcomes. A failure from initial model
behavior or later is an `Outcome` whose `Error` is set, not a failure of the call; a complete
exploration with any such outcome is observed rather than proved. A failure to create the root
executor or pass a pure structural start check before model behavior runs is a failed call with no
outcomes or `Exploration`. `Complete` and `BudgetsHit` report
how the search ended, and `ProbabilitiesLowerBound` is true only for an incomplete weighted
exploration (`Status()` renders it as the `sysml` command does). The two families refuse each
other's policies with `CodeInvalidArgument`, and exploring requires the `schedule_explore`
capability alongside `schedule`.

`ExecuteAction` and `ExecuteState` also take the run options of the `sysml` command:
`WithAdvance(seconds)` runs for a simulated duration instead of to completion and reports the clock
in `FinalTime` — on the `*FailureError` of an action still waiting as on a completed run;
`WithSeed(n)` seeds the model's own draws; `WithDraws("min"|"max"|"average"|"random")` chooses how
they resolve; and `WithClockStep(seconds)` ticks the clock in fixed steps. `Diagnostics` takes
`DisableLint(codes...)` and `EnableLint(codes...)` to select the lints of one answer, `ListEngines`
takes `Probe()` to start each external engine and check its handshake, and `RunAnalysis` takes
`WithToolDryRun()` to preview the first external tool call in `Analysis.ToolDryRun` instead of
making it. A malformed option is a `CodeInvalidArgument` failure.

`WithTrace()` makes `ExecuteState` return typed `DocumentEvent` records and the number of
discarded older records in `StateRun.Trace` and `StateRun.TraceDropped`. It requires the
`state_trace` capability and cannot be combined with an explore schedule.
When a traced run fails, the existing `FailureError` carries its partial records in `Trace`
and the discarded count in `TraceDropped`.

The same `WithTrace()` on `ExecuteAction` returns the run's token steps, waits, accepts,
decisions, assignments (`Feature` and `Value`) and completion in `ActionRun.Trace` and
`ActionRun.TraceDropped`; it requires the `action_trace` capability. `WithEvents(names...)`
posts signals or items to the performer in order, each once every token of the run waits —
the waiting `accept` takes it on the next step — and needs `WithPerformer`.

A `Session` (`opensysml.OpenSession(client, model)`) is the interactive counterpart of those
one-run calls: it keeps its clock, its schedule (`SetSchedule`) and the objects it instantiated
between calls, so `Instantiate`, `ActiveStates`, `Transitions`, `Accepts`, `Send`, `Advance`,
`Perform`, `Feature`, `SetFeature`, `Evaluate` and `Members` play a model one step at a time and
answer facts about it. It is in-process only — opened from a `New` client, refused by a `Dial`
client with `CodeUnimplemented` — and is not part of the `Client` interface; the package README
explains why.

`ListEngines` names the analysis engines the service answers with, as `EngineInfo` in name order.
Each carries its origin beside what it answers: `Kind` (`built-in`, or the manifest entry's `tool`,
`engine`, `policy` or `sampler`), `Protocol`, the entry's `Source`, `Command` and `Version`, and
`Served`, false for a manifest engine the service lists without running.
`VerifyConstraint`, `VerifyRequirement`, `VerifySatisfaction` and `ValidateInstance` take `WithEngine(name)` and
`RunAnalysis` and `ExploreAnalysis` take `Engine(name)`, and `Calculate` (`EvaluateCalc` with
options, its arguments under `CalcArguments`) takes `CalcEngine(name)`, to put the question to one engine,
`EngineAll` to ask every engine that covers it, or `EngineAuto` (the default) to leave the choice
to the service; a name the service does not register is `CodeInvalidArgument`, and a named engine
needs the `engines` capability. `Verdict`, `Calculation` and `Analysis` each carry a `Standing`:
the `Engine` that answered, the `Strength` of its evidence and the `Bounds` it ran under.

`VerifyConstraint`, `VerifyRequirement` and `VerifySatisfaction` also take `Asking(question)` —
`QuestionEvaluate` (the default), `QuestionHolds` or `QuestionSatisfiable` — to ask the service's
solvers rather than evaluate a point: `holds` proves the claim for every assignment the free
features can take, `satisfiable` finds one. A `Verdict` answers it through `Question` and `Status`
(`holds` | `violated` | `undecided` | `satisfiable` | `unsatisfiable`), and a violated or
satisfiable answer carries `Witness`, the free features' replayed values with their units and exact
spellings; undecided names the reason and reports `ReasonUndecided`. A question other than evaluate
needs the `verification_questions` capability, checked before anything is sent. A solver's answer
also carries `Notes`, what it rests on, in the order the REPL's `%check` prints them: a feature the
question reads as one value or object while only the default `0..*` multiplicity governs it (kind
`assumed_one`, `Assuming Tanks::Tank::level holds one value: it declares no multiplicity, so the
default [0..*] governs it`), and an object-holding feature whose own assertions the question does
not state (kind `uncovered`). Each note names its `Subject` and carries its `Text`; an evaluation
carries none, and so does a service without the `verdict_notes` capability.

`VerifyConstraint` and `VerifyRequirement` also take `VerifyArguments(values...)` and
`VerifyArgument(name, value)`, binding the element's `in` parameters positionally in declaration
order or by name, as `Arguments` and `Argument` bind a case's for `RunAnalysis`. A name no parameter
has, more positional values than parameters, a parameter left without a value or default, or a value
not of the parameter's type is an undecided `Verdict` naming it. Arguments need the
`verification_arguments` capability, checked before anything is sent, and only the evaluate question
takes them: `QuestionHolds` and `QuestionSatisfiable` leave the free features to the solver.

```go
exploration, err := client.ExploreAction(ctx, model, "Demo::race", nil)
for _, outcome := range exploration.Outcomes {
	fmt.Println(outcome.Outputs["winner"], outcome.Linearizations, outcome.Witness)
}
fmt.Println(exploration.Status()) // complete (6 runs)
```

`ApplyEdits` rewrites a model's source and answers an `EditResult`: `Documents` is the edited
notation of every document the batch reached, each under the name the parse gave it — for a
model of one document, that one. (`EditResult.Content`, the sole-document notation the contract
answered first, was deprecated in 0.9.0 and removed in 0.12.0.) The operations name elements declared
in the model's first document; `ApplyDocumentEdits` names another. A rename or cascade delete
follows its references into the model's other documents, a rename the names the links of a
document's prose body write as well, every touched document is re-parsed
and re-analysed together, and either all of them are answered or the refusal — an `*EditError`
whose `Referrers` name each referrer with its document — carries none. The client sets the
request's `accept_documents`, which is what lets a model of several documents be edited: a
request without it, as every earlier client sends, is refused on such a model with
`FAILED_PRECONDITION` as before, so a caller reading `content` alone is never handed an empty one.
A service advertising `apply_edits` without `edit_documents` (`CapabilityEditDocuments`) predates
`Documents` and answers `content` alone, which this client no longer reads: `ApplyEdits` and
`ApplyDocumentEdits` require the capability and are refused with `CodeUnimplemented` without it.

`add_member` accepts the existing `specializes`, type, multiplicity and value fields, plus
`body_expression`, `is_abstract`, `redefines`, `is_default` and `direction`. `body_expression`
writes a body expression in `{ ... }`, distinct from `value`, which writes a feature value
with `= ...`; when both are present they are emitted in that order. Constraint definitions and usages,
asserted-constraint kinds, and `calc`, `case`, `analysis`, `verification` and `use case` definition and
usage kinds accept it. For the latter kinds it is the result expression at the end of a calculation or
case body. Requirement, concern, viewpoint and other requirement-body kinds have no result expression;
for example, `requirement` refuses with `kind "requirement" cannot state a body expression: a
requirement body has no result expression; add a require constraint instead`. Abstract and directional notation is
limited to grammar-admitted member kinds; `redefines` is only for usages and takes lexical feature
references, while `is_default` requires a value. The `ref` and `return` kinds are also available
for SysML members, as are the perform-action usages (SysML v2 §7.17.6): `perform action` writes
`perform action <name> : <ActionDef>;` and `perform` writes `perform <ref>;`, for which `name`
is the feature reference to the performed action usage (`t.heat`, `Pkg::x.run`) — the usage is
named by the action it references, so the name is checked as a feature reference, resolved from
the owner's scope, and the last segment is what the member-name-taken check refuses a duplicate
of. `perform` takes the reference alone: a type, multiplicity, value, specializes, redefines,
direction or abstract flag is refused. Reference-form `assert` and `assert not` write
`assert <ref>;` and `assert not <ref>;`; the reference is validated as a feature reference and
must resolve to a constraint during post-edit analysis. These assertion members are anonymous:
the reference is not their member name and may be repeated or coexist with a declaration of the
same name. Constraint definitions and usages accept `body_expression`;
`assert constraint` and `assert not constraint` also accept it, and may omit the name when a type or
body is supplied. `exhibit state` adds a typed state usage, while `exhibit` names an existing state
usage by reference. `entry action`, `do action` and `exit action` add state subactions, with at most
one of each kind in a state body. These assertion, exhibit and state-action kinds are SysML-only.
A return parameter is restricted to calculation, constraint, and case bodies; the edit layer
refuses inadmissible placements even when analysis would only warn.
`metadata_prefixes` writes metadata references such as `#Safety` on the new declaration, in the
position required by its member kind; prefixes on `return` are refused.
`add_metadata_prefix` adds one metadata prefix to an existing SysML declaration. The target must
be a declaration that admits prefix metadata, and the metadata type must resolve from that
declaration's scope to a metadata definition. A duplicate is refused by resolved identity. The
source edit inserts after existing prefixes, or at the grammar-defined prefix slot while preserving
all untouched source bytes.

`add_member` also takes an optional `doc`: plain text written as the new member's documentation. A
member that would end in `;` is given a body holding `doc /* ... */`, and one
whose notation already has a body gets the documentation as its first member. A multi-line text
is written with ` * ` continuation lines aligned under the opening `/*`, so the `Documentation.body`
the notation reads back is exactly the text given.

The `add_connection` operation takes `owner`, `kind`, `from_end`, `to_end`, and optional `name`
and `type` fields:

| Operation | Fields | Writes |
| --- | --- | --- |
| `add_connection` | `owner`, `kind`, `from_end`, `to_end`, `name?`, `type?` | A `connection`, `interface`, `allocation`, `binding`, `flow`, `succession` or `transition` (KerML: `connector`, `binding`, `flow`, `succession`) in the owner's body, with `from_end` and `to_end` written as they resolve from the owner's scope (`tank.fuelOut`). |
| `add_satisfy` | `owner`, `requirement`, `satisfying_feature?`, `is_asserted`, `is_negated` | A SysML `satisfy` usage in a package or body whose grammar admits behavior usages. Both targets are lexical feature references; analysis checks that the resolved requirement target is a requirement. |
| `add_requirement_constraint` | `owner`, `kind`, `expression`, `name?` | A `require constraint` or `assume constraint` in a requirement-like body. The expression must parse and analyze; other kinds and placements are refused. |
| `add_documentation` | `target`, `body`, `name?`, `locale?`, `replace` | A `doc [name] [locale "..."] /* body */` as the first member of the declaration `target` names, turning a declaration that ends in `;` into one with a body and leaving every other byte as it was. A target that already owns documentation is refused as a taken member name unless `replace` is set, which rewrites the one it owns (and is refused when it owns several). The body is read back exactly as `Comment::body` (KerML §8.2.3.3.2), white space and empty text included; text containing `*/` is refused, since a regular comment's text excludes it and no escape exists, as is a carriage return, which the body processing reads as a line break. |
| `add_import` | `owner`, `target`, `visibility?`, `is_recursive`, `is_import_all`, `filters` | An import declaration in a namespace body or the document root (`owner` empty). `target` is a qualified name, optionally `$::`-rooted, for a membership import or one suffixed `::*` for a namespace import; `is_recursive` writes `::**`, `is_import_all` writes `import all`, and each entry of `filters` is written `[<expression>]`. Imports land after the owner's existing imports, or before its first member. |
| `add_comment` | `owner`, `body`, `name?`, `about[]`, `locale?` | A `comment [name] [about a, b] [locale "..."] /* body */` where a new member of `owner` goes — the document root when `owner` is empty — with each `about` name written as it is given and resolved from the owner's scope. The body follows `add_documentation`'s rules. |
| `add_note` | `target`, `text` | A line note `// text` on its own line directly above the declaration `target` names, at its indentation. A note is lexical trivia (KerML §8.2.2.2), not a model element, so it is in the edited source and `sysx:sourceText` but not in the model; a later edit keeps it above the declaration it precedes. Text containing a line break is refused. |
| `add_transition` | `owner`, `source`, `target`, `name?`, `trigger?`, `guard?`, `effect?`, `initial` | A state transition in a state definition or usage, including an exhibited or bodiless nested state. Each free-text clause must form exactly one grammar-admissible transition. With `initial`, an entry transition (`entry; then <target>;`) in a state body that has no existing entry action. |
| `add_verify` | `owner`, `requirement` | A `verify <requirement>;` membership in a verification case's objective. When the case has no owned objective and no inherited user objective, the edit creates one; ambiguous or inherited-only objectives are refused. |
| `add_metadata` | `owner`, `metadata_type`, `name?`, `about[]`, `values[]`, `shorthand` | A metadata usage in SysML or KerML, with optional `about` references and feature-value bindings. `shorthand` writes `@M` rather than `metadata M`; semantic type and value correctness is checked by re-analysis. |
| `add_metadata_prefix` | `target`, `metadata_type` | Adds `#M` to an existing SysML declaration, resolving `metadata_type` in the declaration's own scope; duplicate metadata types and targets without a prefix slot are refused. |
| `add_sequence` | `owner`, `keyword`, `ref?`, `member_kind?`, `member_name?`, `type?`, `after?` | A `first <ref>;`, `then <ref>;` or `then <member_kind> <member_name> : <type>;` member in an action body's sequencing notation. Exactly one of `ref` and `member_kind` is set for `then`; `first` takes `ref` alone. With `after` naming a member of the body, the member is written right after it: it sequences from that member, and a `then` that previously followed it now sequences from the new member. A source-taking item can only be placed after a member that is a succession source. |
| `add_sequence` action-body items | `condition?`, `value?`, `target?`, `via?`, `until?`, `body[]`, `else_body[]`, `multiplicity?`, `parameter?` | Recursive `accept`, `send`, `assign`, `if`, `while`, `loop`, `for` and `terminate` items, plus guarded `if <guard> then <ref>;` and `else <ref>;`. Nested items use the same message with no `owner` or `after`. An empty else body means no `else`; an explicit empty `else { }` is not authorable. Empty action bodies, including an `if` then-branch, write `{ }`. |

An `add_member` with `body_expression`, an asserted-constraint kind, or a reference-form assertion requires `authoring` and
`constraint_body_authoring`. `exhibit state`, `exhibit`, and state subaction kinds require
`authoring` and `state_action_authoring`.
`type` is accepted only for connection kinds that permit a typing target.
`add_connection` requires both the `authoring` and `connection_authoring` capabilities.
`add_satisfy` requires `authoring` and `satisfy_authoring`; `add_requirement_constraint` requires
`authoring` and `requirement_constraint_authoring`; transition edits require `authoring` and
`transition_authoring`; `add_verify` and an unnamed `objective` member require `authoring` and
`verification_objective_authoring`; `add_metadata` and an `add_member` with `metadata_prefixes`
require `authoring` and `metadata_authoring`. Existing sequence edits require `authoring` and `sequence_authoring`,
and action-body items or source-end multiplicities additionally require
`action_body_statement_authoring`. Action-body statements follow SysML.xtext:1607 ActionBodyParameter,
1442 AcceptNode, 1499 SendNode, 1535 AssignmentNode, 1596 IfNode, 1615 WhileLoopNode, 1624 ForLoopNode,
and 1641 TerminateNode; succession ends follow 878, 887, 1703 TargetSuccession, 1708 GuardedTargetSuccession
and 1714 DefaultTargetSuccession; the settled semantics are in formal/2026-03-02. An `add_member` edit
with an empty `kind` writes a directed usage with no kind keyword (`in x : T;`) — direction is
required and `abstract` is refused — and requires `authoring` and `implicit_parameters`. Import edits
require `authoring` and `import_authoring`; constraint-body and assertion edits require `authoring`
and `constraint_body_authoring`; exhibit and state subaction edits require `authoring` and
`state_action_authoring`. `add_documentation` and an `add_member` with a `doc` require `authoring`
and `documentation_authoring`; `add_comment` and `add_note` require `authoring` and
`comment_authoring`. An `add_member` edit with any new modifier or the `ref`/`return` kind also
requires `member_modifiers`. `add_metadata_prefix` requires `authoring` and
`metadata_prefix_authoring`. Clients preflight these capabilities before sending the operation.

Regular transitions always write `first <source>` and may add at most one `accept <trigger>`, one
`if <guard>` and one `do <effect>` clause, in that order. An entry transition has no name, source or
clauses, and is refused when the state already has an entry action.

The original `add_sequence` forms write the `first`/`then` forms above; the extended fields add the
action-body forms in the table without another `EditOperation` case. Source multiplicity may be
written as `then [m] <member>;` or `[m] then <ref>;`; non-unit values receive the existing
`end-feature-multiplicity` warning at the source end.

Imports always write an explicit visibility indicator — `private` when `visibility` is empty —
because the grammar requires one; `private` is legal in every body including the document root.
A duplicate import (same visibility, kind, recursion, name and filters) is refused, and a target
nothing resolves is refused by the re-analysis of the edited notation.
```go
result, err := client.ApplyEdits(ctx, model, opensysml.Rename{Target: "Lib::Engine", NewName: "Motor"})
for _, doc := range result.Documents {
	os.WriteFile(doc.Name, []byte(doc.Content), 0o644)
}
```

`Convert`, `ConvertFile` and `ConvertSource` write a model out in another `Format`: `FormatSysML`
(aliases `FormatKerML`, `FormatText`), `FormatTTL` (`FormatTurtle`, `FormatRDF`) or `FormatAPIJSON`
(`FormatJSON`). `ConvertFile` infers the source format from the extension unless `WithFromFormat`
names it, and `ConvertSource` requires it. The `Conversion` reports the canonical `From` and `To`,
and `Experimental` with its `ExperimentalNotice` when either side is RDF or the API's JSON form,
both experimental mappings. `Experimental` is the status the service states for the conversion it did;
only a service too old to state one is read from the older mark. `WithIDForm(IDFormUUID)` spells the derived ids of a graph notation as
name-based uuids rather than from qualified names; API JSON names the library elements a model
uses in `LibraryReferences`, and `WithLibraryStubs()` writes them as the pre-0.11.0 ownerless
stubs instead, under the `convert_library_stubs` capability. An API JSON element carries its
owned structure; `WithInheritedMembers()` also writes the derived lists that repeat each
Namespace's and Type's inherited and imported members, under `convert_inherited_members`. `WithDocuments(names...)`
writes only the named documents of a model parsed from several, reading the others for the
references into them (`convert_documents`); `WithCompact()` writes the compact API JSON document
and `WithOmitDerived(keep...)` trims its derived properties to the ones kept (`convert_compact`);
`WithCheckDiagnostics()` adds the semantic check's diagnostics of a notation source to
`Conversion.Diagnostics`, each with its severity and code (`convert_check_diagnostics`). The client
refuses each as `CodeUnimplemented` before the call when the service lacks the capability.

A SysML v1 model — UML XMI, an Eclipse UML2 `.uml` file or a `.mdzip` archive, `FormatXMI` with
the aliases `FormatUML` and `FormatMDZip` — is **migrated, not converted**: a conversion is
lossless, and a migration accounts for every v1 element as mapped, approximated, unmapped or
skipped. `ConvertFile(ctx, "Model.xmi", …)`, or `WithFromFormat(FormatXMI)` on any source, is
`CodeInvalidArgument` with the message that says so and names `MigrateFile`. `MigrateFile` and
`MigrateSource` migrate it to `FormatSysML` or `FormatTTL` (asking to write `FormatXMI` is
`CodeInvalidArgument`, since a v2 model has no v1 form); `MigrateSource` takes bytes, since a
`.mdzip` archive is binary, and needs `WithV1Format`. The `Migration` carries the `Content`, the
canonical formats, `ExperimentalNotice` — every migration is experimental — and a `Report` whose
`Summary` and `Mapped`, `Approximated`, `Unmapped` and `Skipped` counts are always filled;
`WithMigrationReport()` adds every element's `Entries` and the `Text` that `sysml
-migration-report` writes, `WithMigrationResults()` the `Results` sidecar `-migration-results`
writes, `WithLayoutFile`/`WithLayout` an MTIP export laying out the migrated views,
`WithImageBaseURL` the server a comment's relative image is resolved against, and `WithStrict()`
the portable output of `-strict`. Image files the migration extracts come back as `Files`, path
to bytes. What the migration covers is in [sysml-v1-migration.md](sysml-v1-migration.md).

```go
migration, err := client.MigrateFile(ctx, "Vehicle.mdzip", opensysml.FormatSysML,
	opensysml.WithMigrationReport())
log.Println(migration.ExperimentalNotice)
log.Println(migration.Report.Summary)
for _, entry := range migration.Report.Entries {
	if entry.Verdict == "unmapped" {
		log.Printf("%s %s: %s", entry.Kind, entry.Name, entry.Note)
	}
}
os.WriteFile("Vehicle.sysml", []byte(migration.Content), 0o644)
```

Its errors, ownership rules, capability negotiation and v1 boundary are in
[client/opensysml/README.md](../../client/opensysml/README.md), and the other client languages are on
[client libraries](clients.md). A program with no client library that posts JSON to the service
by hand decodes the answers by [the wire contract](wire-contract.md).

## Python authoring

`Editor.add_member(owner, kind, name, type=None, multiplicity=None, value=None,
specializes=None, abstract=False, redefines=None, default=False, direction=None,
expression=None, doc=None)`
and its typed `add_*` helpers create declarations while preserving untouched
source bytes; every typed helper passes `doc` through. The editor also exposes
`add_satisfy`, `add_requirement_constraint`, `add_require_constraint`,
`add_assume_constraint`, `add_transition`, `add_entry_transition`, `add_import`,
`add_documentation(target, body, name=None, locale=None, replace=False)`,
`add_comment(owner, body, name=None, about=None, locale=None)` and `add_note(target, text)`.
`add_constraint_def` and `add_constraint` use `expression=` for a constraint
body (`{ ... }`), while `value=` writes a feature value (`= ...`).
`add_assert_constraint` supports an optional type and negation;
`add_exhibit_state`, `add_exhibit` and `add_state_action` author state exhibits
and `entry`/`do`/`exit` subactions. The calculation helpers accept `inputs`, `return_type`
and `return_expression`; a return expression requires a return type and is
bound to the result parameter, not written as a `return <expr>;` statement.
Action helpers accept `inputs` and `outputs`, each a list of `(name, type)` string pairs.
`Editor.delete(target, cascade=False)` removes declarations transactionally;
`Editor.move(target, owner)` carries one
into another namespace of the same document and respells the references the
move would break. `opensysml.loads(content, language=None,
strict=False)` loads inline SysML or KerML for this workflow.

## Overview

OpenSysML is organized into layer directories under `internal/`, with frontends in `internal/frontend/`.

**Package Organization:**

```
github.com/Open-MBEE/OpenSysML
├── internal/               # One directory per layer; a package imports only the layers below it
│   ├── syntax/             # source, diag, lexer, parser, ast, pack, format, semtok
│   ├── semantic/           # symbols, resolve, suggest, semantics, identity, highlight, query
│   ├── ir/                 # lower, queryplan, docplan, view, imagefile
│   ├── check/              # passes, edit
│   ├── exec/               # runtime, solve, smt, analysis, engines, objref, fmi, hostcap, ingest, runtrace, simresults
│   ├── translate/          # rdf, export, xmi, migrate, mtip, convert, interop, deferred, filename, fmi;
│   │                       # codegen (`sysml -compile`) is reached only from cmd/sysml and tests/codegen
│   ├── doc/                # queryexec, docir, docrender, docpdf
│   ├── workspace/          # model, libs, project, envvar, modeldoc, modelrt, notebook
│   └── frontend/           # protoconv, grpc, lsp, repl, stdiorpc, jsonrpc, jupyter, core, combined, engine, syntax, symbolfacts, buildinfo, usage
```

---

## Core Packages

### `internal/syntax/source`

Source file management and position tracking.

**Key Types:**

- **`SourceFile`** — Represents a source file with content and line indexing
  - `Name() string` — File path
  - `Content() []byte` — Raw bytes
  - `LineCount() int` — Number of lines
  - `Line(n int) string` — Get line content

- **`Span`** — Position range in source (offset-based)
  - `Start, End int` — Byte offsets
  - `Contains(pos int) bool`
  - `Overlaps(other Span) bool`

**Usage:**
```go
src := source.New("example.sysml", []byte("part Wheel;"))
span := source.Span{Start: 0, End: 4} // "part"
```

---

### `internal/syntax/lexer`

Tokenization of SysML v2 textual notation.

**Key Types:**

- **`Lexer`** — Scanner for SysML v2 tokens
  - `Next() Token` — Get next token
  - `Peek() Token` — Look ahead without consuming

- **`Token`** — Single token with position
  - `Kind TokenKind` — Token type (keyword, identifier, literal, operator)
  - `Span source.Span` — Position in source
  - `Text string` — Raw text

- **`TokenKind`** — Enum of all token types
  - Keywords: `KwPackage`, `KwPart`, `KwAttribute`, `KwAction`, etc. (~200 keywords)
  - Literals: `LitInteger`, `LitReal`, `LitString`, `LitBool`
  - Operators: `OpPlus`, `OpMinus`, `OpEq`, etc.
  - Structure: `LBrace`, `RBrace`, `Semicolon`, `Comma`, etc.

**Usage:**
```go
lex := lexer.New(source.New("test", []byte("part Wheel { }")))
for tok := lex.Next(); tok.Kind != lexer.EOF; tok = lex.Next() {
    fmt.Println(tok.Kind, tok.Text)
}
```

---

### `internal/syntax/parser`

Recursive-descent parser producing AST.

**Entry Points:**

- **`New(src *source.SourceFile) *Parser`** — Create parser
- **`(*Parser).ParseFile() *ast.RootNamespace`** — Parse complete file

**Key Functions:**

- `parseDefinition()` — Parse def (part, attribute, action, etc.)
- `parseUsage()` — Parse usage
- `parseExpression()` — Parse expressions
- `parseActionBody()` — Parse behavioral action body (Phase C3)

**Error Recovery:**

Parser always produces a complete tree. Errors result in `ast.ErrorNode` placeholders.

**Usage:**
```go
p := parser.New(source.New("test.sysml", content))
root := p.ParseFile()
// root is always non-nil, check root.Errors for diagnostics
```

---

### `internal/syntax/ast`

Abstract Syntax Tree nodes (syntax-only, immutable).

**Node Interface:**

All AST nodes implement:
```go
type Node interface {
    Span() source.Span
    LeadingTrivia() []Trivia
    TrailingTrivia() []Trivia
}
```

**Key Types:**

**Namespace & Elements:**
- `RootNamespace` — Top-level (one per file)
- `Package` — Package declaration
- `Import` — Import statement

**Definitions & Usages:**
- `Definition` — Base for all defs (part, attribute, action, etc.)
  - `.Kind DefinitionKind` — Type of definition
  - `.Ident *Identifier` — Name
  - `.Members []Node` — Body contents
  - `.Specializations []*QualifiedName` — Generalization edges
  - `.Visibility VisibilityKind`
  
- `Usage` — Base for all usages
  - `.Kind UsageKind`
  - `.Ident *Identifier`
  - `.Members []Node`
  - `.Multiplicity *MultiplicityExpr`
  - `.Value Node` — Default value expression

**Expressions:**
- `LiteralInteger`, `LiteralReal`, `LiteralBool`, `LiteralString`
- `FeatureReference` — Reference to feature by name
- `FeatureChainExpr` — Dot notation (`x.y.z`)
- `UnaryExpr`, `BinaryExpr`, `ConditionalExpr`
- `InvocationExpr` — Function/calc invocation
- `SequenceExpr`, `CollectExpr`, `SelectExpr` — Collection operations

**Behavioral Nodes (Phase C3):**
- `InitialNode`, `FinalNode` — Control flow start/end
- `ForkNode`, `JoinNode` — Concurrency
- `MergeNode`, `DecisionNode` — Branching
- `ActionExecutionNode` — Action invocation
- `SuccessionEdge` — Flow between nodes
  - `.Source, .Target *QualifiedName`
  - `.Guard Node` — Optional guard expression

**Architecture Rule:** AST is immutable after parsing. All semantic information lives in side tables.

---

### `internal/semantic/symbols`

Symbol tables and scope trees.

**Key Types:**

- **`Symbol`** — Represents a declared name
  - `Name string` — Identifier
  - `Kind SymbolKind` — Type of symbol
  - `Decl ast.Node` — AST node that declares it
  - `Scope *Scope` — Child scope (if compound)
  - `OwnerScope *Scope` — Parent scope
  - `Visibility ast.VisibilityKind`

- **`Scope`** — Lexical scope
  - `Parent() *Scope`
  - `Node() ast.Node`
  - `Children() []*Scope`
  - `LookupLocal(name string) (*Symbol, bool)` — Local lookup only
  - `LookupLocalAll(name string) []*Symbol` — All with that name (short+primary)
  - `MemberNames() []string` — All declared names in order

- **`Index`** — Global symbol index
  - `DocumentRoot(name string) *Scope` — Get document root scope

**Usage:**
```go
idx := symbols.NewIndex()
idx.AddDocument("example.sysml", root) // root is *ast.RootNamespace
scope := idx.DocumentRoot("example.sysml")
sym, ok := scope.LookupLocal("Wheel")
```

**Important:** Short name + primary name alias the same `*Symbol`. Dedupe by pointer when iterating.

---

### `internal/semantic/resolve`

Name resolution (lazy, memoized).

**Key Types:**

- **`Resolver`** — Name resolver
  - `ResolveQualified(scope *symbols.Scope, qn *ast.QualifiedName) (*symbols.Symbol, bool)`
  - `ResolveUnqualified(scope *symbols.Scope, name string) (*symbols.Symbol, bool)`
  - `ResolveImport(importNode *ast.Import) []*symbols.Symbol`

**Usage:**
```go
res := resolve.New(index)
sym, ok := res.ResolveQualified(scope, qname)
```

Results are memoized internally.

---

### `internal/semantic/semantics`

Type system, conformance, semantic queries.

**Key Type: `Model`**

Central semantic query engine. Built from resolver:
```go
model := semantics.NewModel(resolver)
```

**Methods:**

**Type relationships:**
- `DirectSupertypes(sym *symbols.Symbol) []*symbols.Symbol` — Immediate generalizations
- `AllSupertypes(sym *symbols.Symbol) []*symbols.Symbol` — Transitive closure
- `Conforms(a, b *symbols.Symbol) bool` — Type conformance check
- `HasSpecializationCycle(sym *symbols.Symbol) bool` — Cycle detection

**Members:**
- `MembersOf(sym *symbols.Symbol) []*symbols.Symbol` — All members (local + inherited with masking)
- `LookupMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool)`

**Multiplicity:**
- `MultiplicityOf(sym *symbols.Symbol) (Range, bool)` — Extract multiplicity bounds
  - `Range{Lower, Upper Bound}`
  - `Bound{Value int64, Infinite bool, Known bool}`

**Constant evaluation:**
- `Eval(n ast.Node) (Value, bool)` — Constant-folder for literals and operators
  - `Value{Kind ValueKind, Int int64, Real float64, Bool bool}` — an Integer within `int64` in
    `Int`, one beyond it held arbitrary-precision (`IsBigInt`, `BigInt`, `FormatInt`); KerML
    Integers are unbounded
  - `ValueKind` ∈ {ValInt, ValReal, ValBool, ValInfinity, ValInvalid}

**Note:** `Eval()` is a **constant-folder only**. For full runtime evaluation, see `internal/exec/runtime`.

---

### `internal/check/passes`

Pluggable validation passes.

**Architecture:**

Validation runs in tiers:
1. **Syntax** — Checks for ErrorNodes
2. **Name Resolution** — Validates all names resolve
3. **Type Checking** — Type conformance
4. **Constraints** — Deep semantic rules

Higher tiers skip if lower tier fails.

**Key Types:**

- **`Pass`** — Validation pass interface
  - `Level() PassLevel` — Which tier
  - `Run(ctx *Context, name string, root *ast.RootNamespace) []Diagnostic`

- **`Context`** — Provides access to resolver and model
  - `Resolver() *resolve.Resolver`
  - `Model() *semantics.Model`

- **`Diagnostic`** — Error/warning
  - `Severity Severity` — Error, Warning, Info
  - `Span source.Span`
  - `Message string`
  - `Code string` — stable identifier of what was found (`syntax`, a pass or rule code,
    `choice-point`, `guard-unevaluable`); carried as-is on the wire as `Diagnostic.code`

**Usage:**
```go
// Analyze runs the default pass registry internally.
diagnostics := passes.Analyze("example.sysml", root, parseDiags, idx)
```

---

### `internal/exec/runtime`

Execution runtime (Tiers 1-5: instances, expressions, behaviors).

**Key Types:**

**Value System:**

- **`Value`** — Runtime value
  - `Kind ValueKind` — Type tag
  - `Const semantics.Value` — Integer/real/bool (for ValConst)
  - `Str string`, `Instance int64`, `Sequence *Sequence`, `Set *Set`

- **`ValueKind`** — Enum
  - `ValConst` — Integer/real/bool (stored in Const field)
  - `ValNull`, `ValString`, `ValInstance`, `ValSequence`, `ValSet`

**Instance Model:**

- **`Instance`** — Runtime instance
  - `ID int64` — Unique instance ID
  - `Type *symbols.Symbol` — Type symbol
  - `FeatureValues map[string]*FeatureValue` — Feature values by feature name

**Execution Context:**

- **`Context`** — Runtime execution context
  - `Instantiate(sym *symbols.Symbol) (*Instance, error)` — Create instance
  - `Eval(expr ast.Node, env map[*symbols.Symbol]Value) (Value, error)` — Evaluate expression
  - `InvokeCalc(sym *symbols.Symbol, args []Value, scope *symbols.Scope) (Value, error)` — Invoke calculation
  - `EvaluateConstraint(sym *symbols.Symbol, scope *symbols.Scope) (bool, error)` — Evaluate constraint
  - `EvaluateRequirement(sym *symbols.Symbol, scope *symbols.Scope) (bool, error)` — Evaluate requirement
  - **`ExecuteAction(sym *symbols.Symbol) (map[string]Value, error)`** — Execute action to completion
  - **`ExecuteState(sym *symbols.Symbol) (map[string]Value, error)`** — Execute state machine until final/suspended
  - **`CreateActionExecutor(sym *symbols.Symbol) (*ActionExecutor, error)`** — Create action executor for debugging
  - **`CreateStateExecutor(sym *symbols.Symbol) (*StateExecutor, error)`** — Create state executor for debugging
  - `SetSchedule(policy SchedulePolicy) error` — Set the scheduling policy the runs started from
    now on resolve their choice points under; a run already under way keeps the one it started
    with. `explore` is refused with `ErrExploreUndriven`: an exploration replays whole runs over
    fresh contexts, so `Explore` drives it rather than one context running under it
  - `Reschedule(policy SchedulePolicy) error` — `SetSchedule` reaching the runs driven call by
    call as well — the clock and the behaviors the objects run — which choose under the policy
    from their next step on as a run started under it would, their configurations, pending
    events, clock and choices so far kept; the session surface's `SetSchedule`.
    `ErrRescheduleMidRun` from inside a step
  - `Schedule() SchedulePolicy` — The policy the next run resolves its choice points under
  - `Clock() *Clock` — The simulation clock every executor of the context reads and waits on:
    `Now()` its current instant in `SI::s`, `Waits()` every state timer and action `accept
    after`/`accept at` registered on it in due order, `NextDue()` the earliest
  - **`Advance(duration float64) (AdvanceReport, error)`** — Move the clock by `duration` seconds,
    running every state event, action token, change-condition poll and do round that comes due
    on the way, instant by instant, within the run budgets; executors due at one instant are
    ordered by the scheduling policy and recorded as a `ChoiceDueOrder` choice point. A negative
    or NaN duration is `ErrNegativeDuration`; zero dispatches what is already due. The report
    counts the events, do steps and action steps run, the signals dropped and the notes recorded
  - `StateOutcomeWithEvents(sym *symbols.Symbol, events []string) (Outcome, error)` — Run a
    state machine on the events and answer its `Outcome`: the state it rests in, the states it
    entered and the values it holds

- **`SchedulePolicy`** — How the executors resolve a run's choice points (several steppable
  tokens in one step, several holding guards at a decision, several enabled transitions for one
  event, several regions reacting to one event, several executors due at one instant of the
  clock; which same-step write to one feature
  stands follows from the token order). The zero
  value and `DefaultSchedulePolicy` are `reverse`, what every run did before policies were
  selectable; every `.expected.json` and `.trace.golden` recorded under it still holds
  - `ParseSchedulePolicy(spelling string) (SchedulePolicy, error)` — Read `declared`, `reverse`,
    `seed:<n>` (n a non-negative decimal integer), `explore[:runs=<n>,depth=<d>]` (n at least 1,
    d at least 0, in either order, each at most once; `DefaultExploreBudget`, 1024 runs and 64
    choice points deep, for one not given) or `replay:<file>` (a file of choice lines, read here
    with `ParseChoices`); the empty spelling is the default. Any other
    spelling — an unknown name, `seed` or `seed:` without a number, `seed:-1`, `seed:abc`,
    `explore:` with nothing after the colon, `explore:runs=0`, `replay:` without a file, a file
    that cannot be read, is empty or has a line spelling no choice (a header of `no choice
    points` alone is a witness of a run with none) — is a `*SchedulePolicyError`
    (`Spelling`, `Reason`) matching `ErrInvalidSchedulePolicy` under `errors.Is`, so every surface
    refuses it before anything runs
  - `ExplorePolicy(budget ExploreBudget) (SchedulePolicy, error)` — The `explore` policy with the
    budget given, refusing one outside the bounds above
  - `Exploration() (ExploreBudget, bool)` — The budget when the policy is `explore`
  - `ReplayPolicy(choices []ChoiceTaken) SchedulePolicy` — The `replay` policy over a witness held
    in memory, spelled `replay`; `Replay() ([]ChoiceTaken, bool)` reads a replay policy's choices
    back
  - `ReplaySpelling(spelling string) bool` — Whether a spelling asks for a replay, for a surface
    with no files of the caller's to refuse before parsing
  - `ReplayFile(spelling string) (string, bool)` — The witness file a `replay:<file>` spelling names,
    for a surface that confines its files to check before `ParseSchedulePolicy` reads it
  - `ParseChoices(text string) ([]ChoiceTaken, error)` — Read a witness header: choices as
    `ChoiceTaken.String` spells them, one per line or joined by `; `, up to the first blank line
    after them (what follows, such as a trace body, is ignored); a line spelling no choice is a
    `*ChoiceParseError` (`Line`, `Text`, `Reason`)
  - `String() string` — The spelling `ParseSchedulePolicy` reads the policy back from
  - `IsDefault() bool` — Whether the policy is `reverse`
  - `SchedulePolicyNames` — The accepted spellings, for usage text
  - `replay:<file>` follows the witness move for move — each choice point the run reaches takes
    the file's next line, which must name that step and pick among the alternatives the run
    offers — and resolves the rest as `reverse` would, one token a step, once the lines are
    spent. A run that could not
    follow a line, or ended with lines left over, keeps it: `Context.Unfollowed() error` is the
    `*ReplayError` (`Move`, `Choice`, `Faced`; `errors.Is(err, ErrReplayRefused)`) the run also
    fails with, nil when the witness was followed whole or the policy was another
  - `declared` steps tokens in the order they were spawned and takes the first holding guard
    and first enabled transition in declaration order; `seed:<n>` draws every resolution from
    a pseudo-random sequence the seed fixes, the same on every platform, so one seed replays
    one run and two seeds may take two linearizations. A policy changes which alternative each
    choice point takes, never whether it is reported: the `Taken` of each `ChoicePoint` is what
    the policy took

- **`Explore(stop context.Context, policy SchedulePolicy, fresh func() (*Context, error), run func(*Context) (Outcome, error)) (*Exploration, error)`**
  - Run a behavior under `explore` once per linearization within the budget: each run starts
    from the `Context` `fresh` builds over the model and lowering they all share, records the
    alternative taken at every choice point, and each later run replays a recorded prefix and takes
    an untried alternative at its end — the first run's choice points each varied once, earliest
    first, before any is varied twice. `run` performs one run and answers its `Outcome`; an error
    after the root run begins is the `Outcome.Err` of an outcome of its own, so a run some orders
    fail is reported rather than ending the search. A `SetupError` from root executor creation or
    a pure structural start check before model behavior runs fails the exploration without an
    outcome; failures during initial behaviors are runtime outcomes. Action-step-multiplicity
    refusals occur when the step is reached, so they are runtime error outcomes, never a
    `SetupError`. A `stop` that ends between runs ends the exploration with its error before
  the next context is built. A policy other than `explore` is `ErrNotExploring`; a replay that
  does not meet the choice points its prefix recorded is `ErrExplorationDiverged`, since the
  model's runs are then not a function of their choices
  - **`Outcome`** — What one run came to, in the observables a conformance case compares:
    `Outputs`, and for a state machine `FinalState` and `StateVisits`; `Err` for a run that
    failed. `String()` renders it in a fixed order; `Explore` tells outcomes apart by a stricter
    identity that quotes every name, so two runs agreeing on their observables are one outcome
    and no output name can spell another outcome's rendering. An object a run holds is spelled
    by its type and feature values, not by the id the run gave it, so two runs building the same
    object are one outcome whatever their ids.
    `(*Context).ActionOutcome(outputs)`, `(*StateExecutor).Outcome()`,
    `(*Context).AnalysisOutcome(result)` and `(*Context).VerifiedOutcome(result, verdicts)` build
    one over the run's context; a case's verdicts are values named `objective <name>`,
    `assertion <name>` and `verdict <case>`
  - **`Exploration`** — `Budget`, `Runs`, the distinct `Outcomes` in canonical order,
    `BudgetsHit` (`runs` before `depth`, empty when `Complete()`), and the number of
    `FailedLinearizations()`. `Weighted()` reports whether a committed run made a weighted model
    choice. `Status()` adds `; probabilities are lower bounds` only when the exploration is
    incomplete and weighted; `ProbabilitiesBounded()` reports the same condition.
  - **`ExploredOutcome`** — One `Outcome` with the `Linearizations` that reached it, an optional
    `*ProbabilityRange` (nil unless a committed run made a weighted choice), the `Witness` (one
    run's `ChoiceTaken` sequence, `FormatChoices` renders it) and `WitnessRun`. Each range is the
    minimum and maximum model-draw probability over schedulers; scheduler choices have no
    probability.
  - **`ProbabilityRange`** — `Min` and `Max` model-draw probabilities over schedulers.
    `Exact()` is true when their difference is at most `1e-12`.
  - **`ChoiceTaken`** — One resolved choice point: its `Kind`, `Step`, `Where`, the
    `Alternatives` and `Among` it had and the `Taken`/`Took` it resolved to

**Behavioral Execution (Tier 5):**

- **`Token`** — Control token for action execution, carrying no values of its own. A token is
  the executor's record of where a performance is along the successions of the lowered graph;
  the ordering it realizes is KerML's `HappensBefore`, not a Petri-net or fUML semantics
  - `ID int64` — Unique token ID
  - `Location ast.Node` — Current node (InitialNode, ActionExecutionNode, etc.)

- **`ActionExecutor`** — Succession-ordered action execution engine (a token queue over the
  lowered `ActionGraph`)
  - `Step() error` — Advance all tokens one step; a breakpoint met inside a token's body
    ends the step there, with no other token stepped, and the next step steps the other
    tokens before resuming the paused one
  - `StepToBreakpoint() error` — `Step` honoring breakpoints on the nodes tokens sit on
    as `RunToCompletion` does: a step onto one suspends the run there, and the next step
    resumes past it
  - `RunToCompletion() error` — Execute until StateCompleted (max 10k steps)
  - `Tokens() []Token` — Get active tokens (copy)
  - `State() ExecutionState` — Current execution state (Ready/Running/Completed/Suspended)
  - `Results() map[string]Value` — The values the action's features hold, and under
    `node.pin` (`p.v`, `leg.inner.v`) those the latest performance of each nested
    action node holds; complete once execution has completed
  - `Data() map[string]Value` — The live feature space of the action's own performance,
    which every token in its flow shares. A nested action node performs in a frame of
    its own, so its pins are not here; read them from `Results()`
  - `SetBreakpoint(nodeName string)` — Set breakpoint on node: a run pauses when a token
    reaches it, or before a body performs it when it is a node an `if` branch or a loop body
    declares; `NodeNames()` lists every node a breakpoint may name
  - `ClearBreakpoints()` — Clear all breakpoints
  - `Release()` — End the run for good, ending the paused work of every token a breakpoint
    left mid-body; a later `Step()` or `RunToCompletion()` returns `ErrExecutorReleased`,
    whether the run had completed or not. Call it when abandoning an executor that may be
    suspended
  - `ActionSymbol() *symbols.Symbol` — Get action symbol

- **`StateExecutor`** — Event-driven state machine execution
  - `ProcessNextEvent() error` — Process next event from queue
  - `CurrentState() ast.Node` — Get current StateNode
  - `StateStack() []*ast.StateNode` — Get active configuration (hierarchical states)
  - `StateData() map[string]Value` — Get state machine variables
  - `EventQueue() *EventQueue` — Get event queue
  - `Release()` — End the run for good, ending the do behaviors paused on it; a later step
    (`RunToCompletion()`, `ProcessNextEvent()`, …), `Enqueue()` or `WriteAttribute()` returns
    `ErrExecutorReleased`, `HasPendingWork()` is false, `Suspend()` and `Resume()` do nothing,
    and a signal sent to it is dropped
  - `CurrentTime() float64` — Read the context's shared simulation clock (`Context.Clock().Now()`)
  - `State() ExecutionState` — Get execution state
  - `StateMachineSymbol() *symbols.Symbol` — Get state machine symbol

- **`ExecutionState`** — Enum
  - `StateReady` — Initialized, not started
  - `StateRunning` — Executing
  - `StateCompleted` — Finished (final node/state reached)
  - `StateSuspended` — Paused (waiting for events)

- **`Event`** — State machine event
  - `ID int64` — Unique event ID
  - `Type EventType` — Time/Change/Accept/Call
  - `Timestamp float64` — Event timestamp (for TimeEvent)
  - `Payload map[string]Value` — Event data

**Built-in Functions:**

Registered KerML builtins:
- Arithmetic: `+`, `-`, `*`, `/`, `%`, `**`
- Comparison: `==`, `!=`, `<`, `>`, `<=`, `>=`
- Boolean: `and`, `or`, `xor`, `not`, `implies`
- Collections: `size`, `isEmpty`, `->select`, `->collect`
- String: `+` (concat), `size`, `substring`

**Usage:**

Tier 1-3 (Instances & Expressions):
```go
// The model-derived part (memoized shapes, targets, literals) is built once and
// shared by every context over it; a context is one run's own state.
shared := runtime.NewModel(model, resolver)
// Honour the OPENSYSML_MAX_* budgets instead of the defaults with:
//   budgets, err := runtime.BudgetsFromEnv()
//   err = ctx.SetBudgets(budgets)
ctx := runtime.NewContext(shared, runtime.DefaultMaxSteps)
inst, _ := ctx.Instantiate(wheelSym)
fv, _ := inst.GetFeatureValue(ctx, "diameter")
result, _ := ctx.InvokeCalc(addSym, []Value{v1, v2}, scope)
```

Tier 5 (Actions):
```go
// Execute action to completion
results, err := ctx.ExecuteAction(myActionSym)
if err != nil { /* handle error */ }
result := results["result"]

// Or under another scheduling policy, refusing a spelling that names none
policy, err := runtime.ParseSchedulePolicy("seed:7")
if err != nil { /* *runtime.SchedulePolicyError */ }
if err := ctx.SetSchedule(policy); err != nil { /* runtime.ErrExploreUndriven for explore */ }
results, err = ctx.ExecuteAction(myActionSym) // the same run on every call

// Or every run: one fresh context per linearization over the shared model
explore, _ := runtime.ParseSchedulePolicy("explore:runs=64")
exploration, err := runtime.Explore(context.Background(), explore,
    func() (*runtime.Context, error) { return runtime.NewContext(shared, runtime.DefaultMaxSteps), nil },
    func(c *runtime.Context) (runtime.Outcome, error) {
        outputs, err := c.ExecuteAction(myActionSym)
        return c.ActionOutcome(outputs), err
    })
for _, o := range exploration.Outcomes {
    fmt.Println(o.Outcome, o.Linearizations, runtime.FormatChoices(o.Witness))
}
fmt.Println(exploration.Status()) // complete (6 runs), or the budget hit

// Or debug step-by-step
exec, _ := ctx.CreateActionExecutor(myActionSym)
exec.Initialize()
for exec.State() != StateCompleted {
    exec.Step()
    tokens := exec.Tokens()
    // inspect tokens
}
```

Tier 5 (State Machines):
```go
// Execute state machine
stateData, err := ctx.ExecuteState(stateMachineSym)
if err != nil { /* handle error */ }

// Or debug with events
exec, _ := ctx.CreateStateExecutor(stateMachineSym)
exec.Initialize()
for exec.State() != StateCompleted {
    exec.ProcessNextEvent()
    fmt.Printf("State: %s, Time: %f\n", exec.CurrentState(), exec.CurrentTime())
}
```

---

### `internal/workspace/model`

Workspace and document management.

**Key Types:**

- **`Workspace`** — Multi-file workspace
  - `AddDocument(name string, src *source.SourceFile) *Document`
  - `GetDocument(name string) (*Document, bool)`
  - `RemoveDocument(name string)`
  - `Index() *symbols.Index` — Global symbol index
  - `Diagnostics(name string) []diag.Diagnostic`

- **`Document`** — Single source file
  - `Name() string`
  - `Source() *source.SourceFile`
  - `Root() *ast.RootNamespace`
  - `Scope() *symbols.Scope`
  - `Version() int` — Increments on update

**Usage:**
```go
ws := model.NewWorkspace()
doc := ws.AddDocument("example.sysml", src)
diagnostics := ws.Diagnostics("example.sysml")
```

---

### `internal/workspace/libs`

Standard library bundling and caching.

**Key Functions:**

- `Load(name string) (*source.SourceFile, error)` — Load stdlib file
- `ListFiles() []string` — All stdlib files

Standard library is embedded in the binary using Go `embed.FS`.

---

## Frontend Packages

### `internal/frontend/lsp`

Language Server Protocol implementation.

**Key Type:**

- **`Server`** — LSP server
  - `Run(ctx context.Context, conn io.ReadWriteCloser) error`

**Transport:** stdio only. `sysml-lsp` also accepts `--stdio`/`-stdio` as an explicit no-op, because
standard language clients (including the bundled VS Code extension) name the transport on the command
line. Any other unknown flag is still rejected with exit status 2.

**Lifecycle (LSP 3.17):** `shutdown` is answered, after which every request other than `exit` is answered
`InvalidRequest` (`-32600`) and non-`exit` notifications are dropped. `exit` makes `Run` return and the
process terminate — status 0 after a preceding `shutdown`, 1 otherwise.

**Current Capabilities:**
- Document synchronization (open/change/close)
- Diagnostics (syntax + semantic errors)
- Hover (type info)
- Go to definition
- References
- Document symbols
- Workspace symbols
- Completion

**Usage:**
```go
ws := model.NewWorkspace()
srv := lsp.NewServer(ws)
srv.Run(ctx, stdio{}) // stdio implements io.ReadWriteCloser
```

---

### `internal/frontend/repl`

Interactive REPL implementation.

**Key Types:**

- **`Session`** — REPL session state
  - Accumulates declarations across inputs
  - Tracks runtime context and instances

**Entry Point:**

- `Loop(reader LineReader, out io.Writer, session *Session) error`

**LineReader Interface:**
```go
type LineReader interface {
    ReadLine(prompt string) (string, error)
}
```

**Meta Commands:**
- `%help`, `%list`, `%clear`, `%load <file>`
- `%search <substring>` — List the declared and library symbols whose qualified name contains the substring, with the kind of each
- `%builtins` — List the library functions the runtime implements directly, each with the package an import must name for its bare name to resolve
- `%instantiate <name>`, `%features <name>`, `%instances`
- `%eval <expr>`
- `%calc <name> [args...]` — Invoke calculation with arguments
- `%constraint <name>` — Evaluate constraint
- `%requirement <name>` — Evaluate requirement
- `%satisfy [name]` — Evaluate satisfaction assertions (`assert satisfy <requirement> by <part>;`), every one in the model or the ones a named element states
- `%eval-all [name]` — Evaluate every attribute value the model states under each definition and usage holding it, or those under a named element
- `%validate-all [name]` — Check every assertion about each usage a package declares and the objects it holds, or about a named usage or those a named package declares

**Usage:**
```go
session := repl.NewSession()
repl.Loop(reader, os.Stdout, session)
```

---

## SysML v2 API & Services `Query`

This section describes the structured API Query surface; [OSLC Query
text](oslc-query.md) is the second spelling over the same elements, and
[Which query is which](../manual/query-kinds.md) places both beside the
document queries, `Evaluate` and `solve`. Both spellings are translations
(`internal/doc/querytranslate`) into the document-query plans of
`internal/ir/queryplan`, executed by `internal/doc/queryexec` as the
`DocumentQueries` library's queries are: `where` becomes nested `WhereType`,
`WhereName` and `WhereFeature` operations, `select` a `Project`, `orderBy`
nested `OrderBy`s, so the three query spellings share one semantics and one
failure record.

The gRPC service implements the query surface the **SysML v2 API & Services**
standard defines, so a client that speaks that API — the
[`SysML-v2-API-Java-Client`](https://github.com/Systems-Modeling/SysML-v2-API-Java-Client),
the SysML v2 API Cookbook notebooks, MATLAB System Composer's `executeQuery` —
can filter a model OpenSysML parsed. The standard's schema is authoritative:
`api/openapi.yaml` in the Java client, components `Query`, `Constraint`,
`PrimitiveConstraint`, `CompositeConstraint`.

**Implementation:** `internal/frontend/grpc/query.go` (`Service.Query`, translating with
`internal/doc/querytranslate` and executing with `internal/doc/queryexec`), reported from
`GetServerInfo` as the `query` capability, with `orderBy` under `query_order_by` (a service
without it would ignore the field, so every client checks before sending a sorted query).
Python: `model.query(...)`
(`client/python/opensysml/query.py`). The JSON a hand-written client sends and
receives for this call is shown, captured, on
[the wire contract](wire-contract.md#query).

### The query model

```
Query          scope[]    elements to consider; empty is the whole loaded model
               select[]   properties to report; empty reports every one
               where      one Constraint; absent selects the whole scope
               orderBy[]  properties to sort by, in order of precedence; empty keeps declaration order

Constraint     PrimitiveConstraint | CompositeConstraint      (a protobuf oneof)

PrimitiveConstraint   property, operator (instanceOf = < <= > >= in), value[], inverse
CompositeConstraint   operator (and | or), constraint[2..*]    (nests arbitrarily)
```

The RPC takes the same shape, with the standard's JSON names preserved, so
translation from the standard's JSON is mechanical:

```proto
rpc Query(QueryRequest) returns (QueryResponse);   // api/proto/sysml.proto
```

A cookbook payload, sent verbatim through the Python client:

```python
model = opensysml.load("examples/vehicle.sysml")
model.query({"@type": "Query", "where": {
    "@type": "PrimitiveConstraint",
    "operator": "=", "property": "@type", "value": ["PartUsage"]}})
```

Each answered element is `@id`, `@type` and the selected properties it has. A
property an element does not have is **absent**, not empty. A row that is a
held object — a `where` of `@type` `in` an `elmt:` element id, see [OSLC
elements and objects](oslc-query.md#elements-and-objects) — also carries the
object's `path` (`Garage::car.wheels[2]`), the additive `QueryResultElement.path`
field, which is empty for a declared element. Named elements use
their qualified name as `@id`; an unnamed declaration uses the same positional
qualified name as the RDF and API-JSON export, such as `Demo::@4`. That ID can
also be used as a `scope`. A positionally identified element has no
`qualifiedName`. A named child of a positional element also uses the export's
positional path, such as `Demo::@0::wheel` for `wheel` inside an unnamed part;
its ID can also be used as a `scope`. A declaration requiring a positional
identity is omitted when its document cannot be parsed or exported, when its
positional name collides with a qualified name in the model, when more than one
declaration claims that name, or when its unnamed owner was omitted.

Neither is one declared inside an action body — a branch of an `if`, a loop body —
since the body is owned by no element and so names its declarations only locally
(`step`, not `Demo::Drive::step`): that name identifies no element and could not
be used as a `scope` (`TestQueryOmitsBodyLocalDeclarations`).

### Queryable properties

The properties are the ones the document-query `Project` reads
(`querytranslate.Table`, built reflectively from the metamodel's metaclass
declarations plus the evaluator-derived properties below), so a property the
metamodel declares for some metaclass — `body`, `satisfiedRequirement`,
`general`, `elementType` — is queryable by its KerML/SysML name even when it is
not in this table of the commonly asked-for ones, and is absent on the elements
whose metaclass lacks it, even when no answered element carries it; one whose
value no element of the model stands for (the `importedMembership` of a package
that imports a library) is absent too. A property no metaclass
declares is an `INVALID_ARGUMENT` error naming the nearest spelling, carrying the
[query outcome](../internals/design/query-outcomes.md) as a `QueryOutcome` status
detail — never a silently empty answer. The detail is bounded to fit a status
trailer: it carries the first eight failures, findings and path failures of a
fan-out (`failuresTotal`, `findingsTotal`, `pathFailuresTotal` count them all),
and each frontier lists at most eight members, features or kinds, the
spellings nearest the step's argument first, with the whole count in
`membersTotal`, `featuresTotal` and `kindsTotal`. Properties nest by `.`
(`owner.name`, `wheels.diameter`), reading the property of the related element
or the member of the held object the first segment names. An element-valued
property reports the element's `@id`; an expression element the metamodel
derives — a send's `payloadArgument`, `senderArgument`, `receiverArgument` —
has none, so it reports, compares and orders as written (`new Alarm(3)`), and
a path continues through it (`senderArgument.@type`, `senderArgument.referent.name`).

A connector — a connection, an interface, a binding — is a row whose
`sourceFeature` and `targetFeature` are the features its ends relate, so the port graph is
one scoped query. An end written as a chain (`connect a.p to b.p`) relates a chain feature
with no `@id`, reported as written (`a.p`); `sourceFeature.featureTarget` and
`targetFeature.featureTarget` are the ports themselves on either kind of end, and
`relatedFeature.featureTarget` in a constraint selects the connectors reaching a port. A
`transition` is a `TransitionUsage` row with its own `@id` (positional when unnamed),
`owner`, `source` and `target`.

| Property | Reports | Ordered |
|---|---|---|
| `@id` | The element's qualified name or export-compatible positional name, which is also how `scope` names it | |
| `qualifiedName` | The element's qualified name; absent for an element with a positional `@id` | |
| `@type` | The element's metamodel type (table below) | |
| `name` | The element's own name, the last segment of its qualified name | |
| `declaredName` | `name`, absent when the name is an effective name: one borrowed from a referenced feature, or the `~P` of the `ConjugatedPortDefinition` a `port def P` implies | |
| `shortName` | The element's effective short name (`<'HLR-R001'>` declares `HLR-R001`); absent when it has none | |
| `declaredShortName` | `shortName`, absent when the short name is borrowed from a redefined or subsetted feature | |
| `documentation` | The body text of the element's `doc` comment, delimiters and indentation removed; absent when undocumented. This single-valued record reports the first body of an element declaring several — a document query's `Project` carries every body | |
| `textualRepresentation` | The body text of each `rep` the element owns (`Element::textualRepresentation`, KerML §8.3.2.3), exact as `Comment::body` reads it, in declaration order; absent when it owns none. This single-valued record reports the first body of an element declaring several — a document query's `Project` carries every body | |
| `body` | The exact body (KerML §8.2.3.3.2 Note 1: delimiters, the opening line's white space and each later line's `*` margin removed, every other character kept) of a `comment`, `doc` or `rep` element itself (`Comment::body`, `TextualRepresentation::body`); absent for any other element | |
| `locale` | The `locale` string a `comment` or `doc` declares (`Comment::locale`); absent when it declares none, and for any other element | |
| `language` | The `language` string of a `rep` (`TextualRepresentation::language`); absent for any other element | |
| `owner` | Identity of the owning element; absent for a top-level element, whose owner is the document root | |
| `isAbstract` | `true`/`false` for a definition or usage; absent for anything else. A standard-library element carries its declaration on every load path (parsed, restored from the on-disk cache or decoded from the bundled snapshot), so it answers too | |
| `isIndividual` | `true`/`false` for a definition or usage (the `individual` modifier); absent for anything else, and present for a standard-library element as `isAbstract` is | |
| `type` | Qualified name of the resolved type of a typed feature; absent when untyped or unresolved | |
| `satisfiedRequirement` | The requirement a non-verification satisfy usage references, or the satisfy usage itself when it declares the requirement; absent when unresolved or not a satisfy usage | |
| `satisfyingFeature` | The feature a satisfy usage's subject is bound to: the one its `by` clause names (a feature chain, `by v.heater`, reports the feature the chain ends at), else the one a `bind` of the subject in its body names, else `Base::things::that`; absent when the `by` clause is unresolved | |
| `verifiedRequirement` | On a `verify` in an objective, the requirement it references, or the `verify` itself when it declares the requirement; on a verification case, the first requirement its objective verifies; absent when unresolved or on any other element | |
| `verifyingCase` | The verification case whose objective holds a `verify`; absent for a `verify` no verification case's objective holds and for any other element | |
| `elementId` | The `elementId` `Convert` writes for the element (qualified id form), read from a conversion of the model made once: a declared id as declared, a bundled library element's fixed id — a standard-library element's normative id, an OpenSysML extension's extension id (a library file's copy included) — any other the encoding of its qualified or positional name. It is the API JSON `@id` too, except in a model of several identity scopes, whose `@id` the scope qualifies. Absent for a library element a model gives an id of its own, which `Convert` references by name. A query reading it of a model `Convert` refuses is `FAILED_PRECONDITION`. Reported only when a query selects or constrains it, never by an empty `select`, since reading it converts the model | |
| `multiplicityLower` | Declared lower bound | ✅ |
| `multiplicityUpper` | Declared upper bound, `*` when unbounded | ✅ |
| `symbolKind` | The symbol kind `GetSymbol` reports as `SymbolInfo.kind` (`partDef`, `stateUsage`, `actionUsage`), present on every row, one with a positional `@id` included. It tells apart rows no `LookupSymbol` reaches; a transition is an `actionUsage` here and a `TransitionUsage` by `@type` | |
| `text` | `RequirementDefinition::text` / `RequirementUsage::text`: the body of the requirement's `doc`, as `documentation` reads it; absent for a requirement that states none. This single-valued record reports the first body. On any other element `text` names a feature of the model, as every name outside this table does | |
| `isActive` | On a `StateUsage`, `true` when the state is part of an active configuration of a state machine the query's session runs, `false` when it has never been entered or no session is supplied; absent for any other element. A declared or held feature of the same name is read first; `@isActive` always reads the evaluator's property. This single-valued record reports the first value | |
| `annotations` | The metadata annotations of the row as `<metadata>::<feature>=<value>` strings: the values the annotation bodies bind, including nested bindings reported by their path (`inner.label`), read for the whole row set in one pass rather than one symbol lookup per element; absent for an element no annotation binds. A declared or held feature of the same name is read first; `@annotations` always reads the evaluator's property. This single-valued record reports the first binding — a document query's `Project` carries every one | |
| `boundSubject` | On a case usage, the qualified name of the declaration its subject binds as a value (`subject :>> s = Structure::boilerAsMaintained;`, `subject s = Declaration;`, or a feature chain such as `config.target`) — the bound declaration, not the subject parameter itself and not the case's runtime object. Absent when no subject in its redefinition chain states a binding or names a declaration. A `subjectParameter` property (when the metaclass declares it) reports the parameter element; `boundSubject` reports what that parameter is bound to. OSLC text writes it `sysx:boundSubject` | |

### `@type` — symbol kind → metamodel type

Mapping OpenSysML's symbol kinds onto the standard's metamodel type names is the
substantive design decision here; `metamodelTypeNames`
(`internal/frontend/grpc/query.go`) is the single source of truth, refined per element by
`MetamodelTypeNameOf` for the kinds one kind spans several metaclasses for, and
`TestMetamodelTypeNameCoversEveryKind` keeps it total over every kind a parsed
declaration can have. A standard-library element restored from cache may carry no
kind at all, and then reports **no** `@type`: it is answered, but never matches a
`@type =` comparison (and is kept by the inverse of one).

| OpenSysML kind | `@type` |
|---|---|
| `package`, `namespace` | `Package`, `Namespace` |
| `partDef` / `partUsage` | `PartDefinition` / `PartUsage` |
| `attributeDef` / `attributeUsage` | `AttributeDefinition` / `AttributeUsage` |
| `referenceUsage` | `ReferenceUsage` (a usage declared with no kind keyword, `ref` included) |
| `itemDef` / `itemUsage` | `ItemDefinition` / `ItemUsage` |
| `occurrenceDef` / `occurrenceUsage` | `OccurrenceDefinition` / `OccurrenceUsage` |
| `portDef` / `portUsage` | `PortDefinition` / `PortUsage` |
| `interfaceDef` / `interfaceUsage` | `InterfaceDefinition` / `InterfaceUsage` |
| `connectionDef` / `connectionUsage` | `ConnectionDefinition` / `ConnectionUsage` |
| `flowDef` / `flowUsage`, `allocationDef` / `allocationUsage` | `FlowDefinition` / `FlowUsage`, `AllocationDefinition` / `AllocationUsage` |
| `actionDef` / `actionUsage`, `stateDef` / `stateUsage` | `ActionDefinition` / `ActionUsage`, `StateDefinition` / `StateUsage` |
| `calcDef` / `calcUsage` | `CalculationDefinition` / `CalculationUsage` |
| `constraintDef` / `constraintUsage`, `requirementDef` / `requirementUsage` | `ConstraintDefinition` / `ConstraintUsage`, `RequirementDefinition` / `RequirementUsage` |
| `caseDef` / `caseUsage` and the analysis / verification / use-case forms | `CaseDefinition` / `CaseUsage`, `AnalysisCase…`, `VerificationCase…`, `UseCase…` |
| `viewDef`, `viewpointDef`, `renderingDef`, `concernDef` and their usages | `ViewDefinition`, `ViewpointDefinition`, `RenderingDefinition`, `ConcernDefinition` and `…Usage` |
| `enumerationDef` / `enumerationUsage`, `metadataDef` / `metadataUsage`, `metaclass` | `EnumerationDefinition` / `EnumerationUsage`, `MetadataDefinition` / `MetadataUsage`, `Metaclass` |
| `comment`, `documentation`, `textualRepresentation`, `dependency` | `Comment`, `Documentation`, `TextualRepresentation`, `Dependency` |

Three kinds spell a metamodel type the notation's keyword does not name
directly. Each is the metaclass the pinned grammar's own production returns, so
none of the three is an approximation:

| OpenSysML kind | `@type` | Why |
|---|---|---|
| `individualDef` / `individualUsage` | `OccurrenceDefinition` / `OccurrenceUsage` | `IndividualDefinition returns SysML::OccurrenceDefinition` (`SysML.xtext`): an individual *is* an occurrence, with `isIndividual` set. The metamodel has no individual class to report |
| `connectorEnd` | `ReferenceUsage`, or `PortUsage` on an interface | `ConnectorEnd returns SysML::ReferenceUsage` and `InterfaceEnd returns SysML::PortUsage` (`SysML.xtext`), so the end is named by the connector that declares it — `MetamodelTypeNameOf` reads the owning declaration to tell the two apart |
| `alias` | `Membership` | `AliasMember returns SysML::Membership`: an alias is a named membership, not an element of its own |

One kind reports a type only when the model being queried declares it.
`kerMLType` covers KerML's `class`, `struct`, `assoc`, `behavior`, `predicate`
and `interaction`, which are distinct metaclasses the symbol kind does not
record; `MetamodelTypeNameOf` recovers the metaclass from the declaration's
keyword. A `kerMLType` restored from the library cache carries no declaration and
so reports no `@type`, like any cached element whose kind was not retained.

### Comparison semantics

Where the standard is vague, these are the choices this implementation makes:

- `=` compares the property's value as the document-query evaluator compares a
  `WhereFeature` operand — a number as a number, a boolean as `true`/`false`, text
  lexically — and matches if it equals **any** of the listed values, each
  alternative one filter whose rows are kept in source order. The standard writes
  one value and its clients write a list for `@type`; one value is the degenerate
  case of the same rule. `@type` is a `WhereType` (exact) and `name` a `WhereName`.
- `>`, `>=`, `<` and `<=` compare numbers, and require exactly one operand and a
  numeric property (the `multiplicity*` pair, or a model attribute reached by
  path). A text or boolean property, more than one operand, or an operand that is
  not a number is an `INVALID_ARGUMENT` error, not a false verdict. `*` parses as
  infinity, so `multiplicityUpper > 1` holds for an unbounded feature, and the
  inclusive forms hold at the bound itself (`multiplicityLower <= 2` selects
  `attribute x : Real [2..*]`).
- `in` is membership of the property's value in the listed values — the same
  verdict `=` gives a list, under the operator the standard spells it with. An
  empty list is malformed. `@type in [<urn:sysmlv2:element:…>]`, with the id the
  RDF export writes for an element (`rdf.EncodeElementID`), selects the held
  objects of that element (`Objects`) rather than declared elements; it takes
  element ids only, is not negated, and is the whole `where` or a term of its
  `and` (two such terms keep the objects both select). A `scope`, which names
  declared elements, does not narrow held objects and is refused with one.
- `instanceOf` applies to `@type` only, and asks the metamodel rather than the
  text: the element's metaclass must **conform to** one of the listed metaclasses
  through the library's reflective metaclass hierarchy
  (`semantics.Model.InstanceOf`), so a `PartUsage` is an instance of `Usage`,
  `Feature` and `Element`, while `@type = Usage` matches nothing (no element's
  metaclass is the abstract `Usage`). A metaclass the library does not declare,
  or `instanceOf` on any other property, is an `INVALID_ARGUMENT` error.
- A `CompositeConstraint` combines **at least two** constraints, as the standard's
  `constraint : Constraint [2..*]` says; an empty or one-member list is malformed
  (write the one constraint on its own).
- An element that *has no value* for the property fails the comparison
  (`WhereFeature` with `tolerate=true`); this is a fact about the element, not a
  fault in the query.
- `inverse` negates the verdict of its own constraint, so a constraint and its
  inverse partition the scope.
- `and` nests one operation inside the next; `or` keeps the rows any member
  keeps, in source order (`Except` of the rows no member kept), so a disjunction
  never reorders or duplicates its scope.
- The whole `where` tree is judged **before** any element is read, so a fault in
  it — an unknown property, a missing operator, an empty or one-member composite,
  `>` on an unordered property, `instanceOf` of an undeclared metaclass — is
  reported whatever the scope holds, including a model that declares nothing
  (`TestQueryFaultIsReportedWithNoElementsToConsider`), and wherever it sits,
  including under an already-decisive sibling.
- `scope` considers each named element **and everything nested inside it**, in
  declaration order, parents first; a name the model does not have is an error.
  An empty scope enumerates the parsed document (not the standard library, which
  is reachable by naming a library element as a scope).
- `orderBy` sorts the matched elements by the listed properties in order of
  precedence, each **ascending**: the first property orders, each later one
  breaks the ties of those before it, and declaration order breaks the last
  ones (the sort is stable). An unknown property is an `INVALID_ARGUMENT`
  error, as it is in `select` and `where`, even when nothing would be sorted.
  Each property is one `OrderBy` operation, applied in reverse precedence so the
  stable sort keeps the later keys within equal earlier ones. Comparison per
  property is the evaluator's (`queryexec` `OrderBy`, `missing="first"`): an
  element without the property precedes every element with it; numbers compare
  as numbers with `*` the greatest, so `1 < 9 < 10 < *`; text compares
  byte-wise, which puts `false` before `true` and capitals before lower-case
  names. Sorting by a property `select` leaves out does not add it to the
  answer. The same operations order OSLC `oslc.orderBy`.

### Not supported — by design of the standard

The standard's query model is deliberately weak, and this is an interop
surface; the [document queries](../manual/query-kinds.md) are the expressive
one:

- **No transitive closure.** There is no "all elements under X" and no
  "everything that specializes Y": a property path (`owner.name`,
  `general.qualifiedName`) reads one step, and containment is otherwise
  expressible only as a `scope`.
- No `owningProject` / `@id` on the query resource (single-model service, no
  project or commit store), and no paging of results — elements come back in
  `orderBy` order, or declaration order without one.

---

## Native documents and views over gRPC

The native document pipeline — document queries (`calc def` specializing
`DocumentQueries::Query`) and documents (`part def` specializing
`DocumentQueries::Document`) — is served by two RPCs, so a CI pipeline or an
external tool can run what `%run-query` and `%render-document` run without a
REPL or a script:

```proto
rpc RunDocumentQuery(RunDocumentQueryRequest) returns (RunDocumentQueryResponse);
rpc RenderDocument(RenderDocumentRequest) returns (RenderDocumentResponse);
rpc RenderView(RenderViewRequest) returns (RenderViewResponse);
rpc ExportGraphs(ExportGraphsRequest) returns (ExportGraphsResponse);
rpc RunRuns(RunRunsRequest) returns (RunRunsResponse);
rpc SelfCheck(SelfCheckRequest) returns (SelfCheckResponse);
rpc RecordRun(RecordRunRequest) returns (RecordRunResponse);
rpc ImportData(ImportDataRequest) returns (ImportDataResponse);
rpc EditElements(EditElementsRequest) returns (EditElementsResponse);
rpc ImportDiagram(ImportDiagramRequest) returns (ImportDiagramResponse);
rpc CompareResults(CompareResultsRequest) returns (CompareResultsResponse);
rpc CheckBehavior(CheckBehaviorRequest) returns (CheckBehaviorResponse);
```

**Implementation:** `internal/frontend/grpc/docquery.go` (`Service.RunDocumentQuery`,
`Service.RenderDocument`), reported from `GetServerInfo` as the
`document_query` and `render_document` capabilities, and `inline_document_query`
for a query written in the request. Python:
`model.run_document_query(...)` and `model.render_document(...)`
(`client/python/opensysml/document.py`). The JSON shape of a binding and of the
result table, captured, is on [the wire contract](wire-contract.md#rundocumentquery).

`RunDocumentQueryRequest.as_view` and `QueryRequest.as_view` ask for the answer written as a
`QVTSView::QueryResult` view as well ([QVTS guide](../guide/qvts.md#write-the-answer-as-a-view)):
the response's `result_view` is the SysML text declaring it, a string that is empty when the
request did not ask, and a query that fails with a `QueryOutcome` detail carries a
`QueryResultView` detail beside it, whose `text` is the view. `RenderViewResponse.header` holds such a view's
four attributes as `RenderHeaderField`s, and `RenderViewRequest.form` writes it into
`RenderViewResponse.text` as a document of that header and its rows in `markdown`, `html` or
`asciidoc`, besides the forms every view takes: `markdown` on a `QVTSView::QueryResult` view is the
header-and-rows document, and `html` or `asciidoc` on a view of another definition is refused
with `INVALID_ARGUMENT` as any form its kind is not written in. All of it is advertised as
`query_result_view`, and the document forms need `render_view_form` as well; a service without
the capability does not know the fields, so a client checks the capability before asking.

Every `RenderNode` carries a `shape` naming the notation outline derived from the element's
metaclass and the rendering kind: `rectangle` (a definition), `rounded` (a usage), `stadium`
(a case), `actor`, `note`, `diamond`, `circle`, `ring`, `cross`, `bar`, `history` or `item`.
A canvas can draw a use case, requirement or actor without parsing a written diagram form. The
field is additive — written forms are byte-for-byte unchanged — and gated by `render_node_shape`:
a service without it leaves `shape` empty. The same field is carried by the JSON-RPC engine's
`RenderViewResponse`, by `opensysml/render` in the language server, by the typed Go, Python,
Node, Java and Rust clients, and as a declared capability in Julia and MATLAB.

Both name a loaded model by its hash and a definition by qualified name, and
compose the engine packages the REPL and CLI compose — `queryplan` →
`queryexec` for a query, `docplan` → `docir` → `docrender` for a document — so
the rows and the Markdown are the ones those surfaces produce, in the same
deterministic order.

`RunDocumentQuery` takes typed parameter bindings — an element by qualified
name, an object the service holds, a string, an integer, a real, a boolean, or
a list of these for a multi-valued parameter — and answers the projected column
names and typed rows: each row's element and each cell's values, an element
carried as its qualified name plus its metamodel type (the `@type` mapping
above), an object as its id, its path and the usage it stands for.

The query is named in `query_id` or written in `inline_query` — never both, and
one is required. An inline query is the result expression a `calc def`
specializing `DocumentQueries::Query` would hold,
`Project(WhereType(Descendants(Named("Vehicles")), "PartUsage"), ("name", "mass"))`,
parsed as the body of an anonymous query definition beside the model and planned
by the same `queryplan` compiler: the `DocumentQueries` library is imported, the
model's own names resolve, and the objects the service holds for the model stand
behind `Objects`, `Verdicts`, `States` and `Events`. The field is additive (`4`)
and needs the `inline_document_query` capability; a service without it refuses the
field with `UNIMPLEMENTED`. Text that does not parse or plan is `INVALID_ARGUMENT`,
its message positioned within the expression (`inline query 1:30: expected ')'`)
and never a diagnostic of the model; a failure while running maps as a named
query's does, with the same `QueryOutcome` detail, so a path or model fault is
never an empty table. The clients spell it `Client.RunInlineDocumentQuery` (Go),
`Model.run_document_query(inline_query=…)` (Python),
`Model.runInlineDocumentQuery` (Node, Java), `Model::run_inline_document_query`
(Rust), `run_document_query(model; inline_query=…)` (Julia),
`runDocumentQuery(model, '', 'inlineQuery', …)` (MATLAB) and
`Model.RunInlineDocumentQueryAsync` (.NET), each checking the capability before
sending.
`RenderDocument` takes no bindings, because a document binds its queries'
parameters in the model; it answers the rendered CommonMark Markdown,
byte-identical to `-render-document` on the same model. Its `form` field
(`markdown`, the default, `html` or `asciidoc`) picks the HTML backend's
standalone page instead, answered in `html` and byte-identical to `-doc-form
html`, or the AsciiDoc backend's document, answered in `asciidoc` and
byte-identical to `-doc-form asciidoc`; asking for HTML needs the
`render_document_html` capability and AsciiDoc the `render_document_asciidoc`
capability, and PDF is not offered, since it needs the CLI's converter
toolchain. Go picks the form with
`RenderDocument(ctx, model, id, opensysml.WithDocumentForm(opensysml.DocumentFormHTML))`
(`DocumentFormMarkdown`, the default, `DocumentFormHTML` or `DocumentFormAsciiDoc`) and Python
with `model.render_document(id, form="html")`; each checks the form's capability before sending.

`RenderView` answers a named view or targeted pseudo-view as ordered nodes,
edges, table and matrix rows, notes, source spans and optional canvas/geometry/style data,
using the engine renderer's `view.Data` rather than diagram pictures. Every node, port and edge
also carries `element_id`: the id the API element form writes for the element it stands for, a
relationship edge's own relationship element included, which `GetElementProperties` reads back
and the written forms link to through `{id}`. It is distinct from the render-local `id` that
names a node within one rendering, so a canvas can address an element by `element_id` without
resolving its identity again. The WebAssembly engine's answer carries none. Its
`ports` field is empty or `minimal` by default; `full` includes all declared
ports. Its `show` field names the
[optional notation elements](../project/view-rendering-forms.md#optional-notation-elements)
to draw besides those the view's rendering shows — `parameter-symbols`,
`port-symbols`, `compartments`, `edge-labels`, `keywords`, `multiplicities`,
`typings`, `qualifiers`, `annotations`, or `all` — and the response's `shown` lists the ones
drawn; a name none of them has is refused with `INVALID_ARGUMENT` naming the
elements there are. It is advertised by `render_view`, and a service without
that capability refuses the request with `UNIMPLEMENTED`.
Its `depth` field draws that many levels of nested elements below each exposed
element, overriding the view's own `depth`; `0` draws every level the view allows.
Its `compartments` field folds a tree rendering's owned members into compartment rows of their
owner as `sysml -render-compartments` does: `""` or `"positioned"` (the default) the layout-less
members of a tree some `Layout` positions alone, `"most"` every owned usage no `Layout`, nested
definition or package keeps a node, `"ports"` the port usages with the ports nested under them;
another name is refused as `INVALID_ARGUMENT` naming the three. A row comes back as a node whose
`compartment` names the compartment of its `parent` it is drawn in (`attributes`, `parts`, `ports`,
…), empty for a node drawn as a box.
Python exposes this as `model.render_view(view_name, ports="minimal", show=None, depth=0,
compartments="positioned")`,
returning a typed `RenderedView` whose `shown` lists the elements drawn; Rust as
`Model::render_view_showing(name, ports, &["edge-labels"])` and
`Model::render_view_folded(name, ports, &[], 0, RenderViewCompartments::Most)`; Go as
`RenderView(ctx, model, name, opensysml.WithShow("edge-labels"), opensysml.WithDepth(1),
opensysml.WithCompartments("most"))`
with the result's `Shown`; Node as `model.renderView(name, { compartments: "most" })`.

Its `roles` field says how the actors and subjects of cases are drawn, as `sysml -render-roles`
does: `""` or `"separate"` (the default) each role of each case as a node of its own, as the
notation draws them; `"shared"` the actors, and the subjects, that have the same name and type in
several cases as one node, every case keeping its own edge to it; another name is refused as
`INVALID_ARGUMENT` naming the two. The nodes, the edges and the `text` of a written form are drawn
alike. `shared` is advertised by `render_view_roles`: a service without it refuses it with
`UNIMPLEMENTED`, and one older than the field would draw the roles separate, so the clients check
the capability before sending. Python exposes it as `model.render_view(name, roles="shared")`,
Go as `opensysml.WithRoles("shared")`, Node as `model.renderView(name, { roles: "shared" })`, Rust as
`Model::render_view_with_roles(name, ports, &[], 0, compartments, RenderViewRoles::Shared)`, Java as
`model.renderView(name, ports, show, depth, compartments, RenderViewRoles.SHARED)`, .NET as
`RenderViewOptions.Roles`, Julia as `render_view(model, name; roles="shared")` and MATLAB as
`renderView(model, name, 'roles', 'shared')`.

Its `form` field also writes the rendering as diagram or table source, answered in the
response's `text` beside the data: `text`, `mermaid`, `dot`, `plantuml`, `d2` and `drawio` for a
graph-shaped view, `text`, `markdown`, `csv` and `tsv` for a table or matrix. The text is byte for
byte what `sysml -render <view> -render-form <form>` writes for the same model (the `text` form at
no particular width), so a program gets Graphviz, Mermaid, PlantUML, D2 or draw.io source without
running the `sysml` binary. Empty, the default, writes none and `text` stays empty. The two SVG
forms draw a recorded run, not a model view, and are not taken. A form there is none of, or one
the view's kind is not written in (DOT of a table), is refused with `INVALID_ARGUMENT` and the
message the CLI prints, naming the forms there are. The writer's options ride beside it, each
named as its CLI flag names it and each refused with `INVALID_ARGUMENT` when it names nothing:

| Field | CLI flag | Values |
|---|---|---|
| `palette` | `-render-palette` | a palette name (including `carbon`, `tableau`, and `none`); Blueprint and Editorial DOT default to `okabe-ito` |
| `style` | `-render-style` | `blueprint` (DOT default), `editorial` (DOT), `pilot` (Mermaid default), or `cameo` (DOT and Mermaid) |
| `lines` | `-render-lines` | `splines` (the default), `ortho` or `polyline` |
| `direction` | — | `TB`, `LR`, `RL` or `BT`; empty leaves each kind's default, as the CLI does |
| `link` | `-render-link` | a source link template over `{file}`, `{line}`, `{col}`, `{qname}`, `{id}` |
| `unplaced` | `-render-unplaced` | `omit` (the default) or `strip` |

`ports`, `show`, `depth` and `compartments` shape the data and the written form alike. DOT under
`lines` `ortho` is laid out with the Graphviz `dot` of the host answering the call (found through
`OPENSYSML_DOT` or on `PATH`), else on a grid under the notice the CLI writes; a WebAssembly build
starts no process and always takes the grid. A model
parsed from content rather than a file has no source location to link, so `link` and draw.io's
per-cell source links are then left out. `form` and these options are advertised by
`render_view_form`: a service without it refuses them with `UNIMPLEMENTED`, and one older than the
fields would ignore them, so the clients check the capability before sending. Go exposes them as
`RenderView(ctx, model, name, opensysml.WithForm(opensysml.ViewFormDOT), opensysml.WithPalette("okabe-ito"))`
with `WithStyle`, `WithLines`, `WithDirection`, `WithLink` and `WithUnplaced`, the written form in
the result's `Text` and the form names as `opensysml.ViewForms()`; Python as
`model.render_view(name, form="dot", palette="okabe-ito")` with the result's `text`. The other
clients carry the fields in their generated messages. `sysml-mcp`'s `render_model_view` takes the
same fields, and the JSON engine (`sysml-engine`, `sysml-wasm`) answers `RenderView` the same way.

`ExportGraphs` answers the lowered graph of an action or state machine — the
subject's `ActionGraph`/`StateGraph` IR and that of every behavior it performs —
as the canonical `graphs:1` JSON an external analysis engine is sent
([the `graphs:1` model form](external-engines.md#the-graphs1-model-form)):
`content` is the JSON with one trailing newline, `version` its `version` field,
`subject` the qualified name as resolved. It is what `sysml -graphs <subject>`
and `%graphs <name>` write, produced by `modelform.GraphsOf` from the same
lowering the runtime executes, so a tool that drives work from a model — a
workflow generator reading its steps, flows and successions — reads the
executed form rather than the notation. The subject may be an action or state
machine, definition or usage, by qualified name; one no element is named by is
`NOT_FOUND` (`symbol not found: <subject>`), one that is no behavior is
`INVALID_ARGUMENT`, as is one the model declares more than once — a declaration
of the model's shadows the library's of the same name, but two of the model's
denote nothing.
It is advertised by `export_graphs`. Python exposes this as
`model.export_graphs(subject)`, returning a typed `Graphs`.

`CheckBehavior` searches every schedule of an action or state machine, as
`sysml -check-property` does, through the same `analysis.Registry.Check` the
CLI and REPL call. Exactly one of `action_symbol_id` and `state_machine_symbol_id`
names the behavior; `inputs` and `performer_symbol_id` bind it as `ExecuteAction`
does. The CLI's flags are the request's fields under the same names:
`check_property` and `check_assume` name constraints or requirements,
`check_diverge` features whose final value the schedule may decide
(`this.<name>` is the performer's), `check_input` the inputs the symbolic engine
ranges over, `check_witness` asks for each witness's file, and `check_depth`,
`check_states`, `check_unroll` (counts; 0 is the engine's default) and
`check_timeout` (seconds; 0 is none) bound the search. A negative bound, a
non-finite timeout, both or neither behavior named, or an unknown `engine` is
`INVALID_ARGUMENT`; a behavior, property or performer the model lacks is
answered in band through `error`, as a run's would be. The answer is the report
as data, not a string dump: `verdict` (`holds`, `fails`, `undecided`), `lines`
(the report as the CLI prints it), `search` (states, moves, depth, the bounds
hit, horizon, scope), each `violations` entry (kind, property or error, depth,
probability) and each `divergences` value and `finals` outcome with the
`CheckWitness` that replays it — a `schedule` any run accepts, its draws and
choices, and the witness file's name and content when asked for — plus the
symbolic engine's `claim`, `free_inputs`, `assumptions`, `witness` and
`contrast`, and `engine`/`strength`/`bounds` as every analysis answer carries
them. It is advertised by `check`. Python exposes this as
`model.check_action(action, properties=[...], diverge=[...], ...)` and
`model.check_state_machine(...)`, returning a typed `CheckResult`.

Both run over the model's runtime and the objects it holds. `Instantiate`
creates an object for the model named by hash and the service keeps it, under
the qualified name it was instantiated as, for as long as the model stays
cached — the counterpart of the session `%instantiate`/`-instantiate` fill
([Objects the session holds](../manual/query-cookbook.md#objects-the-session-holds)).
A binding names a held object by the id `Instantiate` answered (`instance_id`)
or by a path (`path`): the usage name (`car`, `Garage::car`), the id (`#2`), or
a walk through feature values from either (`car.wheels[2]`, `#2.wheels[2]`;
indexes count from 1), exactly what `%run-query` accepts. Given both, the path
is followed and must reach the object with that id. Instantiating a name again
makes the name denote the new object; the earlier one stays held, reached by
id. What one model holds is bounded: `OPENSYSML_GRPC_MAX_HELD_OBJECTS`
(default `10000`, nested objects counted) is the most objects a cached model
keeps for one principal, of the 64 principals it keeps objects for, and an
`Instantiate` whose objects would pass it — at the root or at a
part under it — fails whole with `RESOURCE_EXHAUSTED` naming the variable,
leaving none of them; a query or render that materializes a part past the
bound fails the same way. A principal's objects are released together when
the model leaves the cache, or when the model holds objects for 64 principals
and another principal's `Instantiate` needs the room: a population holding
nothing goes first, else the one used longest ago, and its ids answer
`NOT_FOUND` afterwards. A call that only reads releases none
([Environment variables](environment.md)). A row that is an object
is answered as an object (`DocumentObject`) — its id, its path and the usage
element it stands for — and so is an object-valued cell such as `car.engine`
or the two entries of `car.wheels`.
`DocumentQueries::Objects(type = T)` enumerates what the model holds, named
objects by qualified name then displaced ones by id, and answers no rows before
the first `Instantiate`; a document rendered after one reports the objects'
current values rather than their declared defaults.

A query over `Verdicts` runs over the same population — the held object a
binding names, or the element as declared — and answers its rows as verdict
values (`DocumentVerdict`): the assertion checked as an element value, its kind
and text, the path of the object checked, the verdict (`holds`, `violated`,
`undecided`), the condition found false, the reason, and the verdict kinds of
the verification cases verifying the requirement. A verdict is answered, never
bound — a binding carrying one is `INVALID_ARGUMENT`
([Which constraints and requirements hold](../manual/query-cookbook.md#which-constraints-and-requirements-hold)).

Go: `opensysml.ObjectByID(id)` and `opensysml.ObjectByPath("car.wheels[2]")`
bind, and an answered `opensysml.Object` carries `ID`, `Path` and `Element`;
a row over objects sets `Row.Object`. Python: `ObjectRef(id=2)`,
`ObjectRef(path="car.wheels[2]")` bind, and an answered `ObjectRef` carries
`id`, `path` and the usage as `element`; a row over objects sets `row.object`.

Failures keep the engine's message, append the declaring document where the
failure carries provenance, and map onto status codes by whose fault they are:
an unknown model or an unknown query/document is `NOT_FOUND`, as is an object
binding naming an id or a usage no `Instantiate` created — while the model
holds no objects at all, the message says so and names the RPC that creates
one; a symbol of the wrong kind, a malformed request, or a wrong binding
(unknown, missing, mistyped, wrong multiplicity, naming an element the model
does not have, an object path that does not reach an object — a namespace, a
scalar feature, an index out of range — or an object bound with both an id and a
path that reaches a different object) is `INVALID_ARGUMENT`; an exhausted visit
or invocation budget is `RESOURCE_EXHAUSTED`, as is an `Instantiate`, query or
render that would take a model past the most objects it holds; an operation
the engine does not execute — a fault in the model's own definitions rather
than in the request — is `FAILED_PRECONDITION`;
and a request the service lacks the capability for is `UNIMPLEMENTED`, naming
it.

Known limitations: the response carries no provenance for *successful* rows
(only failures name their source), and the document IR is not exposed in a
structured form — Markdown, HTML under the `render_document_html` capability
and AsciiDoc under the `render_document_asciidoc` capability are the document
forms served; the PDF form `sysml -render-document
-doc-form pdf` writes is not.

---

**Implementation:** `internal/frontend/grpc/runs.go` (`Service.RunRuns`),
`internal/frontend/grpc/selfcheck.go` (`Service.SelfCheck`),
`internal/frontend/grpc/record.go` (`Service.RecordRun`).

`RunRuns` runs an action or a Monte Carlo case repeatedly, as `sysml -runs N`
does, through the same runtime sweep the CLI and REPL call. Exactly one of
`action_symbol_id` and `analysis_symbol_id` names what runs; `runs` is the
count; `inputs`, `performer_symbol_id`, `subject_symbol_id`, `arguments` and
`named_arguments` bind it as `ExecuteAction` and `RunAnalysis` do. The CLI's
flags are the request's fields under the same names: `seed` starts the
random draws (required unless `draws` fixes them as `min`, `max` or
`average`), `clock_step` paces a timed action and `observe` names the
action's features to table (a Monte Carlo case tables its `observed`
attribute). The answer is one `SweepRow` per run, the `observables` with a
`RunDistribution` each (count, min, max, mean, deviation, percentiles,
histogram and, for a non-numeric feature, the counted values), the CLI's
`lines`, and for a Monte Carlo case its `outputs`, `verdicts` and
`unconcluded` reason, the `seed` used, the `instances`, `diagnostics` and the
engine's standing. An unseeded random run, a count below one or a request
naming both an action and a case is `INVALID_ARGUMENT`; an action or case the
model lacks is answered in band through `error`. The service advertises this
method as the `runs` capability.

`SelfCheck` applies every constraint of the `SysMLValidation` rule package —
and of each package `self_check_package` adds — to the model's own elements,
as `sysml -self-check` does, through `internal/workspace/selfcheck.Run`. The
answer carries the `status` (`holds` or `fails`), each `SelfCheckFinding`
(status, subject, location, constraint, element, message, line), the counts
of `elements`, `checks`, `violations`, `unevaluated` and
`evaluation_errors`, the `applications` made per constraint, the CLI's
`summary` line and the model's `diagnostics`. A rule package the model lacks
is answered in band through `error`. The service advertises this method as
the `self_check` capability.

`RecordRun` runs a case and records the result into the model, as
`sysml -record-run` does, through `internal/exec/analysis/record`:
`analysis_symbol_id` names the case, `subject_symbol_id`, `arguments` and
`named_arguments` bind it, `ranges` make it a sweep (one record per row),
`runs` and `seed` a Monte Carlo sample (one record per run and the sample's
conclusion), and `record_into` names the package the records go to
(`Records` when empty, created when absent). The answer carries the `run`,
`sweep` or `sample` result as the matching RPC would answer it, the `package`,
the record `definition` and `records` generated, their `source`, the edited
or new document (`content`, `documents`), the rows or runs `skipped` with
their `reasons`, `diagnostics`, and the `model_hash` of the recorded model
the service now holds. Because recording rewrites the model's documents, the
request must set `accept_documents`; a case or subject the model lacks, or a
record that would leave the model with new errors (the model is then left
unchanged), is answered in band through `error`. The service advertises this
method as the `record_run` capability.

**Implementation:** `internal/frontend/grpc/importdata.go` (`Service.ImportData`),
`internal/frontend/grpc/importdiagram.go` (`Service.ImportDiagram`),
`internal/frontend/grpc/compare.go` (`Service.CompareResults`).

`ImportData` sets the feature values tabular or JSON data assigns, as
`sysml -import` does, through `internal/workspace/dataimport`, the lowering
the REPL's `%import` calls. Each `DataImport` in `imports` is one file: its
`name` (whose extension selects CSV, TSV, JSON or JSON Lines unless
`import_format` does), its `content`, and an optional `import_map` (the
`-import-map` file's content) naming which column sets which feature; the
files are imported in order. `import_as` is the `-import-as` mode (`values`,
the default and the only one so far), `import_dry_run` reports without
changing the model, and `accept_documents` accepts a multi-document model's
edited documents as `ApplyEdits` does. The answer carries one `ImportedFile`
per import with its `values` and `elements` counts and every `ImportedValue`
(`element`, `feature`, `value`, `redefines` for an inherited feature, `where`
the assignment went, and the `description` the REPL prints), the edited
`content` or `documents`, the `model_hash` of the imported model the service
now holds (unset on a dry run) and `diagnostics`. A request naming no file
is `INVALID_ARGUMENT`; a row naming an element or feature the model lacks, a
value the feature cannot take, a library element, or an edit that would leave
the model with new errors is answered in band through `error` with nothing
changed — on a dry run too, which validates each file's edited model as an
import does. The service advertises this method as the `import_data` capability.

`EditElements` (`internal/frontend/grpc/editelements.go`, `Service.EditElements`)
makes a transaction of element changes: `set` an element's `declaredName`,
`value` or `documentation`, `create` an element in an owner or a document
root, and `remove` an element with what it owns. An element is named by
qualified name, by element id, or by the `handle` of an earlier `create` of
the same transaction. The changes are lowered to the source edits `ApplyEdits`
makes and applied in order, each on the notation the ones before it left, and
the model they leave is validated once, after the last of them, so any order
that ends valid is accepted: a usage before its type in another document, an
element before what refers to it when the transaction removes or rewrites the
reference too. An element declaring no name is set and removed by its element
id, and changes that cannot affect one another are made in one reading of
their document. A change the model refuses is
answered in band through `error`, `failure` and `change_index` with nothing
changed. `check` answers the report (`text_edits`, `created`, `removed`,
`findings`) and keeps nothing; a commit also caches the edited model and
answers its `model_hash` and edited `documents`. The service holds no
transaction between calls, so a client aborts by sending nothing. The Go client
wraps it as `Client.EditElements`, whose `ElementEdit` collects changes for
`Check`, `Commit` and `Abort`. The service advertises this method as the
`element_edits` capability; see the [wire contract](wire-contract.md#editelements-a-transaction-of-element-changes).

`ImportDiagram` reads a draw.io file back into the model, as
`sysml -import-diagram`, the LSP's `opensysml/importDiagram` and the REPL's
`%import-diagram` do, through the same reader and model editor
(`view.ReadDrawio`, `Rendering.ImportDrawio`, `edit.ImportDrawio`). `content`
is the text of a file `RenderView` wrote with `form` `drawio` and a user
edited in draw.io; the service renders the view the page names again, diffs
the file against that rendering and applies what differs as one edit: a moved,
resized, restyled or rerouted cell becomes the view's `DiagramLayout`
metadata, a retyped label a rename, a note or picture its text or location.
`view` picks the page of a file with several, `inline` writes each placement
on its element so it holds in every view, `dry_run` plans without changing the
model, and `accept_documents` accepts a multi-document model's edited
documents as `ApplyEdits` does. `structure` lets the file author the model as
`sysml -import-structure` does (`view.ReadDrawioAuthoring`,
`Rendering.AuthorDrawio`): a shape or line drawn in draw.io is declared and an
element whose cells were deleted is deleted, each answered first among the
edits with `kind` `add`, `connect` or `delete`. The answer names the `view`, lists every
`DiagramEdit` applied (`kind`, `target`, `new_name`, `label`, `cell`), the
`unmatched`, `unknown` and `deleted` cells it left alone, its `notices`, the
edited `content` or `documents`, the `model_hash` of the imported model the
service now holds (unset on a dry run and when nothing differs) and
`diagnostics`. A rename the model refuses — the name is taken, a reference
would be captured — is reported in `notices` and holds none of the other
edits back; any other refusal is answered in band through `error` with
nothing changed. The service advertises this method as the `import_diagram`
capability and `structure` as `import_diagram_structure`; without the latter a
request that sets the field is refused with `UNIMPLEMENTED`.

`CompareResults` runs the configurations a SysML v1 tool's results index
names and tables the tool's distributions beside the runs', as
`sysml -compare-results` does, through `internal/exec/simresults`, the
reading and comparison the REPL calls. `results` is the index as
`-migration-results` writes it; `actions` selects configurations by name or
id (all when empty); `runs`, `seed`, `draws` and `clock_step` are the CLI's
flags under their names (`runs` of 0 runs as many as the tool stored; an
unseeded random configuration is reported unresolved, as `RunRuns` refuses
it); `observe` maps a stored observable onto the feature that produces it;
`engine` picks the engine. The answer carries one `ConfigurationComparison`
per configuration — its `status` (`holds`; `fails` when a run failed;
`undecided` when an observable could not be compared or none stood against
anything, which a note says; `unresolved`), what left it `unresolved`, the `stored_runs` and `stored_snapshots`, the `runs` made
and `completed`, the `draws`, `seed` and `clock_step` used, one `SweepRow`
per run with the `instances`, and per observable the tool's and the runs'
`ComparedDistribution` (count, min, mean, p50, p90, max, deviation), the
signed relative `difference` of each statistic, the analysis case's
`declared` statistics beside the tool's, and `notes` such as a tool's
summaries that cannot be of one model — with the `errors`, `notes` and the
CLI's `lines`, then the index's `source`, `diagnostics` and the engine's
standing. A malformed index, a count below zero and an unknown draw mode are
`INVALID_ARGUMENT`. The service advertises this method as the
`compare_results` capability.

## Usage Examples

### Parse a File

```go
import (
    "github.com/Open-MBEE/OpenSysML/internal/syntax/source"
    "github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
)

src := source.New("example.sysml", []byte(`
    part Wheel {
        attribute diameter : Real;
    }
`))

p := parser.New(src)
root := p.ParseFile()
// root is always non-nil, check root.Errors for parse errors
```

### Build Symbol Table

```go
import (
    "github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

idx := symbols.NewIndex()
idx.AddDocument("example.sysml", root)
scope := idx.DocumentRoot("example.sysml")
sym, ok := scope.LookupLocal("Wheel")
```

### Resolve Names

```go
import (
    "github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
)

res := resolve.New(idx)
sym, ok := res.ResolveQualified(scope, qualifiedName)
```

### Type Queries

```go
import (
    "github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

model := semantics.NewModel(res)
members := model.MembersOf(wheelSym)
conforms := model.Conforms(wheelSym, vehiclePartSym)
```

### Run Validation

```go
import (
    "github.com/Open-MBEE/OpenSysML/internal/check/passes"
)

// Analyze wires up the default pass registry and context internally.
diagnostics := passes.Analyze("example.sysml", root, parseDiags, idx)
```

### Execute Runtime

```go
import (
    "github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

rtCtx := runtime.NewContext(runtime.NewModel(model, resolver), runtime.DefaultMaxSteps)
inst, _ := rtCtx.Instantiate(wheelSym)
diameter, _ := inst.GetFeatureValue(rtCtx, "diameter")
fmt.Println(diameter.Value) // Value{Kind: ValConst, Real: 16.0}
```

---

## Architecture Principles

### 1. Immutable AST

AST nodes are syntax-only and immutable after parsing. All semantic information (types, resolved references, instance values) lives in **side tables** keyed by `ast.Node` or `*symbols.Symbol`.

### 2. Lazy & Memoized

- Name resolution: computed on-demand, cached
- Semantic queries: computed on-demand, cached
- Passes: run only when diagnostics requested

### 3. Incremental Analysis

Documents can be updated individually. Symbol index and caches invalidate only affected documents.

### 4. Separation of Concerns

```
Source → Lexer → Parser → AST
                          ↓
                     Symbols (side table)
                          ↓
                     Resolve (side table)
                          ↓
                    Semantics (side table)
                          ↓
                       Passes (diagnostics)
                          ↓
                      Runtime (values, instances)
```

Each layer is independent and testable.

---

## Testing

All packages have comprehensive test coverage:

```bash
go test ./internal/syntax/parser    # Parser tests
go test ./internal/semantic/symbols   # Symbol table tests
go test ./internal/semantic/semantics # Semantic tests
go test ./internal/exec/runtime   # Runtime tests
go test ./...                     # All tests
```

Test fixtures in `testdata/*.sysml`.

---

## Further Reading

- **[ARCHITECTURE.md](../internals/architecture.md)** — System architecture and design decisions
- **[the guide](../guide/)** — Getting started guide
- **[Wire contract](wire-contract.md)** — Connect + JSON field by field, for a client with no generated library
- **[OMG SysML v2.1 Beta 1 Spec](https://www.omg.org/spec/SysML/2.0)** — Language specification (2026-10 release)
