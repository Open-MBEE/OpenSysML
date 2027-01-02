# The Python API reference

This page documents every name exported by `opensysml.__all__`, grouped by
the module that defines it. For task-oriented help, see [Python client
guides](../clients/python/index.md): [models and symbols](../clients/python/models.md),
[instances and values](../clients/python/instances.md),
[verification and analysis](../clients/python/verification.md),
[editing and saving](../clients/python/editing-and-saving.md),
[queries and documents](../clients/python/queries.md),
[errors](../clients/python/errors.md),
[the service](../clients/python/service.md) and
[typed classes](../clients/python/typed-classes.md).

## opensysml

Top-level constants and functions for loading, evaluating, converting and
connecting to models.

::: opensysml.FORMAT_API_JSON
    options:
      heading_level: 3

::: opensysml.FORMAT_SYSML
    options:
      heading_level: 3

::: opensysml.FORMAT_TURTLE
    options:
      heading_level: 3

::: opensysml.ID_FORM_QUALIFIED
    options:
      heading_level: 3

::: opensysml.ID_FORM_UUID
    options:
      heading_level: 3

::: opensysml.CAPABILITY_ELEMENT_OPERATIONS
    options:
      heading_level: 3

::: opensysml.CAPABILITY_ELEMENT_PROPERTIES
    options:
      heading_level: 3

::: opensysml.CAPABILITY_INLINE_DOCUMENT_QUERY
    options:
      heading_level: 3

::: opensysml.CAPABILITY_QUERY_RESULT_VIEW
    options:
      heading_level: 3

::: opensysml.CAPABILITY_CONSTRAINT_BODY_AUTHORING
    options:
      heading_level: 3

::: opensysml.CAPABILITY_CHECK
    options:
      heading_level: 3

::: opensysml.CAPABILITY_STATE_ACTION_AUTHORING
    options:
      heading_level: 3

::: opensysml.CAPABILITY_BIG_INT_VALUES
    options:
      heading_level: 3

::: opensysml.CAPABILITY_RATIONAL_VALUES
    options:
      heading_level: 3

::: opensysml.CAPABILITY_CONVERT_DOCUMENTS
    options:
      heading_level: 3

::: opensysml.CAPABILITY_CONVERT_COMPACT
    options:
      heading_level: 3

::: opensysml.CAPABILITY_CONVERT_CHECK_DIAGNOSTICS
    options:
      heading_level: 3

::: opensysml.CAPABILITY_CONVERT_PROJECTION
    options:
      heading_level: 3

::: opensysml.CAPABILITY_USER_LIBRARY
    options:
      heading_level: 3

::: opensysml.CAPABILITY_PARSE_SOURCES_AFFECTED
    options:
      heading_level: 3

::: opensysml.CAPABILITY_PARSE_SOURCES_KEEP
    options:
      heading_level: 3

::: opensysml.CAPABILITY_RENDER_DOCUMENT_FILE_NAME

::: opensysml.CAPABILITY_RENDER_NODE_SHAPE

::: opensysml.CAPABILITY_RENDER_VIEW_ROLES

::: opensysml.CAPABILITY_IMPORT_DATA

::: opensysml.CAPABILITY_IMPORT_DIAGRAM

::: opensysml.CAPABILITY_IMPORT_DIAGRAM_STRUCTURE

::: opensysml.CAPABILITY_COMPARE_RESULTS
    options:
      heading_level: 3

::: opensysml.CAPABILITY_RUNS
    options:
      heading_level: 3

::: opensysml.CAPABILITY_SELF_CHECK
    options:
      heading_level: 3

::: opensysml.CAPABILITY_RECORD_RUN
    options:
      heading_level: 3

::: opensysml.load
    options:
      heading_level: 3

::: opensysml.loads
    options:
      heading_level: 3

::: opensysml.read_json
    options:
      heading_level: 3

::: opensysml.parse_sources
    options:
      heading_level: 3

::: opensysml.connect
    options:
      heading_level: 3

::: opensysml.connect_wasm
    options:
      heading_level: 3

