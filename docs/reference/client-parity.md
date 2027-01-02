# Client feature parity

This page records the eight remote clients' RPC coverage, request options and cross-cutting
features, and links the test that proves each feature cell. The Go package
[`client/opensysml`](api.md) is the reference wrapper. The Jupyter kernel is a consumer of the
Python client and is not a separate row.

Legend: **typed** — a typed wrapper with a test; **raw** — reachable only through the raw
response (`wire()`, the decoded dictionary); **—** — absent, listed under *Open gaps*.

## RPC coverage

Each client wraps the service RPCs except for the gaps below. These are gaps in dedicated
client methods, not in the service. The service has no streaming RPC.

| Client | RPCs without wrappers | Public low-level path |
|---|---|---|
| Go | None | Not needed |
| Python | None | Not needed |
| Node/TypeScript (Connect) | `EditElements` | `connection.rpc.getInstance` |
| Java | `EditElements` | None |
| Rust | `EditElements` | `Connection::call` |
| .NET | `EditElements` | `Connection.CallAsync` |
| Julia | `EditElements` | `OpenSysML.call` |
| MATLAB/Octave | `EditElements` | `opensysml.call` or `opensysml.callRaw` |

`EditElements` makes a transaction of element changes (set, create and remove, checked or
committed all together). Go wraps it as `Client.EditElements`, which answers an `ElementEdit`
with `Set`, `Create`, `Remove`, `Check`, `Commit` and `Abort`; Python as
`Model.edit_elements()`, which answers an `ElementEdit` with the same methods in snake case.
The other clients reach it through their low-level path until they wrap it
(see [Open gaps](#open-gaps)).

`GetInstance` fetches a held object by ID or path and returns its graph. Go exposes it as
`Client.GetInstance`, Python as `Model.get_instance()`, Node as `Model.getInstance()`,
Julia as `get_instance(model, object)`, and .NET as `Model.GetInstanceAsync` and
`Model.GetInstanceAtAsync`. `InstancePaths` lists
root-relative paths to a held object (Julia: `instance_paths(model, object)`).
The [shared conformance suite](clients.md#every-client-runs-the-same-conformance-suite)
reports skipped scenarios as well as those each client exercises.

In Node, pass an ID or path verified against the model's current held population.
`getInstance` requires `instance_fetch`; `instancePaths` requires only `instance_paths`.

## Capabilities

The service announces what it can do as capability names (`GetServerInfo.capabilities`), and
a client binds a capability by declaring its name in its capabilities module and gating or
decoding by it: `symbol_members` is bound where `Symbol.members` is typed with its provenance
and `include_library_members` can be asked for, `element_properties` where
`GetElementProperties` is a typed call, `instance_paths` where `InstancePaths` is one and
`reached_by` is read. The table below is the checklist of every capability the service
announces against every client, in the service's order. **Not bound** means the client declares
no such name, or — the Go package is held to this — declares it and does nothing by it: it
neither gates on the capability nor decodes what it populates, and a program that needs it
reads the raw response or uses another client.

`TestClientCapabilityChecklist` in `tests/hygiene` holds this table to the code in both
directions: every capability `sysml-grpc` announces must have a row, a row must name a
capability the service still announces, and each cell must agree with the client's
capabilities module (`client/python/opensysml/capabilities.py`, `client/opensysml/types.go`,
`client/node/src/core/capabilities.ts`, `Capabilities.java`,
`client/rust/opensysml/src/capabilities.rs`, `client/julia/OpenSysML/src/capabilities.jl`,
`client/matlab/+opensysml/capabilities.m`, and the `const string` declarations of
`client/dotnet/src/OpenMBEE.OpenSysML/Capabilities.cs`). A capability added to the service without a row,
or bound in a client without its cell saying so, fails the suite, so the table cannot drift
from the clients and a gap is a stated gap rather than a silent one.

| Capability | Python | Go | Node | Java | Rust | Julia | MATLAB | .NET |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `type_facts` | bound | bound | bound | bound | bound | bound | bound | bound |
| `convert` | bound | bound | bound | bound | bound | bound | bound | bound |
| `verification` | bound | bound | bound | bound | bound | bound | bound | bound |
| `query` | bound | bound | bound | bound | bound | bound | bound | bound |
| `oslc_query` | bound | bound | bound | bound | bound | bound | bound | bound |
| `enum_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `evaluate_subject` | bound | bound | bound | bound | bound | bound | bound | bound |
| `symbol_attributes` | bound | bound | bound | bound | bound | bound | bound | bound |
| `unset_value` | bound | bound | bound | bound | bound | bound | bound | bound |
| `feature_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `apply_edits` | bound | bound | bound | bound | bound | bound | bound | bound |
| `authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `inline_language` | bound | bound | bound | bound | bound | bound | bound | bound |
| `parse_graph_formats` | bound | bound | bound | bound | bound | bound | bound | bound |
| `strict_conformance` | bound | bound | bound | bound | bound | bound | bound | bound |
| `document_query` | bound | bound | bound | bound | bound | bound | bound | bound |
| `inline_document_query` | bound | bound | bound | bound | bound | bound | bound | bound |
| `symbol_name_resolution` | bound | bound | bound | bound | bound | bound | bound | bound |
| `user_library` | bound | not bound | bound | not bound | bound | bound | bound | bound |
| `query_result_view` | bound | bound | bound | bound | bound | bound | bound | bound |
| `render_document` | bound | bound | bound | bound | bound | bound | bound | bound |
| `parse_sources` | bound | bound | bound | bound | bound | bound | bound | bound |
| `complex_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `structured_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `measurement_refs` | bound | bound | bound | bound | bound | bound | bound | bound |
| `function_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `set_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `tensor_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `verification_verdicts` | bound | bound | bound | bound | bound | bound | bound | bound |
| `infinity_value` | bound | not bound | bound | bound | bound | bound | bound | bound |
| `diagnostic_codes` | bound | bound | bound | bound | bound | bound | bound | bound |
| `schedule` | bound | bound | bound | bound | bound | bound | bound | bound |
| `case_evaluations` | bound | bound | bound | bound | bound | bound | bound | bound |
| `schedule_explore` | bound | bound | bound | bound | bound | bound | bound | bound |
| `final_time` | bound | bound | bound | bound | bound | bound | bound | bound |
| `engines` | bound | bound | bound | bound | bound | bound | bound | bound |
| `metaobject_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `symbol_members` | bound | bound | bound | bound | bound | bound | bound | bound |
| `undetermined_value` | bound | bound | bound | bound | bound | bound | bound | bound |
| `coordinate_frame_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `engines_external` | bound | not bound | bound | not bound | bound | bound | bound | bound |
| `edit_documents` | bound | bound | bound | bound | bound | bound | bound | bound |
| `performer` | bound | bound | bound | bound | bound | bound | bound | bound |
| `render_document_html` | bound | bound | bound | bound | bound | bound | bound | bound |
| `render_document_asciidoc` | bound | bound | bound | bound | bound | bound | bound | bound |
| `connection_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `satisfy_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `requirement_constraint_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `member_modifiers` | bound | bound | bound | bound | bound | bound | bound | bound |
| `transition_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `verification_questions` | bound | bound | bound | bound | bound | bound | bound | bound |
| `verification_arguments` | bound | bound | bound | bound | bound | bound | bound | bound |
| `query_order_by` | bound | bound | bound | bound | bound | bound | bound | bound |
| `verification_objective_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `runs` | bound | bound | bound | bound | bound | bound | bound | bound |
| `self_check` | bound | bound | bound | bound | bound | bound | bound | bound |
| `record_run` | bound | bound | bound | bound | bound | bound | bound | bound |
| `metadata_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `metadata_prefix_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `sequence_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `implicit_parameters` | bound | bound | bound | bound | bound | bound | bound | bound |
| `constraint_body_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `state_action_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `import_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `documentation_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `comment_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `action_body_statement_authoring` | bound | bound | bound | bound | bound | bound | bound | bound |
| `migrate` | bound | bound | bound | bound | bound | bound | bound | bound |
| `migrate_project_id` | bound | bound | bound | bound | bound | bound | bound | bound |
| `big_int_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `rational_values` | bound | bound | bound | bound | bound | bound | bound | bound |
| `state_trace` | bound | bound | bound | bound | bound | bound | bound | bound |
| `action_trace` | bound | bound | bound | bound | bound | bound | bound | bound |
| `render_view` | bound | bound | bound | bound | bound | bound | bound | bound |
| `render_view_form` | bound | bound | bound | bound | bound | bound | bound | bound |
| `render_node_shape` | bound | bound | bound | bound | bound | bound | bound | bound |
| `render_view_roles` | bound | bound | bound | bound | bound | bound | bound | bound |
| `symbol_lookup_kind` | bound | bound | bound | bound | bound | bound | bound | bound |
| `export_graphs` | bound | bound | bound | bound | bound | bound | bound | bound |
| `import_data` | bound | bound | bound | bound | bound | bound | bound | bound |
| `element_edits` | bound | bound | not bound | not bound | not bound | not bound | not bound | not bound |
| `import_diagram` | bound | bound | bound | bound | bound | bound | bound | bound |
| `import_diagram_structure` | bound | bound | bound | bound | bound | bound | bound | bound |
| `compare_results` | bound | bound | bound | bound | bound | bound | bound | bound |
| `instance_paths` | bound | bound | bound | bound | bound | bound | bound | bound |
| `instance_fetch` | bound | bound | bound | bound | bound | bound | bound | bound |
| `check` | bound | bound | bound | bound | bound | bound | bound | bound |
| `convert_documents` | bound | bound | bound | bound | bound | bound | bound | bound |
| `convert_compact` | bound | bound | bound | bound | bound | bound | bound | bound |
| `convert_library_references` | bound | bound | bound | bound | bound | bound | bound | bound |
| `convert_library_stubs` | bound | bound | bound | bound | bound | bound | bound | bound |
| `convert_inherited_members` | bound | bound | bound | bound | bound | bound | bound | bound |
| `convert_check_diagnostics` | bound | bound | bound | bound | bound | bound | bound | bound |
| `convert_projection` | bound | bound | bound | bound | bound | bound | bound | bound |
| `parse_sources_affected` | bound | bound | bound | bound | bound | bound | bound | bound |
| `parse_sources_keep` | bound | bound | bound | bound | bound | bound | bound | bound |
| `render_document_file_name` | bound | not bound | bound | bound | bound | bound | bound | bound |
| `order_dependence` | bound | not bound | bound | not bound | bound | bound | bound | bound |
| `verdict_notes` | bound | bound | bound | bound | bound | bound | bound | bound |
| `element_properties` | bound | bound | bound | bound | bound | bound | bound | bound |
| `element_properties_implied` | bound | bound | bound | bound | bound | bound | bound | bound |
| `graph_cutoff_warnings` | bound | not bound | bound | not bound | bound | bound | bound | bound |
| `unit_system` | bound | bound | bound | bound | bound | bound | bound | bound |
| `symbol_annotating_metadata` | bound | bound | bound | bound | bound | bound | bound | bound |
| `symbol_member_direction` | bound | bound | bound | bound | bound | bound | bound | bound |
| `symbol_written_facts` | bound | bound | bound | bound | bound | bound | bound | bound |
| `symbol_derived_reads` | bound | bound | bound | bound | bound | bound | bound | bound |

All eight clients bind the `unit_system` request option with the same name and default. Julia
and .NET also report the system an answer names on their result types.


## Request options

| Option | Go | Python | Node | Java | Rust | Julia | MATLAB | .NET |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `Convert.id_form` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_conversion.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/convert.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelConversionTests.cs) |
| `Convert.inherited_members` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_conversion.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/convert.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/EditorTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/src/conversion.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelConversionTests.cs) |
| `Convert.include_library_stubs` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_conversion.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/convert.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelConversionTests.cs) |
| `ConvertResponse.library_references` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_conversion.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/convert.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelConversionTests.cs) |
| `Convert.documents` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelConversionTests.cs) |
| `Convert.compact`, `omit_derived`, `keep_derived` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_conversion.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/convert-options.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/compact_affected.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelConversionTests.cs) |
| `Convert.include_check_diagnostics` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_conversion.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/convert-options.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/compact_affected.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelConversionTests.cs) |
| `Query.oslc_query` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/surface_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_query.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/query.test.ts) | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelQueryDocsTests.cs) |
| `Query.order_by` (capability gated) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/surface_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_query.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/query.test.ts) | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelQueryDocsTests.cs) |
| `ParseSources.base_model_hash` / `affected` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_parse_sources.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/sources.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/compact_affected.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelParseTests.cs) |
| `ParseSources.keep` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/keep_internal_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_parse_sources.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/sources.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/PublicTypesTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/compact_affected.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_errors_capabilities.m) | not bound |
| `RunSweep.samples` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/sweep_test.go) | typed | typed | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelAnalysisTests.cs) |
| `ListEngines` engine origin (`kind`, `protocol`, `source`, `command`, `version`, `served`) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/engines_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_engines.py) | typed | typed | typed | typed | typed | typed |
| `RenderView.compartments` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/surface_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_document.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/document.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelQueryDocsTests.cs) |
| `RenderView.roles` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/surface_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_document.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/document.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelQueryDocsTests.cs) |
| `RenderView.show`, `depth`, `ports` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/surface_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_document.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/document.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelQueryDocsTests.cs) |
| `ImportData.import_as` | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_import_compare.py) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/importCompare.test.ts) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelGraphDataTests.cs) |
| `RenderDocument.form` (markdown, html, asciidoc) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/render_view_form_test.go) | typed | typed | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelQueryDocsTests.cs) |

