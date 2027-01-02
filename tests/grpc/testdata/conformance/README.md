# gRPC execution conformance cases

Layer 2 of the AGENTS.md §5.2 test contract for the gRPC service. Each case is a pair:

- `<name>.sysml` — a real model, parsed through the `ParseFile` RPC (stdlib loaded, semantic
  passes run). A case whose model reports a diagnostic *error* fails; import what you use
  (`import ScalarValues::*;`) rather than relying on an implicit library import.
- `<name>.expected.json` — the RPC to drive and the expected response.

`TestGRPCConformance` in `tests/grpc/conformance_test.go` discovers every `.expected.json`
in this directory, so adding a case is a data-only change.

## Expectation schema

`Convert` cases declare `library_references` entries with `id`, `qualified_name` and
`type`. They verify both array and compact output, with and without legacy stubs. A table
over 150 KiB is committed as `library_references_digest` instead (`sha256 <hex> rows <n>`
over its rows, one a line), and every other form is held to the table the digest pins.
`go test ./tests/grpc -run TestGRPCConformance -update-library-references` rewrites both
forms from the service's response.

| Field | Applies to | Meaning |
|---|---|---|
| `rpc` | all | `GetSymbol`, `Evaluate`, `Instantiate`, `ExecuteAction`, `ExecuteState`, `ApplyEdits`, `RunDocumentQuery`, `EvaluateCalc`, `RunRuns`, `SelfCheck`, `RecordRun`, `RenderView` or `Query` |
| `view`, `compartments` | RenderView | the view or `#<kind>:<name>` pseudo-view to render and the compartment folding (`positioned`, `most` or `ports`; empty is `positioned`) |
| `expected_node_names`, `expected_compartments`, `expected_edge_labels` | RenderView | the nodes drawn in order, the compartment each row is drawn in by the row's name, and the edge labels in order; `expected_error` a refusal instead |
| `expected_parallel` | RenderView | the names of the nodes drawn «parallel», in order; omit when none is |
| `form`, `palette`, `style`, `lines`, `direction`, `link`, `unplaced` | RenderView | the form to write the rendering in and the writer options it is written under; no `form` writes none and the response's `text` must be empty |
| `expected_text`, `expected_text_contains` | RenderView | the text written, whole or as the parts it must hold; a case stating a `form` states one of them |
| `expected_error_code` | RenderView | the status code a refusal stated by `expected_error` carries, as Connect names it (`invalid_argument`) |
| `rpc` | all | `GetSymbol`, `Evaluate`, `Instantiate`, `ExecuteAction`, `ExecuteState`, `ApplyEdits`, `RunDocumentQuery`, `EvaluateCalc`, `ImportData`, `EditElements`, `ImportDiagram` or `CompareResults` |
| `view`, `diagram_move`, `diagram_inline`, `import_dry_run` | ImportDiagram | the view exported as draw.io, the element whose cell is moved down before the file is imported (none: the export as written), whether the annotations go beside the elements, and whether to report without changing the model |
| `expected_edits` | ImportDiagram | the edits as `Kind target`, in order; `expected_content` is the edited model, also answered by a dry run |
| `changes`, `check` | EditElements | the transaction's changes, each a protojson `ElementChange`, in order, and whether to report without changing the model |
| `expected_created` | EditElements | the created elements' qualified names, in order; `expected_content` is the committed model, `expected_error` a refusal that leaves it unchanged and `expected_change_index` the change it names |
| `imports`, `import_dry_run` | ImportData | the imports (`name`, `content`, optional `import_format` and `import_map`), in order, and whether to report without changing the model |
| `expected_assignments` | ImportData | the assignments' descriptions over every import, in order; `expected_content` is the edited model, `expected_error` a refusal that leaves it unchanged |
| `results`, `actions`, `runs`, `seed`, `observe` | CompareResults | the results index as JSON, the configurations selected, the runs per configuration, the seed and stored-name → feature pairs |
| `expected_configurations` | CompareResults | per configuration in index order: `name`, `status`, `runs`, `completed`, `stored_runs`, `observables` (stored name → compared), `unresolved` and `lines_contain` |
| `rpc` | all | `GetSymbol`, `Evaluate`, `Instantiate`, `ExecuteAction`, `ExecuteState`, `ApplyEdits`, `RunDocumentQuery`, `EvaluateCalc`, `CheckBehavior`, `VerifyConstraint` or `VerifyRequirement` |
| `rpc` | all | `GetSymbol`, `Evaluate`, `Instantiate`, `ExecuteAction`, `ExecuteState`, `GetDiagnostics`, `ApplyEdits`, `RunDocumentQuery` or `EvaluateCalc` |

