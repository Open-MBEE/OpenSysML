module OpenSysML

using Base64
using HTTP
using JSON
using SHA

export Connection, Model, Diagnostic, DiagnosticEdit, DiagnosticFix, DiagnosticSpan, Instance, InstanceRef, Quantity,
       EnumLiteral, Unset, Infinity, FunctionRef, Metaobject, Undetermined,
       CoordinateFrame, CoordinateTransformation, MeasurementScale, FramePlacement,
       FrameStep, FrameRotation, AffineTransformation3d, FramePose,
       Unit, UnitFactor, MeasurementRef, ArrayValue, VectorValue, VectorQuantity,
       TensorQuantity, in_unit, to_unit, same_value, value_capabilities,
       OpenSysMLError, ConnectError, ServiceError, TransportError, DiagnosticError,
       ExecutionError, EditError, EditResultError, EditTargetError, InvalidEditError,
       NoEditsError, OverlappingEditsError, RenameReferencedError, OwnerNotFoundError,
       OwnerNotNamespaceError, IllegalMemberKindError, MemberNameTakenError,
       DeleteReferencedError, OwnerInsideTargetError, MoveReferencedError,
       ReferencedElsewhereError, EditFailureError, Referrer,
       ExecutionFailure, WrongKindError, ModelError,
       ServiceCallError, ModelNotFoundError, ModelFileNotFoundError, ObjectNotFoundError, StaleInstanceError, InvalidRequestError,
       AuthenticationError, ServiceTimeoutError, UnsupportedOperationError, ServiceUnavailableError,
       ConversionError, MigrationError, MissingCapabilityError, StaleServiceError, SymbolNotFoundError,
       ChecksumMismatchError, UnpinnedReleaseError,
       QueryError, DocumentQueryError, UnsupportedValueError, FeatureValueError,
       TypeMismatchError, InstanceTypeError, IncommensurableUnitsError,
       QueryElement, QueryResult, query_oslc, query_result_view, ServiceDetail, build_query, as_dict,
       EvaluationResult,
       InstanceReach, InstancePath, InstanceRoot, InstancePathStep, InstancePaths,
       get_instance, instance_paths, reached_by, population_generation, feature_order_dependence,
       ElementIdentity, ElementProperty, ElementProperties, ExcludedDocument, element_properties,
       property_elements, property_value, is_answered,
       OperationResult, invoke_operation,
       TypeFacts, Multiplicity, Specialization, AttributeFacts, SymbolFacts, SymbolInfo,
       SymbolMember, SymbolFeatureValue, SymbolAnnotation, RenderedDocument, RenderFrame, RenderHeaderField,
       Bound, Standing, EngineInfo, VerificationVerdict, WitnessAssignment, VerdictNote, Verdict,
       Validation, CalcResult, CaseEvaluation, AnalysisResult, ToolDryRun, ToolDryRunFile,
       ToolDryRunInput, ToolDryRunOutput, refresh_diagnostics, SweepRow, SweepTable,
       holds, valid, violated, undecided, selected, failures, is_collection, is_optional, facts, children,
       attributes, attribute_facts, parts, get_attr, get_symbol, find, list_engines,
       ServerInfo, mismatch_reason, upgrade_remedy, require_capability,
       connect, connect_wasm, external, private, TOKEN_ENV, call, server_info, has_capability,
       parse_file, parse_source, parse_sources, diagnostics, symbol,
       SourceDocument, errors,
       evaluate, instantiate, execute_action, execute_state, query, roots, root,
       documents, affected, isok, raise_for_errors, get_feature, features,
       verify_constraint, verify_requirement, verify_satisfaction, satisfied,
       validate_instance, calc, run_analysis, run_sweep, explore_analysis,
       explore_action, explore_state, Outcome, Exploration, Coverage, CoverageEntry, failed,
       raise_for_error, raise_for_incomplete, Conversion, LibraryReference,
       ID_FORM_QUALIFIED, ID_FORM_UUID,
       convert_file, convert_source, convert_model, to_sysml, to_turtle,
       to_api_json, save, format_of_path,
       Migration, MigrationReport, MigrationEntry, migrate_file, migrate_source, by_verdict,
       is_v1, path_is_v1, MIGRATED_NOT_CONVERTED, MIGRATION_NOTICE, V1_FORMATS,
       VERDICT_MAPPED, VERDICT_APPROXIMATED, VERDICT_UNMAPPED, VERDICT_SKIPPED,
       ElementRef, ObjectRef, DocumentVerdict, DocumentState, DocumentEvent,
       DocumentRow, DocumentQueryResult, build_document_bindings,
       run_document_query, render_document, RenderedView, RenderNode, RenderPort, RenderEdge,
       RenderGeometry, RenderCanvas, RenderStyle, RenderPoint, RenderRow, RenderNote, RenderSpan,
       render_view, Graphs, export_graphs, RunDistribution, RunsResult, run_runs, completed,
       distribution, SelfCheckFinding, SelfCheckResult, self_check, Recording, record_run,
       DataImport, ImportedValue, ImportedFile,
       ImportResult, import_data, DiagramEdit, DiagramImportResult, import_diagram, ComparedDistribution, StatisticDifference, CaseStatistic,
       CaseStatistics, ObservableComparison, ConfigurationComparison, Comparison,
       compare_results, CheckResult, CheckSearch, CheckViolation,
       CheckDivergence, CheckDivergentValue, CheckFinal, CheckWitness, check_action,
       check_state_machine, holds, Editor, Body, operations, applied, AppliedEdit,
       EditedDocument, EditResult, edit, apply, apply_edits,
       ActionOutputs, StateRun,
       decode_value, encode_value, resolve_binary, ensure_binary, download_binary,
       TypedObject, from_instance, unchecked, as_bool, as_int, as_float, as_complex,
       as_str, as_quantity, as_enum_literal, as_object, as_typed, feature_value,
       optional_feature_value, list_feature_value, generate_source, generate_main

