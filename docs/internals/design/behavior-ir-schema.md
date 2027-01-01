# The closed behavior IR's canonical form

The form `internal/ir/bir` writes and reads: one lowered action or state machine as tables in
which every reference is an index into a table of the same document. It is the artifact the
[embedded target](embedded-target.md#the-closed-behavior-ir) calls `<model>.ir.json` and the
canonical form the [execution-owned IR](../execution-ir-design.md#canonical-form) takes its
`GraphID` from. This page states artifact version 2 and whole-model version 3. The field-by-field statement is the JSON
Schema [`behavior-ir.schema.json`](../../reference/behavior-ir.schema.json), which says what
every record and member is; a member that schema does not state is not in the form.

## What is implemented

- `ActionGraph.Closed` and `StateGraph.Closed` (`internal/ir/lower/closed.go`) write a lowered
  graph to a `bir.Artifact`; `bir.Encode` gives its bytes, `bir.Decode` reads them back and
  `bir.Digest` is the graph's id (`ActionGraph.GraphID`, `StateGraph.GraphID`).
- `lower.CloseModel` writes the behaviors of one model to a `bir.Model` over tables they
  share, with the shape of every element those tables name; `Context.ClosedModel`
  (`internal/exec/runtime/closed_model.go`) closes every action and state machine declared
  under a root scope. `bir.EncodeModel` and `bir.DecodeModel` are its form
  ([The model document](#the-model-document)).
- Two lowerings of one model give the same bytes: `TestCanonicalFormDeterministic` lowers every
  action and state machine of the execution conformance corpus twice from the text and compares
  the forms, then decodes each and encodes it again.
- The published schema is held to the form from both sides. `TestPublishedSchemaStatesTheForm`
  derives the records, members, types and required members from the Go types `bir.Encode`
  writes and fails on any difference (`-update-behavior-ir-schema` rewrites the structure and
  keeps the prose); `TestPublishedSchemaDescribesEveryMember` fails on a record or member with
  no description; `TestPublishedSchemaEnumeratesLoweringsWords` holds each closed set of words
  to the ones lowering writes; and `TestCanonicalFormDeterministic` validates every form of the
  corpus against it (`tests/testutil/birschema`).
- A field added to a lowered record fails `TestClosedFormClassifiesEveryField` until it is
  written to the form or recorded as derived, as lowering's working state, or as a span.

What is not implemented yet is listed under [What the form does not carry yet](#what-the-form-does-not-carry-yet).

## Encoding

One JSON document, UTF-8, indented by one space, ending in a newline. Object members are in the
order the Go types declare them. A member whose value is absent, `false`, `0`, `""` or an empty
list is left out, except the tables named below, which are always written. `<`, `>` and `&` are
not escaped.

`version` is `2` for an artifact and `3` for a model; the version before each did not carry the
element of a binding or of a pin valued by its own value. Each decoder refuses any other version (`bir.VersionError`), a member it does not
know, one spelled in another case or stated twice, text after the document (`bir.ErrMalformed`)
and a reference that names no record
(`bir.RefError`, which gives the reference's path in the document).

`kind` is `action`, with `root` naming the flow the action runs, or `stateMachine`, with
`machine` holding the machine.

## The schema

[`behavior-ir.schema.json`](../../reference/behavior-ir.schema.json) is JSON Schema 2020-12. It
admits exactly the members the form has (`additionalProperties` is false on every record),
requires the ones always written, and enumerates the closed sets: the artifact, vertex,
trigger, statement, expression and node kinds, a node's form, an object flow's kind, a
parameter's direction, a loop's form, an effect, what a terminate ends and what a connection
belongs to. An element's `kind` and `keyword` and an operator's `op` are words of the notation
and are not enumerated.

A schema cannot say that a reference is within the table it indexes, or that an `action` has a
`root` and a `stateMachine` a `machine`: those are the reader's checks, stated under
[Encoding](#encoding) and [References](#references), and a consumer makes them after the schema
admits the document.

## References

References are 1-based positions; `0`, or an absent member, names no record. In a model
only, bit 31 of an element reference selects `library.elements` instead of the local
`elements` table; the remaining 31 bits are the position.

| Reference | Indexes |
|---|---|
| element | `elements` |
| scope | `scopes` |
| flow | `flows` |
| expression, `{table, id}` | `expressions[table]`, then that table |
| an expression's `args` and `result` | the table the expression is in |
| node | `nodes` of the flow the record is in |
| `{flow, node}` | `nodes` of the flow named |
| succession, `{node, edge}` | `edges` of that node, in the flow the record is in |
| state, region, pseudostate, transition, entry transition | the machine's table of that name |
| vertex, `{kind, index}` | `states`, `pseudostates` or `terminates`, by `kind` |

## Tables

- **`elements`**: the model elements records name, in the order the walk first meets them: the
  name, the qualified name, the element's kind and its keyword. It is what name resolution
  answered when the graph was lowered.
- **`scopes`**: the namespaces names resolve in: the element that owns each, its parent scope,
  and whether it is the scope of a body-local block. A record's `scope` says where the names
  its expressions spell were resolved.
- **`expressions`**: a list of tables. A flow or a machine names the table its own records
  index; the last table holds the expressions the lowered graph kept only as syntax
  (multiplicity bounds, connection ends, the event feature an accept subsets). An expression
  has a `kind` (`int`, `real`, `bool`, `string`, `infinity`, `null`, `ref`, `chain`, `op`,
  `sequence`, `index`, `collect`, `select`, `invoke`, `construct`, `body`, `metadata`), its
  operands, the names it reads with the element each resolved to, and a literal's text.
- **`flows`**: every action graph the artifact reaches: the root, the flow a node's own members
  state, the flow of a block and a body typed by its own definition, which appears once and is
  named by the node that performs it. A flow has its nodes in id order; a node has its kind, the
  form it was written in, its origin, the action it performs (`call`: the name as written, a
  `part.callee` chain or a `Callee(...)` invocation with its arguments, and whether it is named
  by reference), its successions, object flows, statements, features, accept, subflow and order
  metadata. A succession a succession flow states names that flow by `flow`, its position among
  the object flows of the node both leave.
- **`machine`**: the states, regions, pseudostates, terminate actions, transitions and entry
  transitions of a state machine, each a table, with the orders the executor walks them in. A
  fork's branches are in region order and a join's in transition order. A transition's `group`
  numbers the transitions that compete for the same occurrences, in transition order; `0` is the
  completion group.

A statement is one record with a `kind` (`assert`, `assign`, `block`, `declare`,
`declareUsage`, `effect`, `if`, `loop`, `return`, `send`, `unsupported`) and the members that
kind states. `unsupported` is a construct lowering could not express; it is in the form so that
a consumer fails on it by name.

An origin is the record's path, kind word and name, with its element id when it has one.

## The model document

`<model>.ir.json` is a `model` (`$defs/model` of the schema): the tables of an artifact, shared
by every behavior of the model, and six more, plus an optional library table.

- **`library`**: `snapshot` identifies the immutable library whose records the model uses.
  `elements` names its declarations by stable identity, in first-reference order. An
  identity uses the declaration's source content and span, with an ordinal to separate
  multiple declarations of the same kind at one span, not its qualified name or
  position in a library table. `bir.DecodeModel` takes the matching library closure and
  refuses a missing or mismatched snapshot (`bir.SnapshotMismatchError`) or an identity
  it does not know (`bir.UnknownLibraryElementError`). The reader answers transitively
  from that closure; references returned by reader queries can name records reached
  inside it that were not explicitly named on the wire. These reader references are not
  additional wire indices. Library elements affected by the model, and library elements
  whose records depend on them, are closed against the model and written locally.

- **`behaviors`**: the model's actions and state machines, an element's members in declaration
  order before those a branch or a loop of it declares (every one a
  run can start, an action node that states a body and one a branch or a loop declares
  included; a transition, a control node and a node without a graph of its own are parts of
  their owner's graph and are not listed), each with the
  element that declares it, its `kind`, and the `root` flow or the `machine` it runs. A state,
  region, pseudostate, transition, entry or terminate reference indexes the tables of the
  machine of the behavior it is in. A behavior that failed to lower is in the list with its
  error as `invalid` and neither `root` nor `machine`; a run reports the error when it starts
  the behavior.
- **`shapes`**: what an object of an element holds. A shape names its element and lists its
  effective features, own and inherited less the redefined, in the order an object lays them
  out: the name, the feature, the type that declares it, its resolved type, its effective
  multiplicity bound by bound (a count, `infinite`, or not `known` until a run), the value it
  states or inherits with the feature the value was written on, the scope it resolves in and
  the `default` and the `:=` of its operator, and whether it holds a set, holds
  unique values and yields to a holder's binding. There is a shape for every element a record
  of the model names and for every element a shape names in turn. For external library
  elements, the shape is in the resolved snapshot rather than the document's tables.
- **`relations`**: how a type or a feature stands to the others, one record for each the
  tables name and each a record names in turn. It names the type or feature that declares it
  as `owner`, its direct generals as `specializes` (declaration order, the implied ones
  included), the feature it reference-subsets as `references`, and the features it redefines
  itself as `redefines` (by clause, then by position). `bir.Reader` answers three questions
  from the local records and the resolved library:
  - *All it specializes* is the closure of `specializes`, breadth first, each general once,
    the element itself left out.
  - *All it redefines* is the closure of `redefines`, depth first, each feature once.
  - *Its member under a name* is the one its `members` states for the name; else the member
    of the first of `specializes`, in order, to have one under it; else that of `references`.
    `members` therefore holds only the names this rule would answer differently: a member the
    element declares, a feature that takes the name of the one it redefines, a name two
    generals disagree on, and, with no element, a name it does not inherit though a general
    has a member under it (a feature redefined under another name).
    A cycle of member sources writes `completeMembers` and states every successful
    answer instead. An omitted name in a complete table has no member.

  A package has no relations record: a name a package resolves is resolved when the model is
  lowered, or is carried as written.
- **`traits`**: what a type or a feature is declared or classified as beside its kind, one
  record for each related element that has something to state: its `direction` as its owner
  sees it, whether it is `abstract`, a `reference`, an `end`, a `parameter` (one a behavior
  owns, a `result`), `held` by an object, a `frame` feature, a `self`, a `connectorObject`,
  an `enumeration` with its `literals` (the unnamed ones included) or a `variation` point with its `variants`, the enumeration it is a
  `literalOf` with the `literalValue` it declares and the variation point it is a `variantOf`, a feature's effective `types` and
  the types it `unions`, and the `connectors` of no name an object of it owns. An element
  with none of these has no record, and a reader answers the empty one for it.
- **`connectors`**: the ends an object of a connector usage attaches, one record for each
  related element that has any: a connection, interface or allocation with a `connect` clause
  or `end`s in its body, a binding, a flow's `from` and `to`, and a usage that redefines one
  and declares no end of its own, which attaches the ends of what it redefines. A record
  names the `scope` its ends are read in, that of the usage declaring them, and each end in
  declaration order: the `name` of the end feature its position occupies and whether it is
  `named` at all, the end `feature` the name comes from and the end's own declaration
  (`declared`) when the model has them, the expression reading the feature it attaches to
  (`attachment`), and for an indexed end the `index` and the whole indexed read
  (`selection`). A connector usage that declares no name is registered in no scope, so no
  member lookup finds it: it is an element of the model all the same, named by the
  `connectors` of the traits of each type whose objects own it.
- **`metadata`**: the metadata annotating an element, one record for each element of any
  kind, a package among them, that something annotates. Its `annotations` are in the order
  `.metadata` reads them, by the document stating each and then by position, and each names
  the metadata `type` an object of it is made of, whether it is stated `about` the element
  from elsewhere, whether the element owns it (`owned`; `.metadata` reads those alone), and the
  `values` its body binds: the `feature` of the type, the `value` expression with the
  `scope` it resolves names in, and under `nested` the values a nested body binds on the
  object that feature holds. A feature the body leaves unbound keeps what the type's shape
  states. The reflective metaobject `.metadata` appends is not in the record.

The root of the schema stays one behavior alone, the `artifact`, because that is what a
graph's id digests: a shape changes when a general of the type changes, and a graph's id
must not.

Shapes are read from the interpreter's own answer (`Context.FeaturesOf`), which is what it
instantiates an object from, through `lower.Shapes`; relations are read from the semantic
model (`DirectSupertypes`, `ReferencedFeature`, `DirectRedefinedFeatures`, and `LookupMember` under each of `MemberNames`)
through `lower.Content`, and traits from the same predicates the interpreter asks
(`EffectiveDirection`, `IsVariationFeature`, `VariantsOf`, `FeatureTypes`, `IsParameter` and
the rest), and connector ends from `ConnectorObjectEnds`, the list the interpreter attaches
a connector object from, and metadata from `ElementMetadataOf`. The determinism test asks a reader of each decoded corpus model all
that every related element specializes and redefines and its member under every name it or a
direct general has one, its traits and its ends, and of every element its metadata, and holds the answers to the
semantic model's.

## What the form does not carry yet

- **Spans, document names and documentation.** The form does not change when a model is
  reformatted or moved; where a record was written belongs to the trace map.
- **What is computed from the form**: footprints, the successions into a node, the nodes an
  object flow leaves, the footprints and steps of transitions.
- **The rest of a declaration a record names.** A `declareUsage`, an asserted usage, a
  performed type and an anonymous feature a binding reaches through are in the form by name and
  scope, and a performed action by the name its call spells. A model carries the features,
  types, multiplicities and values of its elements as shapes, and what each specializes,
  references and redefines with its members by name as relations, and what each is declared
  or classified as as traits, the ends a connector attaches and the metadata annotating it; the reflective metaobject of
  an element, the members and imports of a package and the other questions the
  interpreter asks of a declaration are not in it, so the interpreter cannot yet run from a
  decoded model, and names lowering left to the run are carried as written.
- **Calculations.** A calculation body is not an artifact kind.
- **The trace record format and the trace map**, each with its own schema.

Each of these is added by a later version of the form; a reader of this one refuses it.