## Cross-cutting features

| Feature | Python | Node | Java | Rust | Julia | MATLAB | .NET |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Bearer token (`OPENSYSML_GRPC_TOKEN`, explicit) | typed | typed | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/BearerTokenTests.cs) |
| TLS to a remote service | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_transport.py) | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ConnectionTest.java) | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/NetworkFailureTests.cs) |
| Transport: Connect protobuf / JSON | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_transport.py) | typed | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ConnectTransportTests.cs) |
| In-process WebAssembly engine | [typed (`connect_wasm`; a running call past its deadline or interrupted, or `close()`, stops the module, then connect again; a waiting one is dropped unsent and the module runs on; at most 1,024 calls / 256 MiB wait, then `RESOURCE_EXHAUSTED`)](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_wasm.py) | typed (`connectWasm`) | typed (`inProcess`, optional Chicory WASI host) | typed (`Connection::wasm`, optional `wasm` feature) | typed (`connect_wasm`, optional Wasmtime on POSIX; explicit run and lint options require `run_lint_options`) | — | [typed (`WasmEngine.OpenAsync`)](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/WasmModuleTests.cs) |
| Configurable response-size limit | | | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/TransportFailureTest.java) | | | | |
| Caller-supplied HTTP client | | | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/TransportFailureTest.java) | | | | |
| Cleartext bearer-token guard | | | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/TransportFailureTest.java) | | | | |
| Deadlines / timeouts | typed | typed | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/NetworkFailureTests.cs) |
| Typed `UNAUTHENTICATED` error | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/errors.test.ts) | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_errors_capabilities.m) | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/BearerTokenTests.cs) |
| Typed `NOT_FOUND` split (model / file / symbol) | typed | typed | typed | typed | typed | typed | typed |
| Typed `INVALID_ARGUMENT`, `DEADLINE_EXCEEDED`, `UNAVAILABLE`, `UNIMPLEMENTED` | typed | typed | typed | typed | typed | typed | [by status code](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/TransportContractTests.cs) |
| Missing-capability error carrying the capability | typed | typed | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ModelParseTests.cs) |
| Stale-service (version mismatch) error | typed | typed | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/ConnectionOpenTests.cs) |
| Private child service lifecycle | typed | typed | typed | typed | typed | typed | [typed](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/PrivateConnectionTests.cs) |
| Streaming / observe a run | — (no streaming RPC exists) | — | — | — | — | — | — |

