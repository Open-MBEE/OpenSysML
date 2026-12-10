# Grammar Conformance Audit — reserved words and state/action notation

This page is the evidence behind two findings of the
[pilot differential](../../project/pilot-differential.md): that OpenSysML reserved
words the OMG grammars do not, and rejected state-machine notation they allow. It
lists every reserved word and every accepted state-machine construct, checked
against the pinned OMG grammars, and states the resulting policy for each.

## Ground truth

The grammars are the ones at the pin in `scripts/pilot-pin.sh`
(`PILOT_TAG=2026-09.1`, `Systems-Modeling/SysML-v2-Pilot-Implementation`), read
from a sparse clone rather than vendored:

- `org.omg.kerml.xtext/src/org/omg/kerml/xtext/KerML.xtext` — cited as `KerML.xtext`
- `org.omg.sysml.xtext/src/org/omg/sysml/xtext/SysML.xtext` — cited as `SysML.xtext`
- `org.omg.kerml.expressions.xtext/src/org/omg/kerml/expressions/xtext/KerMLExpressions.xtext` — cited as `KerMLExpressions.xtext`

A word counts as *standard* when it appears as a quoted literal in one of those files,
in the position where OpenSysML accepts it. Line numbers refer to the pinned revision.

## Verdict per word

None of the eleven words below appears as a literal in **any** of the three grammars.
They are not notation OMG defines, so reserving them only stopped models from using
them as names. Each is now an ordinary name, recognized contextually where OpenSysML's
own notation needs it, which is how `point`, `on` and `var` were already treated.

| Word | `KerML.xtext` | `SysML.xtext` | `KerMLExpressions.xtext` | Verdict |
|------|---------------|---------------|--------------------------|---------|
| `choice` | absent | absent | absent | unreserve; notation is an OpenSysML extension (warning) |
| `decision` | absent | absent | absent | unreserve; **an ordinary name only** — the action node spelled `decision` is no longer accepted, write `decide` |
| `deep` | absent | absent | absent | unreserve; notation is an OpenSysML extension (warning) |
| `defer` | absent | absent | absent | unreserve; **an ordinary name only** — the `defer <event>;` state member was an OpenSysML extension, since removed (`defer-notation-removed`) |
| `done` | absent | absent | absent | unreserve; **silent** — see "`done` is a library name, not notation" |
| `final` | absent | absent | absent | unreserve; **an ordinary name only** — neither the action node nor the state marker spelled `final` is accepted, write `done` |
| `history` | absent | absent | absent | unreserve; notation is an OpenSysML extension (warning) |
| `initial` | absent | absent | absent | unreserve; **an ordinary name only** — neither the action node nor the state marker spelled `initial` is accepted, write `first <name>` and `entry; then <state>;` |
| `junction` | absent | absent | absent | unreserve; notation is an OpenSysML extension (warning) |
| `region` | absent | absent | absent | unreserve; **an ordinary name only** — the orthogonal-region member spelled `region <name> { … }` is no longer accepted, mark the owning state's body `parallel` |
| `shallow` | absent | absent | absent | unreserve; notation is an OpenSysML extension (warning) |

`done` is the acceptance test that unreserving worked: the bundled normative
library declares features named `done` (`Systems Library/Actions.sysml:50`,
`Items.sysml:34`, `Parts.sysml:29`, `States.sysml:34`, `UseCases.sysml:28`) and
references them (`Flows.sysml:57`, `:69`). OpenSysML used to report an error on every one.

### `done` is a library name, not notation

The OMG corpora write `then done;` (`Systems Library/Actions.sysml:230`;
training examples `17. Control/Fork Join Example.sysml:39`, `Decision
Example.sysml:32`, `Control Structures Example.sysml:27`, `35. Use Cases/Use
Case Usage Example.sysml:35`) and `snapshot junked = done;`
(`27. Occurrences/Time Slice and Snapshot Example.sysml:25`). Those are plain
references to `Actions::Action::done`, a feature of the standard library, not a
keyword. The parser reads `done;` as an anonymous final node and `then done;`
as a succession targeting the `done` library feature. Both stay **silent**:
warning on them would warn on OMG-authored files, which the classification
forbids. In a state body `then done;` names the same library feature and states
that the machine completes; the `final <state>;` marker that once spelled it is
no longer accepted.

## Verdict per construct