include("document_types.jl")
include("errors.jl")
include("binary.jl")
include("values.jl")
include("capabilities.jl")
include("connection.jl")
include("wasm.jl")
include("model.jl")
include("typed.jl")
include("query.jl")
include("element_properties.jl")
include("element_operations.jl")
include("typefacts.jl")
include("symbol.jl")
include("generate.jl")
include("engines.jl")
include("verdict.jl")
include("verification.jl")
include("document.jl")
include("coverage.jl")
include("check.jl")
include("conversion.jl")
include("migration.jl")
include("authoring.jl")
include("runs.jl")
include("importcompare.jl")
include("exploration.jl")

for operation in (
    :set_value, :rename, :add_member, :add_objective, :add_verify, :add_metadata,
    :add_metadata_prefix, :add_documentation, :add_comment, :add_note, :add_satisfy,
    :add_requirement_constraint, :add_transition, :add_entry_transition, :add_first,
    :add_then, :add_accept, :add_send, :add_assign, :add_if, :add_while, :add_loop,
    :add_for, :add_terminate, :add_guarded_then, :add_else, :add_import,
    :add_require_constraint, :add_assume_constraint, :add_connection, :add_allocation,
    :add_flow, :add_succession, :delete, :move, :add_package, :add_part_def, :add_part,
    :add_attribute_def, :add_attribute, :add_item_def, :add_item, :add_port_def,
    :add_port, :add_class, :add_struct, :add_datatype, :add_classifier, :add_feature,
    :add_assoc, :add_behavior, :add_function, :add_predicate, :add_interaction,
    :add_metaclass, :add_calc_def, :add_calc, :add_parameter, :add_return,
    :add_action_def, :add_action, :add_perform_action, :add_perform, :add_exhibit_state,
    :add_exhibit, :add_state_action, :add_state_def, :add_state, :add_constraint_def,
    :add_constraint, :add_assert_constraint, :add_assert, :add_requirement_def,
    :add_requirement,
)
    @eval export $operation
end