`ApplyEdits` sequence operations may carry the recursive action-body fields
`condition`, `value`, `target`, `via`, `until`, `body`, `else_body`,
`multiplicity` and `parameter`. Nested items use the same shape without an
owner or insertion point. An empty `else_body` means no else branch; explicit
empty else blocks are not authorable.
| `expression` | Evaluate | expression source to evaluate |
| `context_symbol_id` | Evaluate | optional FQN whose scope the expression is evaluated in |
| `subject_symbol_id` | Evaluate | optional FQN of a part/usage instantiated and evaluated against, so features read its feature values |
| `symbol_id` | GetSymbol, Instantiate, ExecuteAction, ExecuteState, EvaluateCalc, CheckBehavior | FQN of the subject |
| `lookup`, `expected_id` | GetSymbol, GetElementProperties | the kind `symbol_id` (`element_id`) is stated to be, `qualified_name` or `element_id` (none sends the legacy single string), and the id the symbol or element is answered under. Every id a GetSymbol answer reports — its own, its `child_ids`, its `members` — is also fetched back as an element id and must answer that id |
| `arguments` | EvaluateCalc | positional arguments bound to the calc's parameters |
| `tools` | EvaluateCalc | stand-ins under `internal/exec/analysis/testdata` built and registered from a manifest before the service is built |
| `inputs` | ExecuteAction | parameter name → value, bound before execution |
| `runs`, `seed`, `draws`, `observe_features` | RunRuns, RecordRun | the run count, the seed the draws start from (`seed` must be set unless `draws` fixes them; RunRuns refuses an unseeded request with a status error, which `expected_error` matches too), and the action features RunRuns tables; `symbol_id` names the action, `context_symbol_id` the Monte Carlo case run on `subject_symbol_id` |
| `self_check_package` | SelfCheck | rule packages applied beside `SysMLValidation` |
| `record_into` | RecordRun | the package the records go to (`Records` when empty); `symbol_id` names the case |
| `expected_row_count`, `expected_observables` | RunRuns | runs tabled, every one completed, and the observables each distribution counts |
| `expected_status`, `min_checks` | SelfCheck | the verdict (`holds` or `fails`) and the least number of constraint applications |
| `expected_package`, `expected_records` | RecordRun | the records generated, each resolvable by `GetSymbol` in the recorded model |
| `advance`, `seed`, `draws`, `clock_step` | ExecuteAction | the run options of `sysml -advance`, `-seed`, `-draws` and `-clock-step`; absent sends none |
| `disable_lint`, `enable_lint` | GetDiagnostics | lint codes left out of, and opt-in lint codes kept in, the diagnostics, as `sysml -disable-lint`/`-enable-lint` select them |
| `expected_codes`, `absent_codes` | GetDiagnostics | diagnostic codes the answer must carry, and must not |
| `events` | ExecuteState, ExecuteAction | event names injected, in order; an action's are posted to its performer once every token waits, each taken by the accept waiting for it |
| `trace`, `expected_trace` | ExecuteAction | ask for the run's trace, and the text of every record of it in order (`step a -> b`, `wait Go`, `accept Go`, `decide route -> 1->b`, `assign x = 3`, `complete`), checked on a failed run too |
| `trace`, `expected_trace_objects` | ExecuteState | ask for the run's trace, and the usages the objects taking its transitions are held under, in first-appearance order, one per object (a machine run on the exhibited usage's own path traces its owner's one run) |
| `advance`, `expected_final_time` | ExecuteState | the simulated time to run for after the events, and the clock the run ended at |
| `performer_symbol_id` | CheckBehavior, ExecuteAction, ExecuteState | FQN of the part/usage whose object performs the behavior, or a path from one into what it holds; an ExecuteAction on it joins the performance that object already holds or runs, so `inputs` must be the bindings its declaration states (an `instance_id` input names an object of the instantiated performer) |
| `check_property` | CheckBehavior | constraints or requirements evaluated at every stable state |
| `check_diverge` | CheckBehavior | features whose final value the schedule may decide |
| `expected_verdict` | CheckBehavior | `holds`, `fails` or `undecided` |
| `expected_violations` | CheckBehavior | the violations witnessed, in order: `kind`, `property`, `depth` |
| `expected_divergences` | CheckBehavior | feature → the final values it ends as, in order |
| `question` | VerifyConstraint | `evaluate`, `holds` or `satisfiable`; a solver question skips when no SMT solver is installed unless `OPENSYSML_REQUIRE_SMT` is set |
| `expected_status`, `expected_notes` | VerifyConstraint | the verdict's `status`, and the notes its answer rests on, in order: `kind` (`assumed_one` or `uncovered`), `subject`, `text` |
| `query` | Query | the standard's `Query` as protojson writes it (`scope`, `select`, `where`, `orderBy`) |
| `model` | all | the fixture parsed instead of `<name>.sysml`, so cases reading different elements of one model share it |
| `element_id`, `properties` | GetElementProperties | the element read — a qualified name, a positional id (`Owner::@2`) or an id an earlier answer carried — and the specification names of the properties asked for, in order; empty reads every property the element form carries |
| `expected_properties` | GetElementProperties | per property asked for, in order: `name`, `defining_class`, `many`, `derived`, the `values` as text — an element by its qualified name (its id when it has none), a literal as its text — and `unsupported_contains`, the text the reason must contain when the property has no answer; `expected_error` the in-band error instead |
| `expected_element_ids`, `expected_query_error` | Query | the ids the answer reports, in order; or text the refusal's status message must contain |
| `expected_reach_paths` | Instantiate, GetInstance | the path each instance of the graph says the traversal reached it by (`reached_by.path`), in graph order, the root's (for GetInstance the fetched object's) being empty; each holder must hold the instance under the feature and index the path ends with |
| `object_path` | InstancePaths, GetInstance | the object whose paths to list or whose graph to fetch (the graph must be the same fetched by the id it answers), as `DocumentObject.path`: the name a root was instantiated as, or a path through feature values from it (`Fuel::vehicle.wheels[2]`) |
| `expected_paths` | InstancePaths | every root-relative path to the object in traversal order, each as `<root>.<path>` (the root alone when the object is a root); `expected_error` a refusal instead |
| `instantiate` | RunDocumentQuery, VerifyRequirement, InstancePaths, GetInstance | FQNs `Instantiate` creates objects of first, in order, so the query can bind and enumerate them, or the verification is about the objects the model holds |
| `subject_symbol_id` | VerifyRequirement | optional FQN of the part/usage instantiated as the requirement's subject; absent, the requirement is checked over the objects the model holds, as the REPL's `%requirement` is over a session's |
| `expected_status`, `expected_verification_verdicts` | VerifyRequirement | the requirement verdict's `status`, and the body verdicts of the cases verifying it, in order: `case`, `kind`, `detail` (empty for a decided verdict) and `instance_type`, the type of the object the case ran on (empty for a run on none) |
| `query_id` | RunDocumentQuery | FQN of the document query to run |
| `bindings` | RunDocumentQuery | list of `{parameter, values}`, each value a document value bound to the parameter |
| `expected_columns` | RunDocumentQuery | full ordered projected-column name list |
| `expected_rows` | RunDocumentQuery | full ordered row list, each `{element, cells}` — the row's own document value and one list of document values per column |
| `expected_result` | Evaluate, EvaluateCalc | expected `Value`; a `metaobject` is `"<elementId> : <metaclassId>"`, the element by the id a client keeps for it (qualified name, positional id or the element form's `@id`) |
| `expected_attribute_names` | GetSymbol | full ordered attribute name list, own then inherited |
| `expected_kind`, `expected_child_ids` | GetSymbol | the symbol's kind, and the full ordered list of its members' ids: a named member's qualified name, an unnamed one's positional identity (`Owner::@3`), an unnamed connector end's element id (`Owner__c_pend0`), each of which `symbol_id` may name too |
| `expected_annotating_metadata_ids` | GetSymbol | full ordered list of the ids of the metadata usages annotating the symbol: its own prefix and body ones, then the `about` ones written elsewhere; `[]` requires none |
| `expected_attributes` | GetSymbol | attribute name → `{type, value_kind, value, unit}`; no `value_kind` requires no value |
| `expected_members` | GetSymbol | full ordered member list, own then inherited, each `{id, kind, inherited, inherited_from}`; library-inherited members are withheld from it |
| `min_withheld_library_members` | GetSymbol | the response must count at least this many library-inherited members withheld from `members` |
| `expected_metadata` | GetSymbol | metadata key → value the symbol must carry (`variation`, `variant`, `abstract`, `type`, …) |
| `absent_metadata` | GetSymbol | metadata keys the symbol must not carry |
| `expected_type_info` | GetSymbol | `{declared, resolved_id, types}`: the typing as written (empty when none is) and the derived `Feature::type` ids, most specific first |
| `expected_specializations` | GetSymbol | full ordered list of generalization edges, each `{kind, declared, target_id}`; `kind` is `typing`, `specializes`, `subsets`, `redefines` or `references`; a chained `references` target is one entry per chaining feature |
| `expected_feature_values` | Instantiate | feature name → `{materialized, value_kind, value, error}` |
| `expected_instance_count` | Instantiate | number of reachable instances in the response graph |
| `expected_outputs` | ExecuteAction, EvaluateCalc | output name → expected `Value`; for EvaluateCalc it is the outputs a calc usage computes when invoked without arguments |
| `expected_states_visited` | ExecuteState | full ordered state-visit trace |
| `expected_final_context` | ExecuteState | context entry name → expected `Value` |
| `expected_error` | all | substring the RPC's in-band `error` must contain (for `RunDocumentQuery`, the status error the call fails with) |
| `expected_final_time` | ExecuteAction | the simulation clock, in seconds, the run ended at |

A case without `expected_error` requires an empty `error` field. A case with `expected_error`
asserts only the error, and is how failure modes (for example an action whose successions leave no step to start at)
are pinned.

A feature value's `error` is a substring its `FeatureValue.error` must contain; one without an
error must carry none.

A value is `{"kind": <oneof field of pb.Value>, "value": <literal>}`, where `kind` is one of
`int_value`, `real_value`, `rational_value`, `bool_value`, `string_value`, `instance_id`,
`quantity`, `null`, `unset` or `sequence` — a `sequence` carrying its `elements` as values of this form in place of a literal, as a `[0..*]` output holding one value does; `unset` being a materialized feature value holding no value, as a valueless feature of a
value type does. A `rational_value`'s literal is the string `"<numerator>/<denominator>"`, sent
as written and answered in lowest terms. The assertion checks the oneof arm as well as the payload, so a value returned
with the wrong type fails; `instance_id`, `null` and `unset` assert the arm only, since instance
ids are assigned at runtime.

A document value (`RunDocumentQuery`) is `{"kind": <oneof field of pb.DocumentValue>, "value":
<literal>}`. Bound, `element_id` is the element's qualified name, `object` is `{"instance_id": n}`,
`{"path": "car.wheels[2]"}` or both, and `int_value`, `real_value`, `bool_value` and
`string_value` are their literals. Answered, `element_id` renders as `"<fqn> (<element_type>)"`,
`object` as `"<path> (#<id>) : <usage fqn> (<element_type>)"` — the path the object is reached by
from the binding (`#1.wheels[2]` bound by id, `Garage::car.wheels[2]` bound by name), its id, and
the usage it stands for — `verdict` as `"<text> on <path>: <verdict>"`, `state` as
`"<object path>.<machine> in <state path> (<region>)"`, `event` as `"<kind> at <time>: <text>"`
with the time in the spelling of its own arm, `quantity` as below, `infinity` asserts the arm
only, and the scalar arms compare their literals.

A `quantity`'s literal is the string `"<magnitude> [<unit as written>] = <reduction>"`, for
example `"5.4 [SI::km/SI::h] = 5/18·SI::metre·SI::second^-1"`: the magnitude in the unit it
was written in, then what that unit reduces to. A reduction of `1` is a dimensionless unit and
`absent` is a unit the service could not reduce.