Positions checked against `SysML.xtext` `StateBodyItem` (1755-1770),
`StateDefBody` (1744-1746), `StateUsageBody` (1836-1838), `TransitionUsage`
(1851-1880), and the action node productions (1666-1730).

### Standard — silent

| Construct | Citation |
|-----------|----------|
| `entry <action>` state subaction | `SysML.xtext:1772-1778` (`EntryActionMember`, `EntryActionKind : 'entry'`) |
| `do <action>` state subaction | `SysML.xtext:1780-1786` (`DoActionMember`, `DoActionKind : 'do'`) |
| `exit <action>` state subaction | `SysML.xtext:1788-1794` (`ExitActionMember`, `ExitActionKind : 'exit'`) |
| `parallel` before a state body | `SysML.xtext:1745`, `:1837` (`isParallel ?= 'parallel'`) |
| `then <target>;` succession | `SysML.xtext:1705`, `:1711`, `:1724`, `:1799`; `KerML.xtext:894` |
| `first <source>` | `SysML.xtext:1385`, `:1720`, `:1855`; `KerML.xtext:893` |
| `done;` / `then done;` final node | no literal; a reference to `Actions::Action::done`, written by the OMG corpora (above) |
| `fork <name>;`, `join <name>;`, `merge <name>;`, `decide <name>;` | `SysML.xtext:1684`, `:1678`, `:1666`, `:1672`; admitted in a state body by `StateBodyItem` → `BehaviorUsageMember` (`SysML.xtext:1761-1763`) |
| `accept <trigger> [via <port>]` | `SysML.xtext:1447`, `:1894` (`trigger = 'accept'`), `via` at `:1450` |
| `when <expr>` trigger | `SysML.xtext:1483-1485` (`ChangeTriggerKind : 'when'`) |
| `transition [<name>] first <src> … then <tgt>;` | `SysML.xtext:1851-1880` (`TransitionUsage`) |
| `state <name>;` / `state <name> { … }` | `SysML.xtext:1733`, `:1741`, `:1833` |
| `send`, `terminate`, `assign`, `perform`, `if`/`else`, `while`, `loop`, `for` | `SysML.xtext:1500`, `:1643`, `:1540`, `:1412`, `:1600` and the loop node productions |
| `namespace N;` / `namespace N { … }` in a `.kerml` file | `KerML.xtext:119`, `:124-125` (`'namespace' Identification?`), `:128` (`NamespaceBody : ';' \| '{' … '}'`) |

### OpenSysML extension — warning `nonstandard-notation`