::: opensysml.convert
    options:
      heading_level: 3

::: opensysml.migrate
    options:
      heading_level: 3

::: opensysml.evaluate
    options:
      heading_level: 3

::: opensysml.instantiate
    options:
      heading_level: 3

::: opensysml.DEFAULT_PORT
    options:
      heading_level: 3

::: opensysml.DEFAULT_CALL_TIMEOUT
    options:
      heading_level: 3

::: opensysml.__version__
    options:
      heading_level: 3

## Metamodel classes and the JSON reader

`opensysml.generate` creates classes for definitions in a user's SysML model. The separate
`opensysml.metamodel` package contains generated classes for the SysML metamodel itself. Use
`opensysml.read_json` to wrap an exported JSON document without starting a service:

```python
import opensysml
from opensysml.metamodel import PartDefinition, PartUsage

graph = opensysml.read_json("vehicle.json")
vehicle = next(
    definition for definition in graph.all(PartDefinition)
    if definition.declared_name == "Vehicle"
)
print([feature.declared_name for feature in vehicle.owned_feature])
for part in graph.all(PartUsage):
    print(part.declared_name)
```

Elements use the metaclass inheritance hierarchy, so `isinstance(part, Feature)` works. Property
names use `snake_case` primarily (`owned_feature`) and expose their SysML `camelCase` spelling as
an alias (`ownedFeature`) to the same descriptor. `PartUsage.from_json_key("partDefinition")`
returns the primary Python name, and `PartUsage.json_key("part_definition")` returns the JSON key.
Strings passed to `read_json` are file paths, not JSON text; bytes, mappings, and sequences of
element mappings are also accepted. The reader understands DataVersion and Commit envelopes.
Reference targets are checked against their declared metaclass ranges by default; pass
`check_ranges=False` to return out-of-range targets as written.

Missing keys raise `NotSupplied`, including absent multi-valued properties. Dangling `@id` and
unresolved `@ref` values raise `UnresolvedReference` when accessed. Invalid document structure
raises `MalformedDocument`, and a value outside its declared type raises `MalformedValue`.
These exceptions share `MetamodelError`, a subclass of `opensysml.errors.OpenSysMLError`:

| Error | Raised when |
| --- | --- |
| `NotSupplied` | A declared JSON key is absent; `.derived` identifies computed properties. |
| `UnresolvedReference` | A reference's `@id` is absent from the graph or its `@ref` cannot be resolved. |
| `MalformedValue` | A property value has the wrong primitive, enum, array, or reference shape, or (when range checks are enabled) a reference targets the wrong metaclass. |
| `MalformedDocument` | The input is not an element object/array, or has missing/duplicate IDs or types. |
| `UnknownJSONKey` | A JSON key is not declared for the selected metaclass. |

OpenSysML's `api-json` export carries the owned properties it writes plus some derived ones
(`ownedFeature`, `owner`, `qualifiedName`, `ownedMember`, ...). It carries no `feature`,
`inheritedFeature` or `definition`, and `type` only on some usages, so those reads raise
`NotSupplied` with `derived=True` until the engine serves derived properties. The export also
writes no `null` and no `[]`: an unset owned property, such as an unnamed element's
`declaredName`, is absent and raises `NotSupplied` too. sysml-toolkit `full-json` carries derived
properties as well. A reference to an element the document does not include, such as a
standard-library element, raises `UnresolvedReference` when read.
Providing engine-computed derived properties and loading JSON into the OpenSysML engine are
separate follow-up work. The metamodel's operations are evaluated by the engine on a parsed model
instead: see the `opensysml.element_operations` section below.

## opensysml.connection

Connections own or reach a service, and resolve their address and release; they speak gRPC or
Connect, with protobuf or JSON bodies, in cleartext or over TLS.

::: opensysml.Connection
    options:
      heading_level: 3

::: opensysml.split_target
    options:
      heading_level: 3

::: opensysml.PROTOCOL_GRPC
    options:
      heading_level: 3

::: opensysml.PROTOCOL_CONNECT
    options:
      heading_level: 3