for capability in (
    :CAPABILITY_TYPE_FACTS, :CAPABILITY_CONVERT, :CAPABILITY_MIGRATE, :CAPABILITY_VERIFICATION,
    :CAPABILITY_MIGRATE_PROJECT_ID,
    :CAPABILITY_VERIFICATION_QUESTIONS, :CAPABILITY_VERIFICATION_ARGUMENTS, :CAPABILITY_VERDICT_NOTES, :CAPABILITY_QUERY, :CAPABILITY_QUERY_ORDER_BY, :CAPABILITY_OSLC_QUERY,
    :CAPABILITY_DOCUMENT_QUERY, :CAPABILITY_INLINE_DOCUMENT_QUERY, :CAPABILITY_ELEMENT_PROPERTIES,
    :CAPABILITY_QUERY_RESULT_VIEW, :CAPABILITY_SYMBOL_MEMBERS, :CAPABILITY_SYMBOL_ANNOTATING_METADATA,
    :CAPABILITY_SYMBOL_MEMBER_DIRECTION, :CAPABILITY_SYMBOL_WRITTEN_FACTS, :CAPABILITY_SYMBOL_DERIVED_READS,
    :CAPABILITY_INSTANCE_PATHS, :CAPABILITY_INSTANCE_FETCH, :CAPABILITY_GRAPH_CUTOFF_WARNINGS,
    :CAPABILITY_ORDER_DEPENDENCE, :CAPABILITY_ENGINES_EXTERNAL, :CAPABILITY_USER_LIBRARY,
    :CAPABILITY_ELEMENT_PROPERTIES_IMPLIED, :CAPABILITY_ELEMENT_OPERATIONS, :CAPABILITY_UNIT_SYSTEM,
    :CAPABILITY_RENDER_DOCUMENT, :CAPABILITY_RENDER_DOCUMENT_HTML,
    :CAPABILITY_RENDER_DOCUMENT_ASCIIDOC, :CAPABILITY_RENDER_VIEW, :CAPABILITY_RENDER_VIEW_FORM, :CAPABILITY_RENDER_NODE_SHAPE, :CAPABILITY_RENDER_VIEW_ROLES,
    :CAPABILITY_EXPORT_GRAPHS, :CAPABILITY_RUNS, :CAPABILITY_SELF_CHECK, :CAPABILITY_RECORD_RUN,
    :CAPABILITY_IMPORT_DATA, :CAPABILITY_IMPORT_DIAGRAM, :CAPABILITY_IMPORT_DIAGRAM_STRUCTURE, :CAPABILITY_COMPARE_RESULTS,
    :CAPABILITY_CHECK, :CAPABILITY_ENUM_VALUES,
    :CAPABILITY_EVALUATE_SUBJECT, :CAPABILITY_SYMBOL_ATTRIBUTES, :CAPABILITY_SYMBOL_NAME_RESOLUTION, :CAPABILITY_SYMBOL_LOOKUP_KIND,
    :CAPABILITY_UNSET_VALUE,
    :CAPABILITY_FEATURE_VALUES, :CAPABILITY_APPLY_EDITS, :CAPABILITY_AUTHORING,
    :CAPABILITY_CONNECTION_AUTHORING, :CAPABILITY_SATISFY_AUTHORING,
    :CAPABILITY_REQUIREMENT_CONSTRAINT_AUTHORING, :CAPABILITY_TRANSITION_AUTHORING,
    :CAPABILITY_VERIFICATION_OBJECTIVE_AUTHORING, :CAPABILITY_METADATA_AUTHORING,
    :CAPABILITY_METADATA_PREFIX_AUTHORING, :CAPABILITY_SEQUENCE_AUTHORING,
    :CAPABILITY_ACTION_BODY_STATEMENT_AUTHORING, :CAPABILITY_IMPORT_AUTHORING,
    :CAPABILITY_DOCUMENTATION_AUTHORING, :CAPABILITY_COMMENT_AUTHORING,
    :CAPABILITY_MEMBER_MODIFIERS, :CAPABILITY_IMPLICIT_PARAMETERS,
    :CAPABILITY_CONSTRAINT_BODY_AUTHORING, :CAPABILITY_STATE_ACTION_AUTHORING,
    :CAPABILITY_EDIT_DOCUMENTS, :CAPABILITY_PARSE_SOURCES, :CAPABILITY_INLINE_LANGUAGE,
    :CAPABILITY_PARSE_GRAPH_FORMATS,
    :CAPABILITY_STRICT_CONFORMANCE, :CAPABILITY_COMPLEX_VALUES, :CAPABILITY_STRUCTURED_VALUES,
    :CAPABILITY_MEASUREMENT_REFS, :CAPABILITY_FUNCTION_VALUES, :CAPABILITY_SET_VALUES,
    :CAPABILITY_TENSOR_VALUES, :CAPABILITY_METAOBJECT_VALUES,
    :CAPABILITY_VERIFICATION_VERDICTS, :CAPABILITY_INFINITY_VALUE,
    :CAPABILITY_DIAGNOSTIC_CODES, :CAPABILITY_SCHEDULE, :CAPABILITY_CASE_EVALUATIONS,
    :CAPABILITY_SCHEDULE_EXPLORE, :CAPABILITY_PERFORMER, :CAPABILITY_STATE_TRACE, :CAPABILITY_ACTION_TRACE,
    :CAPABILITY_FINAL_TIME,
    :CAPABILITY_ENGINES, :CAPABILITY_UNDETERMINED_VALUE, :CAPABILITY_COORDINATE_FRAME_VALUES,
    :CAPABILITY_BIG_INT_VALUES,
    :CAPABILITY_RATIONAL_VALUES, :CAPABILITY_CONVERT_DOCUMENTS, :CAPABILITY_CONVERT_COMPACT,
    :CAPABILITY_CONVERT_LIBRARY_REFERENCES, :CAPABILITY_CONVERT_LIBRARY_STUBS,
    :CAPABILITY_CONVERT_INHERITED_MEMBERS,
    :CAPABILITY_CONVERT_CHECK_DIAGNOSTICS, :CAPABILITY_CONVERT_PROJECTION,
    :CAPABILITY_PARSE_SOURCES_AFFECTED, :CAPABILITY_PARSE_SOURCES_KEEP, :CAPABILITY_RENDER_DOCUMENT_FILE_NAME
)
    @eval export $capability
end

end