No production in the pinned grammars allows these anywhere. They are still parsed
(removing notation users already write is worse than diagnosing it) and are
reported as a warning by default. Under the opt-in
[strict conformance mode](../../guide/03-command-line.md#strict-conformance) the
same findings are errors. Strictness changes only the severity of this table's
diagnostics, so the tree, the spans and the messages are the same in either mode.
Strict mode is what answers the question "is this file conforming SysML v2?"; the
default mode's acceptance of these constructs is intentional and unchanged.

The removed OpenSysML-only spellings `then <source> <target>;`, member-leading
`<source> then <target>;`, `done <name>;`, the orthogonal-region member
`region <name> { … }`, the state markers `initial <state>;` and `final <state>;`
and
`transition [<name>] <src> to <tgt>;` are no longer accepted. Use
`succession first <source> then <target>;`, `done;`, a `parallel` state body with
one state substate per region, `entry; then <state>;`, a transition targeting
`done` and `transition [<name>] first <src> … then <tgt>;` instead.

| Construct | Why it is not standard |
|-----------|------------------------|
| `choice <name>;`, `junction <name>;` | no literal; no pseudostate production of any kind. Deprecated: write `#choice state <name>;` / `#junction state <name>;`, the `StateMachines` library's `ChoiceMetadata`/`JunctionMetadata` (with `private import StateMachines::*;`) — the warning names the replacement and a quick-fix rewrites the member and adds the import |
| `then <target>;` right after a state's `do` or `exit` action — `do action d; then s1;`, `exit action x; then done;` | `StateBodyItem` (`SysML.xtext:1766-1769`, SysML v2 §8.2.2.18) hangs an `EntryTransitionMember` off an `EntryActionMember` alone; nothing follows a `DoActionMember` or an `ExitActionMember`, and the pinned pilot answers `no viable alternative at input 'then'` |
| `<feature>#( <index> )` as a connector end — `connect s.y#(1) to k.u`, and the same end in `connection … connect`, `interface`, `allocate`/`allocation`, `bind`/`binding`, a structural `flow` and KerML's `connector`/`binding` | a `ConnectorEnd` is a feature chain (`SysML.xtext` `ConnectorEnd: ... ownedRelationship += OwnedReferenceSubsetting`, SysML v2 §8.2.2.13.1) and `#(` is the index operator of an expression (`KerML.xtext` `IndexExpression`, KerML §8.2.5.8.2), so no production puts one after the other. OpenSysML reads it as the end attaching the selected element (1-based, as `#(` indexes everywhere) with multiplicity one and the element's type; the index is admitted on the chain's last segment only (`a.b#(1).c` stays the expression-end error), and not on a succession, transition or action-body flow end; a message sent through the connection reaches the port the end selects from, as the runtime delivers to a port of an object, not to one element of it. The standard spelling is a feature holding the element, connected whole |
| the escape sequence `\r` in a string or an unrestricted name — `"a\rb"`, `'a\rb'` | KerML 1.1 Beta 2 §8.2.2.3 Table 4 (Escape Sequences) lists `\'`, `\"`, `\b`, `\f`, `\t`, `\n` and `\\` only, and §8.2.2.5 gives `STRING_VALUE` the same `ESCAPE_SEQUENCE`. Unlike the other rows this one *is* a production of the pinned grammar (`KerMLExpressions.xtext:562-566` admits `\r` in `STRING_VALUE` and `UNRESTRICTED_NAME`), so the pinned validator accepts it and the text is read, as a carriage return, in either mode; the warning marks the gap between the pilot's terminal and the specification's table. Any escape the lexer admits beyond Table 4 is reported from the one table that decides what it admits (`internal/syntax/source/string.go` `escapes`); an escape outside both, such as `\q`, stays a lexical error |
| `history <name>;`, `shallow history <name>;`, `deep history <name>;` | same. Deprecated: write `#shallowHistory state <name>;` / `#deepHistory state <name>;` (`ShallowHistoryMetadata`/`DeepHistoryMetadata`) |
| `analysis case def <name>`, `verification case def <name>`, `analysis case <name>`, `verification case <name>` | no production spells `case` after either word. SysML v2.1 Beta 2 §8.2.2.23: `AnalysisCaseDefinition = OccurrenceDefinitionPrefix 'analysis' 'def' DefinitionDeclaration CaseBody`, `AnalysisCaseUsage = OccurrenceUsagePrefix 'analysis' ConstraintUsageDeclaration CaseBody`; §8.2.2.24: `VerificationCaseDefinition = OccurrenceDefinitionPrefix 'verification' 'def' DefinitionDeclaration CaseBody`, `VerificationCaseUsage = OccurrenceUsagePrefix 'verification' ConstraintUsageDeclaration CaseBody`. The pinned pilot reports `no viable alternative at input 'case'`. OpenSysML reads the declaration as the analysis or verification case its first word declares and keeps both words as the keyword written; the warning spans the two words and a quick-fix drops `case` |
| `;` after a body's closing bare condition: `constraint def K { in x : Real; x > 0.0; }`, the body of a constraint usage or of `assert constraint { … }`, and a KerML `predicate` or `inv` body | the closing condition is the body's result expression, and the production ends with it. SysML v2.1 Beta 2 §8.2.2.19: `CalculationBodyPart = CalculationBodyItem* ( ownedRelationship += ResultExpressionMember )?`, `ResultExpressionMember = MemberPrefix? ownedRelatedElement += OwnedExpression` (§8.2.2.20 ends `ConstraintDefinition` and `ConstraintUsage` in that `CalculationBody`); KerML 1.1 Beta 2 §8.2.5.7.1: `FunctionBodyPart = ( TypeBodyElement \| ownedRelationship += ReturnFeatureMember )* ( ownedRelationship += ResultExpressionMember )?`, the body an `Invariant` and a `Predicate` share. The pinned pilot reports `extraneous input ';' expecting '}'`. The terminator stays on the member, the warning sits on it and a quick-fix deletes it. A `;` between two conditions separates the conjunction OpenSysML reads and is not reported here. The `;` after a reference an `assert` or `assume` states (`assert c;`) ends that usage as the grammar does and is silent |

### Chain redefinitions — `redefinition-through-reference`

A redefinition target written as a feature chain of two or more segments,
`:>> mid.leaf.value = 99.0;`, is standard KerML semantics: the chain-expression
is itself a feature hosting the chain — its featuring type from the first
segment and its featured type from the last (KerML 1.0 §7.3.4) — and the host
feature is redefinable (§8.3.3.3). OpenSysML applies the redefining member
below every composite feature the chain walks: every object of the type behaves
as if the chain had been written as nested redefining usages
(`part :>> mid { part :>> leaf { attribute :>> value = 99.0; } }`), carrying a
declared value (`=` or `default =`), a declared type, a multiplicity and a body
of its own. The pinned pilot evaluator accepts the notation but reads the
original value — a pilot-evaluator gap, not a divergence the model is warned
about (see the [pilot differential](../../project/pilot-differential.md)).

Rules of the reading, in detail:

- The shorthand ranks exactly as the nested-body form written in the same
  body does: a nested-body redefinition declared by the chain's owner or
  something specializing it wins; the child's type's own redefinition and
  bodies in types the owner specializes lose.
- Each chain applies below every object of the declaring type, including every
  element of a multi-valued intermediate (`part wheels : Wheel[2];` then
  `attribute :>> wheels.radius = 0.4;` redefines `radius` on each wheel).
- A value the redefining member declares is evaluated in the declaring body's
  scope, so `= factor * 2.0` reads the outer feature exactly as the nested-body
  form does.
- A valued chain below a feature bound to an existing object follows the
  body's rule for an inherited value: one declared in a more specific body
  governs the binding (a fresh object materializes below it and the bound one
  keeps its own value), while one written in the same body as the binding is
  rejected as a restating body is (`feature both valued and restated in a
  body`). A chain declaring only a type or multiplicity conflicts with
  nothing.
- A chain walking through a reference — a `ref` usage, a port or a `subject` —
  owns no object below the reference for the redefinition to land on. OpenSysML
  reports `nested redefinition through reference <segment> has no owned object
  to redefine on` as an error in every mode, and the redefinition is never
  applied at runtime.
- A chain whose target does not resolve declares no nested redefinition and is
  reported by name resolution instead.

### Removed extension notation — no longer accepted

Two positional allowances that used to be findings are parse errors now. An
`assume`/`require` member belongs to `RequirementConstraintMember`
(`SysML.xtext:2039`), which only a requirement, concern, viewpoint or objective
body offers, and a one-ended `first <node>;` belongs to `InitialNodeMember`,
which `ActionBodyItem` alone admits (`:1376`) — a succession anywhere else names
both ends, `first <source> then <target>`.

An inline condition introduced by a keyword (`assert <expression>;` or
`assume <expression>;` in a constraint body, `assume <expression>;` or
`require <expression>;` in a requirement-style body) was an OpenSysML extension and
is now a parse error: `AssertConstraintUsage` (`SysML.xtext:2007-2013`) and
`RequirementConstraintUsage` (`:2066-2071`) allow a reference subsetting or a
`constraint` declaration after the keyword, never an expression. The standard
spellings, which are unchanged, are a bare condition in a constraint
body (`total <= limit`), `assert [not] <reference>;`,
`assert constraint { … }`, and `assume`/`require constraint { … }` in a
requirement body. A requirement body allows no bare condition
(`RequirementBodyItem`, `:2039-2047`). If you had a negated keyword form, write the
negation as `not (…)` inside the condition to keep the same meaning.

A spelling that is a pure alias of a standard construct is removed rather than
warned, so it is no longer accepted and has no row here. `return <expression>;`
in a calculation body is now a parse error; a computed result is written as
the body's trailing expression (`ResultExpressionMember`, `SysML.xtext:1967`).
`return` itself is unchanged as the result parameter declaration.

`bind <feature> = <expression>;` is removed the same way: a binding relates two
`ConnectorEndMember`s (`BindingConnectorAsUsage`, `SysML.xtext:1020`), so an
expression right end is now a parse error. Write the expression as the
feature's value (`out result : Real = x * 2.0;`), or declare a feature holding
the result and bind to it (`attribute b2 = a + 1;` then `binding bind b = b2;`).
Standard bindings (`bind a = b;`, with qualified, chained and indexed ends)
are unchanged.

The same holds for the two state-machine aliases. `initial <state>;` said where
a machine starts, which `EntryTransitionMember` (`SysML.xtext:1796-1801`) writes
as `entry; then <state>;`, and `transition [<name>] <src> to <tgt>;` gave a
transition's ends, which `TransitionUsage` (`:1851-1880`) writes with `first` and
`then`. `to` is a literal (`:1077`, `:1168`, `:1253`, `:1287`; `KerML.xtext:838`,
`:1009`) in connector, interface, message and flow ends only. Both are parse
errors now, and `initial`, which neither grammar reserves, stays an ordinary
name.

### KerML-only notation in a `.sysml` file — `kerml-notation`

`namespace` is a literal in `KerML.xtext` only (`:125`); `SysML.xtext` does not have
it. A `.sysml` file's root is `RootNamespace : PackageBodyElement*`
(`SysML.xtext:38`), which allows package members, element filters, aliases and
imports, but not a `namespace` declaration. Both spellings, `namespace N;` and
`namespace N { … }`, are legal KerML, so the semicolon form is not the problem;
the problem is using the production in a SysML file at all. SysML does not reserve
the word either (SysML 8.2.2.1.2), and its root and package bodies list no namespace
declaration (8.2.2.5.1, 8.2.2.5.2), so the declaration is an error in a `.sysml` file
in every mode, as it is in the pilot (`no viable alternative at input 'N'`), and
silent in `.kerml`. It is still parsed, and the error describes the writing, so the
members of the namespace are resolved and checked as before.

The same holds for every declaration keyword `KerML.xtext` spells and `SysML.xtext`
does not: such a declaration is an error in either mode. SysML v2 §8.2.2.1.2 gives SysML the lexical structure of KerML with its own
reserved keywords, none of these among them, and no production of `SysML.xtext` starts
with one. The declaration is still parsed, so the editor and later checks keep working. `source.IsKeywordIn` reads both pinned keyword sets, so a word that is a
KerML keyword and not a SysML one is reported on its declaration — `connector`
(`KerML.xtext:824`), `class` (`:795`), `struct`, `datatype`, `classifier`,
`subclassifier`, `feature` (`:537`), `step` (`:911`), `expr`, `bool`, `behavior`,
`function`, `predicate`, `metaclass`, `assoc`, `assoc struct`, `interaction`, `inv`
(`:980`) and `multiplicity` — pointed at the keyword itself, past `abstract`, `in`
and the other prefixes. The message names the SysML spelling where there is one:

| KerML declaration | SysML spelling |
|-------------------|----------------|
| `connector c from a to b;` | `connection`/`connect` (`SysML.xtext:1062`), or `binding` for a binding connector (`:1018`) |
| `class`, `struct`, `datatype`, `classifier` | `occurrence def`, `item def`/`part def`, `attribute def`, any `… def` |
| `feature` | a usage keyword — `attribute`, `part`, `ref` |
| `step` | `action` |
| `expr`, `bool` | `calc`, `constraint` |
| `inv` | `constraint` / `assert constraint` |
| `behavior`, `function`, `predicate` | `action def`, `calc def`, `constraint def` |
| `metaclass` | `metadata def` |
| `assoc`, `assoc struct` | `connection def` |
| `subclassifier` | `specializes` on the definition itself |
| `interaction`, `multiplicity` | none — move the declaration to a `.kerml` file |

The parser keeps accepting the keywords whatever the file kind where a named
declaration follows them — a name, a short name, prefix metadata or a further
declaration keyword (`step s;`, `step <s>;`, `step #M s;`, `feature redefines x`) —
so the finding is the notation pass's (an error in either mode),
the members of a reported declaration are not reported again, and there is no
`-fix`: swapping the keyword changes what kind of element is declared. The pinned
pilot rejects each of these in a `.sysml` file (`no viable alternative at input …`,
oracle case `tools/referee/reject/testdata/negative/extensions/x10-connector-in-sysml.sysml`).
Anywhere else the word is the name `SysML.xtext` makes it: with `attribute step :
Real;` declared, `step <= upperBound` in a constraint, `step < upperBound`, `(step)`,
`step + 1`, `Range::step`, `range.step`, `step#(1)` and a kindless `step : Real;` or
`step = 1;` all read or declare the attribute, as the pilot reads them, and the same
holds for every other word only `KerML.xtext` spells (`chains`, `type`,
`multiplicity`, `member`, `composite`, …). A body or a leading multiplicity after the
word is no exception: `step { }`, `step [1];` and `namespace { }` declare keywordless
usages named `step` and `namespace`, clean in the pilot too. An anonymous KerML
declaration therefore has no reading in a `.sysml` file — `inv { x > 0 }` is the
syntax error `no viable alternative at input '>'` and `connector [1] a to b;` the one
at `a` in `validate-sysml-batch`, and `expected a body member` here — so the
`kerml-notation` error covers the named declarations only.
`binding`/`bind`, `succession`, `connection`/`connect`, `flow`, `interface` and
`allocate` are SysML productions and stay silent.

### Reserved by SysML only — a name in a `.kerml` file

A word is reserved by the grammar of the file it is written in, so a literal that
appears only in `SysML.xtext` is an ordinary name in KerML — every one of them
(`action`, `part`, `attribute`, `snapshot`, `frame`, …), wherever a name stands:
`feature action : Real;`, `inv { action <= part }`, `Range::action`, and before a
body or a multiplicity (`action { }`, `part [1];`). Where such a word heads a named
declaration of the SysML notation (`action a;`, `connection c connect a to b;`), the
declaration is still parsed and the notation pass refuses it as SysML notation; an
anonymous one (`connect [1] a to b;`, `constraint { … }`) has no KerML reading and
is a syntax error, as in `validate-kerml`. The four below
are the words the OMG corpora witness; they keep their SysML meanings in `.sysml`,
where the literal exists.

| Word | `KerML.xtext` | `KerMLExpressions.xtext` | `SysML.xtext` | Corpus witness |
|------|---------------|--------------------------|---------------|----------------|
| `at` | absent | absent | `:1480` (`TimeTriggerKind`) | `expr at { … }`, `Variable Feature Examples/Enhancements/ExtendedOccurrences.kerml:16` |
| `while` | absent | absent | `:1617` (`WhileLoopActionUsage`) | `expr while { … }`, same file `:25` |
| `merge` | absent | absent | `:1666` (`MergeNode`) | `member step merge : …`, `Enhancements/TimeVaryingSteps.kerml:4`, imported at `:6` |
| `decide` | absent | absent | `:1672` (`DecisionNode`) | `member step decide : …`, same file `:25`, imported at `:27` |

`featured by` is the opposite case: `TypeFeaturingPart` (`KerML.xtext:569-571`)
and `OwnedTypeFeaturing` (`:659`) are KerML productions with no SysML
counterpart, so the clause is parsed everywhere and warned as `kerml-notation`
in a `.sysml` file, the same treatment `namespace` gets.

`typed by` is a KerML spelling of a production both grammars have: KerML's
`TypedBy` (`KerML.xtext:600`) reads `':' | 'typed' 'by'` where SysML's
`TypedBy` (`SysML.xtext:392`) reads `DefinedByKeyword`, which `:395` spells
`':' | 'defined' 'by'`; `SysML.xtext` has no `typed` literal at all, and the
pinned pilot answers `part p typed by P;` in a `.sysml` file with
`no viable alternative at input 'typed'`. The parser reads the three spellings
alike and records the KerML one on the typing, and the pass rejects it as
`typing-keyword` in a `.sysml` file, an error with or without `-strict`, with a
fix that writes `defined by`; `.kerml` files are silent. Unlike `namespace` or
`featured by`, the construct is one SysML has, so the SysML specification itself
names its spelling (§8.2.2.1.2 `DEFINED_BY`, §8.2.2.6.5 `TypedBy`) and no
leniency is owed a second one. A metadata usage's typing (`@ m typed by Tag;`,
`SysML.xtext:150` `DefinedByKeyword`) is the same case.

## Judgment calls

Everything above follows directly from a grammar citation. The decisions below do
not, and are recorded here so a reviewer can disagree with them:

- **`done` silent.** No grammar has the literal. `done` is classified standard
  because the OMG corpora write it (as a library-feature reference) and a warning
  there would be a false positive; `final` appears in no OMG file and is no
  longer notation in any position.
- **An alias of a standard node is removed, not warned.** The action nodes
  spelled `initial`, `final` and `decision` were pure aliases of `first`, `done`
  and `decide`, so they are gone rather than diagnosed; each word stays an
  ordinary name. The state markers `initial <state>;` and `final <state>;` and the
  transition spelling `transition <src> to <tgt>;` are gone for the same reason.
- **Completion is stated, not inferred.** A machine completes when a transition
  reaches `done`, the library feature the OMG corpora already reference in a state
  body. A state with no outgoing transition does not complete on its own, because
  an ancestor or cross-region transition may still leave it.
- **State-body `fork`/`join` silent.** They are action node literals, and
  `StateBodyItem` allows a `BehaviorUsageMember`, so they are read as standard in
  a state body even though the pilot's state examples do not use them there.