::: opensysml.ENCODING_PROTOBUF
    options:
      heading_level: 3

::: opensysml.ENCODING_JSON
    options:
      heading_level: 3

::: opensysml.InsecureTokenWarning
    options:
      heading_level: 3

## opensysml.model

A parsed model is the entry point for symbol lookup, evaluation and execution.
`Model.render_view(view_name, ports="minimal", show=None, depth=0)` returns a typed
`RenderedView`; pass `ports="full"` to include every declared port, `show` to draw
optional notation elements (the result's `shown` lists the ones drawn) and `depth`
to bound how deep nested elements are drawn. `form="dot"` (or `"text"`, `"mermaid"`,
`"markdown"`, `"plantuml"`, `"d2"`, `"drawio"`, `"csv"`, `"tsv"`) also writes the view in
that form into the result's `text`, as `sysml -render-form` does, under the writer options
`palette`, `style`, `lines`, `direction`, `link` and `unplaced`; it needs the
`render_view_form` capability.
A `QVTSView::QueryResult` view is written in `"markdown"`, `"html"` or `"asciidoc"` instead, a document of its
header and rows; `"html"` and `"asciidoc"` need `query_result_view` as well.
`Model.diagnostics` is what the parse answered under the default lint selection;
`Model.refresh_diagnostics(disable_lint=(), enable_lint=())` asks the service again,
leaving out the lints `disable_lint` names and keeping the opt-in ones `enable_lint`
names, as `sysml -disable-lint`/`-enable-lint` select them (also
`Connection.diagnostics(model_hash, ...)`). A code naming no lint raises
`InvalidRequestError` naming the lints there are.
`Model.export_graphs(subject)` returns a typed `Graphs`: the canonical `graphs:1`
JSON of an action or state machine's lowered graph, its version and the subject
as resolved.

`Model.check_action(action, inputs=None, performer=None, properties=(), diverge=(),
free_inputs=(), assume=(), witness=False, depth=0, states=0, unroll=0, timeout=0.0,
engine=None)` and `Model.check_state_machine(...)` search every schedule of a
behavior as `sysml -check-property` does and return a typed `CheckResult`:
`verdict`, `lines`, `search` (a `CheckSearch`), `violations`, `divergences`,
`finals`, each witnessed by a `CheckWitness` whose `schedule` any run replays,
the symbolic engine's `claim`/`free_inputs`/`assumptions`, and `standing`. A
behavior or property the model lacks raises `ExecutionError`; a negative bound
`InvalidRequestError`; a service without the `check` capability
`MissingCapabilityError` before anything is sent.

::: opensysml.Model
    options:
      heading_level: 3

`Model.execute_state(..., trace=True)` returns typed `DocumentEvent` records in
the result's `trace` list and the discarded-record count in `trace_dropped`.
The option is capability-gated by `state_trace` and cannot be combined with an
explore schedule; the same option and result fields are available on
`Connection.execute_state`.
A failed traced run raises the existing `ExecutionError`, with its partial
records on `trace` and discarded count on `trace_dropped`.
`Model.execute_action(..., trace=True, events=["Go"], performer=...)` does the
same for an action under the `action_trace` capability: the result's `trace`
holds its token steps, waits, accepts, decisions and assignments (`feature`,
`value`), and each event is posted to the performer once every token waits.

`execute_action` and `execute_state` take the run options of the `sysml`
command: `advance` (simulated seconds to run for, reported back in
`final_time`), `seed` (the model's own draws), `draws` (`"random"`, `"min"`,
`"max"` or `"average"`) and `clock_step`. `run_analysis(..., tool_dry_run=True)`
previews the first external tool call instead of making it, as the result's
`tool_dry_run` (a `ToolDryRun`), and
`Connection.list_engines(probe=True)` starts each external engine and checks its
handshake before listing it.

## opensysml.symbol

Symbols represent declarations and their resolved facts in a model.

A symbol's members are what the service enumerates for it (KerML `Type::member`):
`children()` lists the members the symbol itself declares, its owned members, in
declaration order; `children(inherited=True)` adds the members inherited through
specialization and typing, in inheritance order, a redefining member hiding the one it
redefines and a private member of a supertype left out. `parts()`, `ports()`,
`bindings()`, `connections()` and `attributes()` are `members(kind=...)` filtered to a
kind, and take the same `inherited` and `library` arguments; `attributes()` alone
includes inherited attributes by default, the set `attribute_facts()` describes. An
inherited member reports `inherited` and `inherited_from`, the type declaring it.
Members inherited from standard-library content (the dozens every part has through
`Parts::Part` and `Base::Anything`) are withheld and counted in the returned list's
`withheld_library` — of the owned list too — unless `inherited=True, library=True`
fetches them; an owned member is never withheld, so `library` alone changes nothing.
Inherited members need the service's `symbol_members` capability; against an older
service `attributes()` alone still follows the declared specializations itself, as it
did before the service enumerated members. A member declared without a name
(`bind a = b;`, `part : P;`) is listed under its positional id (`Owner::@3`), which a
lookup resolves; one inherited from the standard library carries the positional id of
the library type declaring it (`Occurrences::Occurrence::@47`).

`annotating_metadata()` lists the metadata usages annotating the symbol (the inverse of
KerML `AnnotatingElement::annotatedElement`): the ones it owns, written as a `#M` prefix
or as `@M` / `metadata m : M` in its body, then the ones naming it in an `about` clause
elsewhere (`metadata m : M about Pump;`). An `about` usage is a member of the namespace
it is written in, not of what it annotates, so `children()` and `members()` do not list
it. Each result is a `Symbol` of kind `metadataUsage`: `type_facts` names the metadata
definition and `attribute_facts()` reads the values the annotation binds. It needs the
service's `symbol_annotating_metadata` capability.

A member is fetched as a feature of the symbol that lists it, so its
`metadata["direction"]` is the direction relative to that symbol: `cmd`, declared `out` in
`port def CmdPort`, reads `in` among the members of `port pIn : ~CmdPort`, and `out` when
looked up on its own with `model.symbol("Demo::CmdPort::cmd")`. This needs the service's
`symbol_member_direction` capability; an older service reports the declared direction.

A symbol also reports what its declaration writes: `short_name`, `owner_id`, `metaclass`,
`is_individual`, `is_composite`, `is_reference` and `is_end` (each `None` where the metaclass has
no such feature), `value` (`is_default`, `is_initial`, `expression_id`; `None` when no value is
written), `documentation`, `comments`, `textual_representations` and `annotated_element_ids`.
These need the service's `symbol_written_facts` capability and read empty without it.

Derived reads are made only when asked for:
`model.get(name="P::A", properties=["ownedMember"], all_supertypes=True)` fills
`Symbol.derived_properties`, decoded as `element_properties` decodes them, and
`Symbol.all_supertypes`. They need `symbol_derived_reads`; a service without it is refused
rather than answered without them.
`Symbol.excluded_documents` lists the documents those properties were derived without, each
with why, as `ElementProperties.excluded_documents` does.

::: opensysml.Symbol
    options:
      heading_level: 3

## opensysml.diagnostic

Diagnostics report parsing, analysis and execution findings.

::: opensysml.Diagnostic
    options:
      heading_level: 3

::: opensysml.DiagnosticFix
    options:
      heading_level: 3

::: opensysml.DiagnosticEdit
    options:
      heading_level: 3

## opensysml.enumeration

An enum literal carries its declaration identity and any scalar value.

::: opensysml.EnumLiteral
    options:
      heading_level: 3

## opensysml.instance

An instance exposes feature values decoded from the service response, and says how the
graph it belongs to reached it: `owner` is the instance holding it along the path the
traversal came by, `feature` the holder's feature it is a value of and `path` the whole
path from the root (`powertrain.engine.fuelIn`, `wheels[2]`), none for the root. One
object is often a value of several features — a port and the connector end referencing it
are one object — so `paths()` asks the service for every root-relative path that reaches
it, aliases through connector ends and reference usages included, in traversal order.
The service bounds that search (1000 paths, 8 steps deep); the list it returns is an
`InstancePaths` whose `truncated` says when the bound cut it short. Both need the
`instance_paths` capability. These are attributes of the instance, and a real attribute
always wins over a feature of the same name: a model feature called `owner`, `feature`,
`index`, `path` or `paths` (like one called `id` or `get`) is read by name,
`inst["path"]` or `inst.get("path")`, not as `inst.path`.

The service serializes at most 1000 objects of one graph, eight levels deep. A feature value
naming an object past that bound is an `InstanceRef`, which holds the object's id and no
feature values. `Model.get_instance()` fetches the object the service still holds, with
the graph below it, by that reference, by its id or by a path (`"graphRoot.leaves[1000]"`);
it instantiates nothing and needs the `instance_fetch` capability. An `Instance` is accepted
only when this model's population holds it: one a verification returned is numbered apart,
so it is refused with a `ValueError` rather than read as the held object with the same id.

```python
leaf = root["leaves"][-1]             # InstanceRef(id=1101): past the bound
model.get_instance(leaf).core.mass    # the object itself, and what it holds
model.get_instance("graphRoot.leaves[1100]").id == leaf.id   # True
```

```python
with Connection() as conn:
    model = conn.load("vehicle.sysml")
    vehicle = conn.instantiate(model.hash, "Fuel::vehicle")
    port = vehicle.powertrain.engine.fuelIn
    port.owner is vehicle.powertrain.engine   # True
    port.feature                              # 'fuelIn'
    port.path                                 # 'powertrain.engine.fuelIn'
    [str(p) for p in port.paths()]
    # ['Fuel::vehicle.fuelLine.consumer', 'Fuel::vehicle.powertrain.engine.fuelIn']
```

::: opensysml.Instance
    options:
      heading_level: 3

::: opensysml.InstancePaths
    options:
      heading_level: 3

::: opensysml.population_generation
    options:
      heading_level: 3

::: opensysml.InstancePath
    options:
      heading_level: 3

::: opensysml.PathStep
    options:
      heading_level: 3

## opensysml.typed

The generated-class base supplies a typed view over an `Instance`.

::: opensysml.TypedObject
    options:
      heading_level: 3

## opensysml.typefacts

Static type, multiplicity and specialization facts resolved for symbols.

::: opensysml.TypeFacts
    options:
      heading_level: 3

::: opensysml.TypeRef
    options:
      heading_level: 3

::: opensysml.Multiplicity
    options:
      heading_level: 3

::: opensysml.Specialization
    options:
      heading_level: 3

::: opensysml.SymbolFacts
    options:
      heading_level: 3

::: opensysml.AttributeFacts
    options:
      heading_level: 3

## opensysml.capabilities

Capability names and the error raised when a service omits required support.

::: opensysml.ServerInfo
    options:
      heading_level: 3

::: opensysml.MissingCapabilityError
    options:
      heading_level: 3

## opensysml.values

Decoded value kinds carried by the service wire format.

::: opensysml.UNSET
    options:
      heading_level: 3

::: opensysml.UnsetType
    options:
      heading_level: 3

::: opensysml.Undetermined
    options:
      heading_level: 3

::: opensysml.CoordinateFrame
    options:
      heading_level: 3

::: opensysml.CoordinateTransformation
    options:
      heading_level: 3

::: opensysml.MeasurementScale
    options:
      heading_level: 3

::: opensysml.FramePlacement
    options:
      heading_level: 3

::: opensysml.FrameStep
    options:
      heading_level: 3

::: opensysml.FrameRotation
    options:
      heading_level: 3

::: opensysml.AffineTransformation3d
    options:
      heading_level: 3

::: opensysml.FramePose
    options:
      heading_level: 3

::: opensysml.Array
    options:
      heading_level: 3

::: opensysml.Vector
    options:
      heading_level: 3

::: opensysml.VectorQuantity
    options:
      heading_level: 3

::: opensysml.MeasurementRef
    options:
      heading_level: 3

::: opensysml.Function
    options:
      heading_level: 3

::: opensysml.Metaobject
    options:
      heading_level: 3

::: opensysml.SetValue
    options:
      heading_level: 3

::: opensysml.TensorQuantity
    options:
      heading_level: 3

::: opensysml.InstanceRef
    options:
      heading_level: 3

::: opensysml.INFINITY
    options:
      heading_level: 3

## opensysml.conversion

Format conversion and migration results, including experimental-feature notices.

::: opensysml.Projection
    options:
      heading_level: 3

::: opensysml.Conversion
    options:
      heading_level: 3

::: opensysml.LibraryReference
    options:
      heading_level: 3

::: opensysml.format_of_path
    options:
      heading_level: 3

::: opensysml.ExperimentalFeatureWarning
    options:
      heading_level: 3

::: opensysml.is_experimental
    options:
      heading_level: 3

::: opensysml.Migration
    options:
      heading_level: 3

::: opensysml.MigrationEntry
    options:
      heading_level: 3

::: opensysml.MigrationReport
    options:
      heading_level: 3

::: opensysml.is_v1
    options:
      heading_level: 3

## opensysml.edit

Typed operations for changing a model's original notation.

::: opensysml.Editor
    options:
      heading_level: 3

::: opensysml.Body
    options:
      heading_level: 3

::: opensysml.EditResult
    options:
      heading_level: 3

::: opensysml.AppliedEdit
    options:
      heading_level: 3

::: opensysml.EditedDocument
    options:
      heading_level: 3

## opensysml.errors

The public exception hierarchy for client, service, model and edit failures.

::: opensysml.Referrer
    options:
      heading_level: 3

::: opensysml.OpenSysMLError
    options:
      heading_level: 3

::: opensysml.AnalysisRunError
    options:
      heading_level: 3

::: opensysml.AuthenticationError
    options:
      heading_level: 3

::: opensysml.ChecksumMismatchError
    options:
      heading_level: 3

::: opensysml.ConnectionError
    options:
      heading_level: 3

::: opensysml.ConversionError
    options:
      heading_level: 3

::: opensysml.ExecutionError
    options:
      heading_level: 3

::: opensysml.FeatureValueError
    options:
      heading_level: 3

::: opensysml.MigrationError
    options:
      heading_level: 3

::: opensysml.EditError
    options:
      heading_level: 3

::: opensysml.NoEditsError
    options:
      heading_level: 3

::: opensysml.EditTargetError
    options:
      heading_level: 3

::: opensysml.InvalidEditError
    options:
      heading_level: 3

::: opensysml.RenameReferencedError
    options:
      heading_level: 3

::: opensysml.OverlappingEditsError
    options:
      heading_level: 3

::: opensysml.EditResultError
    options:
      heading_level: 3

::: opensysml.OwnerNotFoundError
    options:
      heading_level: 3

::: opensysml.OwnerNotNamespaceError
    options:
      heading_level: 3

::: opensysml.IllegalMemberKindError
    options:
      heading_level: 3

::: opensysml.MemberNameTakenError
    options:
      heading_level: 3

::: opensysml.DeleteReferencedError
    options:
      heading_level: 3

::: opensysml.OwnerInsideTargetError
    options:
      heading_level: 3

::: opensysml.MoveReferencedError
    options:
      heading_level: 3

::: opensysml.ReferencedElsewhereError
    options:
      heading_level: 3

::: opensysml.InstanceTypeError
    options:
      heading_level: 3

::: opensysml.InvalidRequestError
    options:
      heading_level: 3

::: opensysml.StaleInstanceError
    options:
      heading_level: 3

::: opensysml.ManifestSignatureError
    options:
      heading_level: 3

::: opensysml.ModelError
    options:
      heading_level: 3

::: opensysml.ModelFileNotFoundError
    options:
      heading_level: 3

::: opensysml.ModelNotFoundError
    options:
      heading_level: 3

::: opensysml.ServiceError
    options:
      heading_level: 3

::: opensysml.ServiceTimeoutError
    options:
      heading_level: 3

::: opensysml.StaleServiceError
    options:
      heading_level: 3

::: opensysml.SymbolNotFoundError
    options:
      heading_level: 3

::: opensysml.UnresolvedChildError
    options:
      heading_level: 3

::: opensysml.ViewNotFoundError
    options:
      heading_level: 3

::: opensysml.TypeMismatchError
    options:
      heading_level: 3

::: opensysml.UnpinnedReleaseError
    options:
      heading_level: 3

::: opensysml.UnsignedReleaseError
    options:
      heading_level: 3

::: opensysml.SigstoreUnavailableError
    options:
      heading_level: 3

::: opensysml.UnsupportedOperationError
    options:
      heading_level: 3

::: opensysml.UnsupportedValueError
    options:
      heading_level: 3

::: opensysml.WrongKindError
    options:
      heading_level: 3

## opensysml.verdict

Typed outcomes for verification, validation, calculation and analysis.

::: opensysml.Verdict
    options:
      heading_level: 3

::: opensysml.CalcResult
    options:
      heading_level: 3

::: opensysml.AnalysisResult
    options:
      heading_level: 3

::: opensysml.CaseEvaluation
    options:
      heading_level: 3

::: opensysml.SweepRow
    options:
      heading_level: 3

::: opensysml.SweepTable
    options:
      heading_level: 3

::: opensysml.RunsResult
    options:
      heading_level: 3

::: opensysml.RunDistribution
    options:
      heading_level: 3

::: opensysml.RunPercentile
    options:
      heading_level: 3

::: opensysml.RunHistogramBin
    options:
      heading_level: 3

::: opensysml.RunCountedValue
    options:
      heading_level: 3

::: opensysml.SelfCheckResult
    options:
      heading_level: 3

::: opensysml.SelfCheckFinding
    options:
      heading_level: 3

::: opensysml.Recording
    options:
      heading_level: 3

::: opensysml.RecordedDocument
    options:
      heading_level: 3

::: opensysml.CheckResult
    options:
      heading_level: 3

::: opensysml.CheckSearch
    options:
      heading_level: 3

::: opensysml.CheckViolation
    options:
      heading_level: 3

::: opensysml.CheckWitness
    options:
      heading_level: 3

::: opensysml.CheckDivergence
    options:
      heading_level: 3

::: opensysml.CheckDivergentValue
    options:
      heading_level: 3

::: opensysml.CheckFinal
    options:
      heading_level: 3

::: opensysml.ToolDryRun
    options:
      heading_level: 3

::: opensysml.Validation
    options:
      heading_level: 3

::: opensysml.VerificationVerdict
    options:
      heading_level: 3

## opensysml.exploration

Outcomes and search metadata returned by behavior exploration.

::: opensysml.Exploration
    options:
      heading_level: 3

::: opensysml.Outcome
    options:
      heading_level: 3

::: opensysml.Coverage
    options:
      heading_level: 3

::: opensysml.CoverageEntry
    options:
      heading_level: 3

## opensysml.action_run

Action outputs decoded from a completed run.

::: opensysml.ActionOutputs
    options:
      heading_level: 3

## opensysml.engines

Registered analysis engines and the evidence standing of their answers.

::: opensysml.Bound
    options:
      heading_level: 3

::: opensysml.EngineInfo
    options:
      heading_level: 3

::: opensysml.Standing
    options:
      heading_level: 3

## opensysml.query

Results and errors from the standard query model.

::: opensysml.QueryElement
    options:
      heading_level: 3

::: opensysml.QueryElements
    options:
      heading_level: 3

::: opensysml.QueryError
    options:
      heading_level: 3

## opensysml.element_properties

An element's metamodel properties by their specification names, as
`Model.element_properties` and `Symbol.properties` answer them.

::: opensysml.ElementProperties
    options:
      heading_level: 3

::: opensysml.ElementProperty
    options:
      heading_level: 3

::: opensysml.ElementIdentity
    options:
      heading_level: 3

## opensysml.element_operations

The operations the KerML and SysML metamodels declare, callable under their specification names
on an element of a parsed model: `Model.invoke_operation`, `Symbol.invoke` and
`Symbol.operations`. The service evaluates each by the body the specification gives it, over the
model with its implied relationships included (`element_operations` capability).
`Model.invoke_operation` is the model-level form of `Connection.invoke_element_operation`: it
carries the loaded model's hash, so a script never passes one.

```python
leaf = model.get("Demo::Leaf")
leaf.operations.specializes(supertype="Demo::Base").value          # True
[str(t) for t in leaf.operations.allSupertypes().elements]         # ['Demo::Leaf', 'Demo::Mid', ...]
inherited = leaf.operations.inheritedMemberships(excludeImplied=True)
model.invoke_operation("resolve", "Demo::Leaf", qualifiedName="Base::mass").value
```

Arguments are keyword arguments by parameter name: an element is an `ElementIdentity` an answer
carried, a `Symbol`, or a string holding its qualified name or id; a collection is a list. Every
call also takes them as one mapping after the element, as the connection-level call does, and
on `Model.invoke_operation` that is how to give a parameter the specification names `name` or
`element` (`resolveLocal`, `resolveVisible`, `namesOf`, `includeAsMember`, `includeAsExposed`),
since those keywords name the element there:

```python
model.invoke_operation("resolveVisible", "Demo", {"name": "Leaf"}).value
model.invoke_operation("namesOf", "Demo", {"element": "Demo::Leaf"}).values   # ['Leaf']
model.get("Demo").operations.resolveVisible(name="Leaf").value                # a symbol's keywords are all arguments
```

A
result that cannot be answered says why in `OperationResult.unsupported` rather than raising.

`membershipsOfVisibility` (with the name resolution through it), `inheritedMemberships` over
aliases of one feature and `visibilityOf` over two imports of one member answer their
specification body where properties and name resolution answer otherwise: the table under
`InvokeElementOperation` in `docs/reference/wire-contract.md` gives each case.

::: opensysml.OperationResult
    options:
      heading_level: 3

::: opensysml.element_operations.Operations
    options:
      heading_level: 3

## opensysml.sources

Named file and inline source documents parsed together into one model.

::: opensysml.SourceDocument
    options:
      heading_level: 3

## opensysml.document

Typed query rows, document values, and document and view render results.

::: opensysml.DocumentEvent
    options:
      heading_level: 3

::: opensysml.DocumentQueryError
    options:
      heading_level: 3

::: opensysml.DocumentQueryResult
    options:
      heading_level: 3

::: opensysml.RenderCanvas
    options:
      heading_level: 3

::: opensysml.RenderEdge
    options:
      heading_level: 3

::: opensysml.RenderGeometry
    options:
      heading_level: 3

::: opensysml.RenderNode
    options:
      heading_level: 3

::: opensysml.RenderNote
    options:
      heading_level: 3

::: opensysml.RenderFrame
    options:
      heading_level: 3

::: opensysml.RenderHeaderField
    options:
      heading_level: 3

::: opensysml.RenderPoint
    options:
      heading_level: 3

::: opensysml.RenderPort
    options:
      heading_level: 3

::: opensysml.RenderRow
    options:
      heading_level: 3

::: opensysml.RenderSpan
    options:
      heading_level: 3

::: opensysml.RenderStyle
    options:
      heading_level: 3

::: opensysml.RenderedView
    options:
      heading_level: 3

::: opensysml.Graphs

::: opensysml.ImportResult

::: opensysml.ImportedFile

::: opensysml.ImportedValue

::: opensysml.DiagramImportResult

::: opensysml.DiagramEdit

::: opensysml.Comparison

::: opensysml.ConfigurationComparison

::: opensysml.ObservableComparison

::: opensysml.ComparedDistribution

::: opensysml.StatisticDifference

::: opensysml.CaseStatistics

::: opensysml.CaseStatistic
    options:
      heading_level: 3

::: opensysml.DocumentRow
    options:
      heading_level: 3

::: opensysml.DocumentState
    options:
      heading_level: 3

::: opensysml.DocumentVerdict
    options:
      heading_level: 3

::: opensysml.ElementRef
    options:
      heading_level: 3

::: opensysml.ObjectRef
    options:
      heading_level: 3