Error typing: every client distinguishes the statuses the Python client's `errors.py`
distinguishes (`NOT_FOUND` by subject, `INVALID_ARGUMENT`/`FAILED_PRECONDITION`/`OUT_OF_RANGE`,
`DEADLINE_EXCEEDED`/`CANCELLED`, `UNAVAILABLE`, `UNIMPLEMENTED`, `UNAUTHENTICATED`) and
carries structured details (diagnostics, symbol suggestions, capability names). The .NET client
gives `NOT_FOUND` by subject, `UNAUTHENTICATED` and a missing capability, whether the advertised list
or the service's own `UNIMPLEMENTED` shows it, exceptions of their own;
any other status is a `ServiceException`, or a `TransportException` for a deadline or a network
failure, both `CallException`s carrying its `StatusCode`, rather than an exception type per status.

Element ids on a rendering: every client reads `elementId` on a `RenderView` node, port and
edge from a service, and gets none from the in-process WebAssembly engine, which links no
converter to read ids from; see the
[wire contract](wire-contract.md#renderview). A client built on both treats the field as
optional rather than expecting the engine to match the service there.

## Open gaps

| Gap | Where | Estimate |
| --- | --- | --- |
| In-process engine without a service | MATLAB | large; needs a wasm host |
| Typed `EditElements` transaction (`element_edits`) | Node, Java, Rust, Julia, MATLAB, .NET | small each; a collector of changes over one unary call |

The Node client follows capabilities announced by the backend. Its WebAssembly engine
does not expose held-instance fetch, result-view queries, user-library diagnostics, or
external engines. The Go-only interactive `OpenSession` is not exposed over an RPC or
by the WebAssembly engine.

The Node WASM client terminates the worker if a dispatched call is cancelled or times out;
queued and later calls fail and callers must reconnect. Inline WASM calls cannot be
cancelled or time out while they run. JavaScript can only process the deadline once
the call returns control.

## User-library diagnostics (Python, Node, Julia, .NET)

The Python client can start a private service with `Connection(user_library_path=...)` or
`connect(user_library_path=...)`; the path is passed only to that child as
`--user-library-path` and is part of private-service reuse identity. Passing the path while
connecting to an existing service is rejected because the client cannot read a server-local
path. For an existing service, `Connection.diagnostics(user_library=True,
strict_conformance=...)` requests the configured library diagnostics; capability and
configured status are checked through `GetServerInfo`. The Python tests cover the child
argument and the diagnostics RPC shape in `client/python/tests/test_connection.py` and
`client/python/tests/test_refresh_diagnostics.py`.

Node accepts `connect({ userLibraryPath })` for private services and reads the configured
library of a private or remote service with `connection.userLibraryDiagnostics()`.
`client/node/test/user-library.test.ts` covers the child argument and diagnostics RPC shape.

Julia accepts the same private-service setting in `private(user_library_path=...)` and
`connect(user_library_path=...)`. Use `diagnostics(conn; user_library=true, strict_conformance=...)`
to read the configured library's diagnostics. The Julia API is exercised in
[`client/julia/OpenSysML/test/parity.jl`](https://github.com/Open-MBEE/OpenSysML/blob/develop/client/julia/OpenSysML/test/parity.jl).

The .NET client does the same with `ConnectionOptions.UserLibraryPath`, or
`OPENSYSML_USER_LIBRARY_PATH` when that is unset, which only a private service takes; that child is also given a bearer token of its own, and a call
without that token is refused as `Unauthenticated`. `Connection.GetUserLibraryDiagnosticsAsync(options,
strictConformance)` asks for the diagnostics and `ServerInfo.UserLibraryConfigured` reports the
configured status. `client/dotnet/test/OpenMBEE.OpenSysML.Tests/UserLibraryTests.cs` covers the
child argument, reuse identity and request shape.

## Proving tests

Each linked cell above points at one of these files; the test names are the ones to search for.

- `py-conv`: [`client/python/tests/test_conversion.py`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_conversion.py)
- `py-query`: [`client/python/tests/test_query.py`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_query.py)
- `py-doc`: [`client/python/tests/test_document.py`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_document.py)
- `py-import`: [`client/python/tests/test_import_compare.py`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_import_compare.py)
- `node-conv`: [`client/node/test/convert.test.ts`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/convert.test.ts)
- `node-query`: [`client/node/test/query.test.ts`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/query.test.ts)
- `node-doc`: [`client/node/test/document.test.ts`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/document.test.ts)
- `node-import`: [`client/node/test/importCompare.test.ts`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/importCompare.test.ts)
- `node-err`: [`client/node/test/errors.test.ts`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/errors.test.ts)
- `py-parse`: [`client/python/tests/test_parse_sources.py`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/python/tests/test_parse_sources.py) (`base_model_hash` and `Model.affected`)
- `node-conv-options`: [`client/node/test/convert-options.test.ts`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/convert-options.test.ts) (`compact`, `omitDerived`, `keepDerived`, `includeCheckDiagnostics`)
- `node-sources`: [`client/node/test/sources.test.ts`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/node/test/sources.test.ts) (`baseModelHash` and `model.affected`)
- `java-compact`: [`client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) (`compactApiJsonTrimsDerivedPropertiesAndKeepsTheNamedOnes`, `checkDiagnosticsReportTheSemanticCheckBesideTheConversion`, `aBaseModelNamesTheDocumentsAnEditReaches`) and [`client/java/opensysml-client/src/test/java/org/openmbee/opensysml/PublicTypesTest.java`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/PublicTypesTest.java) (capability refusals)
- `rust-compact`: [`client/rust/opensysml/tests/compact_affected.rs`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/compact_affected.rs)
- `go-options`: [`client/opensysml/parity_options_test.go`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_test.go) (`WithIDForm`, `WithLibraryStubs`, `WithInheritedMembers`, `WithDocuments`, `WithCompact`, `WithOmitDerived`, `WithCheckDiagnostics`, `WithBaseModel`, `ImportAs`), with the capability each is refused without in [`client/opensysml/parity_options_internal_test.go`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/parity_options_internal_test.go) and [`client/opensysml/capability_gates_internal_test.go`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/capability_gates_internal_test.go)
- `go-engines`: [`client/opensysml/engines_test.go`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/engines_test.go) (`EngineInfo.Kind`, `Protocol`, `Source`, `Command`, `Version`, `Served` for a built-in engine, a manifest tool and a manifest engine)
- `go-surface`: [`client/opensysml/surface_test.go`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/surface_test.go) (`Query.OrderBy`, `QueryOSLC`, `WithCompartments`, `WithShow`, `WithDepth`, `WithFullPorts`) and [`client/opensysml/render_view_form_test.go`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/render_view_form_test.go) (`WithDocumentForm`)
- `go-sweep`: [`client/opensysml/sweep_test.go`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/opensysml/sweep_test.go) (`Sweep` over both transports: stepped and sampled tables, a failed run as its row, verdicts, evaluations and refusals) and `sweep_internal_test.go` (every `Sweep*` option on the request, every response field decoded, the `verification` and `engines` preflight); `make conformance-pkg` runs the shared `RunSweep` scenarios through `Sweep`
- `java-conv`: [`client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) (`apiJsonNamesLibraryReferencesSeparatelyAndOptsIntoLegacyStubs`, `convertSpellsDerivedIdsInTheFormAskedFor`) and [`client/java/opensysml-client/src/test/java/org/openmbee/opensysml/EditorTest.java`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/EditorTest.java)
- `java-view`: [`client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) (`renderViewFoldsMembersIntoCompartmentRowsOnRequest`)
- `java-import`: [`client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/java/opensysml-client/src/test/java/org/openmbee/opensysml/ApiIntegrationTest.java) (`importDataNamesWhatEachRowIsMadeIntoAndRefusesAnUnknownForm`)
- `rust-conv`: [`client/rust/opensysml/tests/surface.rs`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) (`api_json_names_library_references_separately_and_opts_into_legacy_stubs`, `a_model_of_several_documents_converts_only_the_named_ones`) and [`client/rust/opensysml/src/conversion.rs`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/src/conversion.rs) unit tests
- `rust-view`: [`client/rust/opensysml/tests/surface.rs`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) (render view tests)
- `rust-import`: [`client/rust/opensysml/tests/surface.rs`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/rust/opensysml/tests/surface.rs) (`import_data_sets_the_values_and_answers_the_edited_model`)
- `julia-conv`: [`client/julia/OpenSysML/test/extended_client.jl`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) (offline request-shape and error-mapping testsets)
- `julia-live`: [`client/julia/OpenSysML/test/extended_client.jl`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/julia/OpenSysML/test/extended_client.jl) (live section against `sysml-grpc`)
- `matlab-conv`: [`client/matlab/tests/test_surface_live.m`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m) and `test_surface_offline.m`
- `matlab-live`: [`client/matlab/tests/test_surface_live.m`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_surface_live.m)
- `matlab-err`: [`client/matlab/tests/test_errors_capabilities.m`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/matlab/tests/test_errors_capabilities.m)
- `dotnet`: [`client/dotnet/test/OpenMBEE.OpenSysML.Tests/`](https://github.com/Open-MBEE/OpenSysML/blob/main/client/dotnet/test/OpenMBEE.OpenSysML.Tests/) (`ModelConversionTests`, `ModelQueryDocsTests`, `ModelParseTests`, `ModelAnalysisTests` and `ModelGraphDataTests` send each option over every wire to a fake service; `BearerTokenTests`, `NetworkFailureTests`, `ConnectTransportTests`, `TransportContractTests`, `ConnectionOpenTests` and `PrivateConnectionTests` cover the cross-cutting rows)
