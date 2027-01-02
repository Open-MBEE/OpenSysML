package grpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"math"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	engineset "github.com/Open-MBEE/OpenSysML/internal/exec/engines"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast/astcodec"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// msgModelNotFound formats the not-found status for an unknown model hash.
const msgModelNotFound = "model not found: %s"

// CapabilityTypeFacts names the capability of populating SymbolInfo.type_info,
// .multiplicity and .specializations, which typed code generation requires.
const CapabilityTypeFacts = "type_facts"

// CapabilityConvert names the capability of the Convert RPC, which writes a
// model back out as SysML notation or RDF Turtle. The RDF direction is
// experimental, which the response says per conversion.
const CapabilityConvert = "convert"

// CapabilityMigrate names the capability of the Migrate RPC, which migrates a
// SysML v1 model to v2 and accounts for every element — mapped, approximated,
// unmapped or skipped — in its report. Migration is experimental, which the
// response says.
const CapabilityMigrate = "migrate"

// CapabilityMigrateProjectID names MigrateRequest.project_id, which binds the migrated
// model to a repository project and writes each v1 xmi:id as its declaration's identity;
// a service without it ignores the field.
const CapabilityMigrateProjectID = "migrate_project_id"

// CapabilityVerification names the capability of the verification RPCs, which
// answer the questions the REPL's %constraint, %requirement, %satisfy and %calc
// answer.
const CapabilityVerification = "verification"

// CapabilityRuns names the RunRuns RPC, which runs an action or a Monte Carlo
// case repeatedly and tables what the runs observed.
const CapabilityRuns = "runs"

// CapabilitySelfCheck names the SelfCheck RPC, which applies the reflective
// SysMLValidation constraints to every element of a model.
const CapabilitySelfCheck = "self_check"

// CapabilityRecordRun names the RecordRun RPC, which records runs of an
// analysis case into the model as AnalysisRecords declarations.
const CapabilityRecordRun = "record_run"

// CapabilityVerificationQuestions names the `question` field of the
// verification requests — the solver questions "holds" and "satisfiable" —
// and the `question`, `status` and `witness` fields of every Verdict.
const CapabilityVerificationQuestions = "verification_questions"

// CapabilityVerdictNotes names the `notes` field of every Verdict: the
// assumptions and omissions behind a solver's answer, as the REPL prints them.
const CapabilityVerdictNotes = "verdict_notes"

// CapabilityVerificationArguments names the `arguments` and `named_arguments`
// fields of VerifyConstraintRequest and VerifyRequirementRequest, which bind the
// checked element's `in` parameters as RunAnalysisRequest binds a case's.
const CapabilityVerificationArguments = "verification_arguments"

// CapabilityQuery names the capability of the Query RPC, which evaluates a
// SysML v2 API & Services Query over a parsed model.
const CapabilityQuery = "query"

// CapabilityQueryOrderBy names the capability of Query's order_by field, which
// sorts the matched elements; a service without it would ignore the field.
const CapabilityQueryOrderBy = "query_order_by"

// CapabilityDocumentQuery names the capability of the RunDocumentQuery RPC,
// which runs a named document query and answers with typed rows.
const CapabilityDocumentQuery = "document_query"

// CapabilityInlineDocumentQuery names RunDocumentQueryRequest.inline_query: a
// query expression run in place of a named query, planned by the same compiler.
const CapabilityInlineDocumentQuery = "inline_document_query"

// CapabilityRenderDocument names the capability of the RenderDocument RPC,
// which renders a named document to Markdown.
const CapabilityRenderDocument = "render_document"

// CapabilityRenderDocumentHTML names the capability of RenderDocumentRequest's
// form field, which asks RenderDocument for HTML instead of Markdown.
const CapabilityRenderDocumentHTML = "render_document_html"

// CapabilityRenderDocumentAsciiDoc names the capability of RenderDocumentRequest's
// form field taking "asciidoc", answered in RenderDocumentResponse.asciidoc.
const CapabilityRenderDocumentAsciiDoc = "render_document_asciidoc"

// CapabilityRenderView names the capability of the RenderView RPC, which
// renders a declared or targeted pseudo-view as machine-readable diagram data.
const CapabilityRenderView = "render_view"

// CapabilityRenderViewForm names the capability of RenderViewRequest's form
// field and writer options, answered in RenderViewResponse.text.
const CapabilityRenderViewForm = "render_view_form"

// CapabilityExportGraphs names the capability of the ExportGraphs RPC, which
// exports the lowered graph of an action or state machine as `graphs:1` JSON.
const CapabilityExportGraphs = "export_graphs"

// CapabilityImportData names the ImportData RPC, which sets the feature values
// a CSV, TSV, JSON or JSON Lines file assigns, one row per element.
const CapabilityImportData = "import_data"

// CapabilityImportDiagram names the ImportDiagram RPC, which imports an edited
// draw.io file of a view as DiagramLayout annotations and renames.
const CapabilityImportDiagram = "import_diagram"

// CapabilityImportDiagramStructure names the capability of honouring ImportDiagramRequest.structure:
// the file authoring the model, its drawn shapes and lines declared and its deleted cells' elements deleted.
const CapabilityImportDiagramStructure = "import_diagram_structure"

// CapabilityGraphCutoffWarnings names the capability of reporting an instance graph
// cut short as `graph-*` warnings; without it an InstantiateResponse says nothing of it.
const CapabilityGraphCutoffWarnings = "graph_cutoff_warnings"

// CapabilityInstancePaths names the InstancePaths RPC, which lists every
// root-relative path reaching an object, and the `reached_by` of an Instance
// in an instantiated graph, which says how the traversal reached it.
const CapabilityInstancePaths = "instance_paths"

// CapabilityInstanceFetch names the GetInstance RPC, which answers the graph
// of an object the service already holds, by id or by path.
const CapabilityInstanceFetch = "instance_fetch"

// CapabilityCompareResults names the CompareResults RPC, which runs the
// configurations a tool's results sidecar indexes and tables the tool's
// distributions of their observables beside the runs'.
const CapabilityCompareResults = "compare_results"

// CapabilityCheck names the CheckBehavior RPC, which searches every schedule of
// a behavior for violated properties, deadlocks, failures and divergent values.
const CapabilityCheck = "check"

// CapabilityOSLCQuery names the capability of evaluating OSLC Query text.
const CapabilityOSLCQuery = "oslc_query"

// CapabilityEnumValues names the capability of carrying an enumeration literal
// as Value.enum_literal, rather than reporting it as an unsupported null.
const CapabilityEnumValues = "enum_values"

// CapabilityEvaluateSubject names the capability of evaluating an expression
// against an instantiated subject.
const CapabilityEvaluateSubject = "evaluate_subject"

// CapabilitySymbolAttributes names the capability of populating
// SymbolInfo.attributes, rather than always reporting none.
const CapabilitySymbolAttributes = "symbol_attributes"

// CapabilitySymbolMembers names the capability of populating
// SymbolInfo.members, the element's members own and inherited with their
// provenance, and of honouring GetSymbolRequest.include_library_members.
const CapabilitySymbolMembers = "symbol_members"

// CapabilitySymbolNameResolution names the capability of honouring GetSymbolRequest.resolve_name;
// without it symbol_id is read as an id the service reported, as a service predating the field reads it.
const CapabilitySymbolNameResolution = "symbol_name_resolution"

// CapabilitySymbolAnnotatingMetadata names the capability of populating
// SymbolInfo.annotating_metadata_ids, the metadata usages annotating the element.
const CapabilitySymbolAnnotatingMetadata = "symbol_annotating_metadata"

// CapabilitySymbolLookupKind names the capability of honouring the lookup of GetSymbolRequest and
// GetElementPropertiesRequest: a qualified name read only as a name, an element id only as an id.
const CapabilitySymbolLookupKind = "symbol_lookup_kind"

// CapabilitySymbolMemberDirection names the capability of honouring
// GetSymbolRequest.member_of, reporting a feature's direction relative to that type.
const CapabilitySymbolMemberDirection = "symbol_member_direction"

// CapabilitySymbolWrittenFacts names the capability of reporting what a declaration writes of itself on
// SymbolInfo: short name, owner, metaclass, the feature flags, the value part and the owned annotations.
const CapabilitySymbolWrittenFacts = "symbol_written_facts"

// CapabilitySymbolDerivedReads names the capability of honouring GetSymbolRequest.properties and
// all_supertypes: derived reads answered on SymbolInfo only when the request names them.
const CapabilitySymbolDerivedReads = "symbol_derived_reads"

// CapabilityUnsetValue names the capability of reporting a valueless feature of
// a value type as Value.unset, rather than as the empty object it materializes.
const CapabilityUnsetValue = "unset_value"

// CapabilityApplyEdits names the capability of the ApplyEdits RPC, which edits
// a parsed model's own source, preserving everything the edit did not touch.
const CapabilityApplyEdits = "apply_edits"

// CapabilityAuthoring gates source-authoring ApplyEdits operations; dedicated
// capabilities further gate specialized authoring operations.
const CapabilityAuthoring = "authoring"

// CapabilityConnectionAuthoring names the ApplyEdits add_connection operation.
const CapabilityConnectionAuthoring = "connection_authoring"

// CapabilitySatisfyAuthoring names the ApplyEdits add_satisfy operation.
const CapabilitySatisfyAuthoring = "satisfy_authoring"

// CapabilityRequirementConstraintAuthoring names the ApplyEdits
// add_requirement_constraint operation.
const CapabilityRequirementConstraintAuthoring = "requirement_constraint_authoring"

// CapabilityMemberModifiers names the additional AddMember modifiers and kinds.
const CapabilityMemberModifiers = "member_modifiers"

// CapabilityTransitionAuthoring names the ApplyEdits add_transition operation.
const CapabilityTransitionAuthoring = "transition_authoring"

// CapabilityVerificationObjectiveAuthoring names verification-case objective authoring.
const CapabilityVerificationObjectiveAuthoring = "verification_objective_authoring"

// CapabilityMetadataAuthoring names metadata usages and metadata prefixes.
const CapabilityMetadataAuthoring = "metadata_authoring"

// CapabilityMetadataPrefixAuthoring names edits that add metadata to an existing declaration.
const CapabilityMetadataPrefixAuthoring = "metadata_prefix_authoring"

// CapabilityImplicitParameters names the ApplyEdits add_member operation with
// no kind: an implicit directed usage (`in x : T;`).
const CapabilityImplicitParameters = "implicit_parameters"

// CapabilitySequenceAuthoring names the ApplyEdits add_sequence operation.
const CapabilitySequenceAuthoring = "sequence_authoring"

// CapabilityActionBodyStatementAuthoring names the extended action-body items
// and source-end multiplicities carried by add_sequence.
const CapabilityActionBodyStatementAuthoring = "action_body_statement_authoring"

// CapabilityConstraintBodyAuthoring names constraint body expressions and asserted constraints.
const CapabilityConstraintBodyAuthoring = "constraint_body_authoring"

// CapabilityStateActionAuthoring names state behavior member kinds.
const CapabilityStateActionAuthoring = "state_action_authoring"

// CapabilityImportAuthoring names the ApplyEdits add_import operation.
const CapabilityImportAuthoring = "import_authoring"

// CapabilityDocumentationAuthoring names the ApplyEdits add_documentation
// operation and the AddMember doc field.
const CapabilityDocumentationAuthoring = "documentation_authoring"

// CapabilityCommentAuthoring names the ApplyEdits add_comment and add_note
// operations.
const CapabilityCommentAuthoring = "comment_authoring"

// CapabilityEditDocuments names the capability of editing a model of several
// documents as one batch, for a request accepting documents, and of answering
// each edited document by name in ApplyEditsResponse.documents.
const CapabilityEditDocuments = "edit_documents"

// CapabilityInlineLanguage names explicit language selection for inline content.
const CapabilityInlineLanguage = "inline_language"

// CapabilityStrictConformance names ParseFileRequest.strict_conformance, which
// asks whether the source is conforming SysML v2.
const CapabilityStrictConformance = "strict_conformance"

// CapabilityFeatureValues names the capability of populating
// Instance.feature_values, which replaced the pre-0.1.0 Instance.slots.
const CapabilityFeatureValues = "feature_values"

// CapabilityParseGraphFormats names reading a model in a graph format through ParseFile and
// ParseSources: inline content whose language is api-json or ttl, and a .ttl or .turtle path.
const CapabilityParseGraphFormats = "parse_graph_formats"

// CapabilityParseSources names the ParseSources RPC, which parses several
// documents as one model so a name one declares resolves in another.
const CapabilityParseSources = "parse_sources"

// CapabilityConvertDocuments names ConvertRequest.documents, which writes only
// the named documents of a model and links the rest by id.
const CapabilityConvertDocuments = "convert_documents"

// CapabilityConvertCompact names ConvertRequest.compact, omit_derived and
// keep_derived: api-json written as the compact document, with an id table and
// handles, and optionally without the metamodel's derived properties.
const CapabilityConvertCompact = "convert_compact"

// CapabilityConvertLibraryReferences names ConvertResponse.library_references.
const CapabilityConvertLibraryReferences = "convert_library_references"

// CapabilityConvertInheritedMembers names ConvertRequest.inherited_members; a service
// without it writes the inherited member lists on every api-json element.
const CapabilityConvertInheritedMembers = "convert_inherited_members"

// CapabilityConvertLibraryStubs names ConvertRequest.include_library_stubs.
const CapabilityConvertLibraryStubs = "convert_library_stubs"

// CapabilityConvertCheckDiagnostics names ConvertRequest.include_check_diagnostics:
// the semantic check's diagnostics, with their severities, reported alongside
// the converted output.
const CapabilityConvertCheckDiagnostics = "convert_check_diagnostics"

// CapabilityConvertProjection names ConvertRequest.projection: writing only the
// api-json elements named by qualified name, metaclass or annotation type.
const CapabilityConvertProjection = "convert_projection"

// CapabilityParseSourcesAffected names ParseSourcesRequest.base_model_hash and
// ParseSourcesResponse.affected: the documents whose results may differ from
// the base model's, so a client re-reads only those after an edit.
const CapabilityParseSourcesAffected = "parse_sources_affected"

// CapabilityParseSourcesKeep names ParseSourcesRequest.keep: a parse the service
// answers without keeping the model, so it cannot evict a model the caller holds.
const CapabilityParseSourcesKeep = "parse_sources_keep"

// CapabilityRenderDocumentFileName names RenderDocumentResponse.file_name:
// the file a rendered set writes the document to, which the other
// documents' links to it name. Without it the field is empty.
const CapabilityRenderDocumentFileName = "render_document_file_name"

// CapabilityComplexValues names the capability of carrying a complex number as
// Value.complex, rather than reporting it as an unsupported null.
const CapabilityComplexValues = "complex_values"

// CapabilityStructuredValues names the capability of carrying an array, a
// vector and a vector quantity as Value.array, Value.vector and
// Value.vector_quantity, rather than reporting them as unsupported nulls.
const CapabilityStructuredValues = "structured_values"

// CapabilityMeasurementRefs names the capability of carrying a bare measurement
// reference as Value.measurement_ref, rather than reporting it as an
// unsupported null. Distinct from structured_values, which predates the arm.
const CapabilityMeasurementRefs = "measurement_refs"

// CapabilityFunctionValues names the capability of carrying a calc held as a
// value as Value.function, named by its declaration, rather than reporting it
// as an unsupported null.
const CapabilityFunctionValues = "function_values"

// CapabilitySetValues names the capability of carrying a unique, unordered
// collection as Value.set, rather than reporting it as an unsupported null.
const CapabilitySetValues = "set_values"

// CapabilityTensorValues names the capability of carrying a tensor quantity of
// any rank as Value.tensor_quantity, rather than as an unsupported null.
const CapabilityTensorValues = "tensor_values"

// CapabilityVerificationVerdicts names the capability of reporting what the body
// of a verification case answered as VerificationVerdict, and of running a
// verification case through RunAnalysis.
const CapabilityVerificationVerdicts = "verification_verdicts"

// CapabilityInfinityValue names the capability of carrying the unbounded value
// `*` as Value.infinity, rather than reporting it as an unsupported null.
const CapabilityInfinityValue = "infinity_value"

// CapabilityBigIntValues names the capability of carrying an Integer beyond
// int64 as Value.big_int_value, Quantity.big_int_magnitude and
// DocumentValue.big_int_value, rather than as an unsupported null. A service
// without it reads the arm sent to it as null, so a client must not send one.
const CapabilityBigIntValues = "big_int_values"

// CapabilityRationalValues names the capability of carrying an exact Rational
// that is no Integer as Value.rational_value, Quantity.rational_magnitude and
// DocumentValue.rational_value, rather than as an unsupported null. A service
// without it reads the arm sent to it as null, so a client must not send one.
const CapabilityRationalValues = "rational_values"

// CapabilityDiagnosticCodes names the capability of populating Diagnostic.code,
// so an empty code is a finding none was assigned rather than an older service.
const CapabilityDiagnosticCodes = "diagnostic_codes"

// CapabilitySchedule names the `schedule` field of ExecuteActionRequest,
// ExecuteStateRequest and RunAnalysisRequest, which selects the scheduling
// policy a run resolves its choice points under. A service without it runs
// every request under the default, so a client must not send the field to one.
const CapabilitySchedule = "schedule"

// CapabilityCaseEvaluations names the capability of reporting each application
// an analysis run made of one of the case's calcs as a function value — a trade
// study's evaluation of each alternative — and of keeping what a failed run
// computed beside its error.
const CapabilityCaseEvaluations = "case_evaluations"

// CapabilityScheduleExplore names the capability of answering a request under
// `explore[:runs=<n>,depth=<d>]` with `outcomes` and an `exploration` status.
const CapabilityScheduleExplore = "schedule_explore"

// CapabilityFinalTime names the capability of populating final_time on
// ExecuteActionResponse and ExecuteStateResponse, the run's simulation clock
// when it ended. Without it the field is 0 whatever the run waited on.
const CapabilityFinalTime = "final_time"

// CapabilityOrderDependence names the capability of reporting what a run's
// values stand only up to: `order_dependent` on FeatureValue,
// ExecuteActionResponse and ExecuteStateResponse, and `order_dependent` and
// `independent` on a choice-point Diagnostic. Without it the fields are empty
// and a value prints as fixed whatever order the run took.
const CapabilityOrderDependence = "order_dependence"

// CapabilityPerformer names the `performer_symbol_id` field of ExecuteActionRequest and
// ExecuteStateRequest; a service without it runs outside any object, so clients must not send it.
const CapabilityPerformer = "performer"

// CapabilityStateTrace names the ExecuteState trace request field.
const CapabilityStateTrace = "state_trace"

// CapabilityActionTrace names the ExecuteAction trace request field.
const CapabilityActionTrace = "action_trace"

// CapabilityMetaobjectValues names the capability of carrying an element
// reflected on as an instance of its metaclass (`x meta T`, the last element of
// `x.metadata`) as Value.metaobject, rather than as an unsupported null.
const CapabilityMetaobjectValues = "metaobject_values"

// CapabilityUndeterminedValue names the capability of carrying a result the model
// leaves open as Value.undetermined rather than as an unsupported null.
const CapabilityUndeterminedValue = "undetermined_value"

// CapabilityCoordinateFrameValues names the capability of carrying a coordinate frame
// and a coordinate transformation on their own Value arms rather than as unsupported nulls.
const CapabilityCoordinateFrameValues = "coordinate_frame_values"

// CapabilityRenderNodeShape names the capability of carrying a node's notation
// shape on RenderNode, so a canvas draws notation without parsing a written form.
const CapabilityRenderNodeShape = "render_node_shape"

// CapabilityRenderViewRoles names the capability of RenderViewRequest's roles:
// the actors and subjects cases have alike drawn as one node on request.
const CapabilityRenderViewRoles = "render_view_roles"

// CapabilityElementProperties names the GetElementProperties RPC, which reads
// the metamodel properties of one element by their specification names.
const CapabilityElementProperties = "element_properties"

// CapabilityElementPropertiesImplied names the capability of honouring
// GetElementPropertiesRequest.include_implied: the model read with its implied relationships included.
const CapabilityElementPropertiesImplied = "element_properties_implied"

// CapabilityElementOperations names the InvokeElementOperation RPC, which evaluates an
// operation the metamodel declares on one element by its specification name.
const CapabilityElementOperations = "element_operations"

// CapabilityUnitSystem names the capability of honouring unit_system on Evaluate, EvaluateCalc,
// ExecuteAction and RunAnalysis: every computed quantity reported in the unit system the request names.
const CapabilityUnitSystem = "unit_system"

// capabilities is what this build supports, in report order. A capability is
// only ever added: renaming or dropping one breaks clients that require it.
var capabilities = []string{
	CapabilityTypeFacts, CapabilityConvert, CapabilityVerification, CapabilityQuery,
	CapabilityOSLCQuery, CapabilityEnumValues, CapabilityEvaluateSubject,
	CapabilitySymbolAttributes, CapabilityUnsetValue, CapabilityFeatureValues,
	CapabilityApplyEdits, CapabilityAuthoring, CapabilityInlineLanguage,
	CapabilityStrictConformance, CapabilityDocumentQuery, CapabilityRenderDocument,
	CapabilityParseSources, CapabilityComplexValues, CapabilityStructuredValues,
	CapabilityMeasurementRefs, CapabilityFunctionValues, CapabilitySetValues,
	CapabilityTensorValues, CapabilityVerificationVerdicts, CapabilityInfinityValue,
	CapabilityDiagnosticCodes, CapabilitySchedule, CapabilityCaseEvaluations,
	CapabilityScheduleExplore, CapabilityFinalTime, CapabilityEngines,
	CapabilityMetaobjectValues, CapabilitySymbolMembers,
	CapabilityUndeterminedValue,
	CapabilityEnginesExternal,
	CapabilityEditDocuments,
	CapabilityPerformer,
	CapabilityRenderDocumentHTML,
	CapabilityRenderDocumentAsciiDoc,
	CapabilityConnectionAuthoring,
	CapabilitySatisfyAuthoring,
	CapabilityRequirementConstraintAuthoring,
	CapabilityMemberModifiers,
	CapabilityTransitionAuthoring,
	CapabilityVerificationQuestions,
	CapabilityVerificationArguments,
	CapabilityQueryOrderBy,
	CapabilityVerificationObjectiveAuthoring,
	CapabilityRuns,
	CapabilitySelfCheck,
	CapabilityRecordRun,
	CapabilityMetadataAuthoring,
	CapabilityMetadataPrefixAuthoring,
	CapabilitySequenceAuthoring,
	CapabilityImplicitParameters,
	CapabilityConstraintBodyAuthoring,
	CapabilityStateActionAuthoring,
	CapabilityImportAuthoring,
	CapabilityDocumentationAuthoring,
	CapabilityCommentAuthoring,
	CapabilityActionBodyStatementAuthoring,
	CapabilityMigrate,
	CapabilityMigrateProjectID,
	CapabilityBigIntValues,
	CapabilityRationalValues,
	CapabilityStateTrace,
	CapabilityActionTrace,
	CapabilityRenderView,
	CapabilityExportGraphs,
	CapabilityImportData,
	CapabilityImportDiagram,
	CapabilityCompareResults,
	CapabilityInstancePaths,
	CapabilityInstanceFetch,
	CapabilityCheck,
	CapabilityConvertDocuments,
	CapabilityConvertCompact,
	CapabilityConvertLibraryReferences,
	CapabilityConvertLibraryStubs,
	CapabilityConvertInheritedMembers,
	CapabilityConvertCheckDiagnostics,
	CapabilityConvertProjection,
	CapabilityParseSourcesAffected,
	CapabilityParseSourcesKeep,
	CapabilityRenderDocumentFileName,
	CapabilityOrderDependence,
	CapabilityVerdictNotes,
	CapabilityElementProperties,
	CapabilityInlineDocumentQuery,
	CapabilitySymbolNameResolution,
	CapabilityRenderViewForm,
	CapabilitySymbolAnnotatingMetadata,
	CapabilitySymbolLookupKind,
	CapabilitySymbolMemberDirection,
	CapabilityCoordinateFrameValues,
	CapabilityQueryResultView,
	CapabilityRenderNodeShape,
	CapabilityElementPropertiesImplied,
	CapabilityElementOperations,
	CapabilityGraphCutoffWarnings,
	CapabilityUnitSystem,
	CapabilitySymbolWrittenFacts,
	CapabilitySymbolDerivedReads,
	CapabilityImportDiagramStructure,
	CapabilityRenderViewRoles,
	CapabilityParseGraphFormats,
	CapabilityUserLibrary,
}

type capabilityAvailability struct {
	available map[string]struct{}
}

func newCapabilityAvailability(withheld []string) (capabilityAvailability, error) {
	available := make(map[string]struct{}, len(capabilities))
	for _, capability := range capabilities {
		available[capability] = struct{}{}
	}
	for _, capability := range withheld {
		if _, ok := available[capability]; !ok {
			return capabilityAvailability{}, fmt.Errorf("unknown capability %q", capability)
		}
		delete(available, capability)
	}
	for _, capability := range unlinkedCapabilities {
		delete(available, capability)
	}
	return capabilityAvailability{available: available}, nil
}

// withhold drops a capability the service turns out not to supply.
func (a capabilityAvailability) withhold(capability string) { delete(a.available, capability) }

func (a capabilityAvailability) has(capability string) bool {
	_, ok := a.available[capability]
	return ok
}

func (a capabilityAvailability) names() []string {
	names := make([]string, 0, len(a.available))
	for _, capability := range capabilities {
		if a.has(capability) {
			names = append(names, capability)
		}
	}
	return names
}

// Capabilities returns the capability names this build of the service reports.
func Capabilities() []string {
	return slices.DeleteFunc(append([]string(nil), capabilities...), func(capability string) bool {
		return slices.Contains(unlinkedCapabilities, capability)
	})
}

// Service implements SysMLServiceServer
type Service struct {
	userLibrary *userLibrary
	pb.UnimplementedSysMLServiceServer
	cache *Cache
	// fileRoot confines the files a request names (ConfineFilesTo); nil reads any path.
	fileRoot *fileRoot
	// libIndexes hands each model an overlay over the one standard library index
	// the service holds: the library does not depend on the model, so no model
	// pays for loading it, and no model keeps a copy of it.
	libIndexes *libraryBase
	// prewarm is whether Prewarm builds the library ahead of the first request.
	prewarm bool
	// budgets bounds every runtime context the service creates, read once from
	// the environment at construction.
	budgets runtime.Budgets
	// jobs is how many runs of one plan go concurrently, OPENSYSML_JOBS read once at
	// construction; no request sets it.
	jobs int
	// maxHeldObjects bounds the objects one cached model holds for one principal,
	// HeldObjectsEnvVar read once at construction.
	maxHeldObjects int
	// maxHeldEvents bounds the event records one principal's population keeps
	// for Events, HeldEventsEnvVar read once at construction.
	maxHeldEvents int
	// engines answers every analysis question the runtime RPCs put, under auto.
	engines *analysis.Registry
	// version is the build version GetServerInfo reports, informational only.
	version string
	// capabilities decides both what this service reports and what it supplies.
	capabilities capabilityAvailability
	// lineages are the incremental workspaces of the document sets parsed more
	// than once (lineage.go).
	lineages *lineages
	// records persists what the analysis of a model reported, for the next process
	// that parses it (modelrecord.go); nil holds nothing across processes.
	records *libs.Cache
	// parseSource is the single seam to the parser (parsecache.go). Tests
	// replace it to count the parses a request makes.
	parseSource func(*source.SourceFile) parsedSource
}

// Option adjusts how NewService builds a service.
type Option func(*serviceOptions)

type serviceOptions struct {
	userLibraryPath string
	unavailable     []string
	serve           []string
	records         *libs.Cache
	fileRoot        string
	confined        bool
}

// ConfineFilesTo has the service read a file a request names by path only under dir,
// symbolic links followed; without it the service reads any path its privileges reach.
func ConfineFilesTo(dir string) Option {
	return func(o *serviceOptions) { o.fileRoot, o.confined = dir, true }
}

// WithRecordCache has the service restore parsed trees and analysis from cache
// when recorded there, and record what it parses; a nil cache is none.
func WithRecordCache(cache *libs.Cache) Option {
	return func(o *serviceOptions) { o.records = cache }
}

// ServeExternalEngines names the manifest engines the service runs, as
// -serve-external-engines does; `all` names every one. Without it every manifest
// engine is listed but not served.
func ServeExternalEngines(names ...string) Option {
	return func(o *serviceOptions) { o.serve = append(o.serve, names...) }
}

// NewService creates a gRPC service with specified cache size, reporting
// version as its build version. It returns an error if cacheSize is not
// positive, if a budget variable, OPENSYSML_JOBS, OPENSYSML_GRPC_MAX_HELD_OBJECTS or
// OPENSYSML_GRPC_MAX_HELD_EVENTS holds anything but a positive integer, if the
// prewarm setting is not a non-negative integer, or if a manifest or a name
// given to ServeExternalEngines is wrong. It does not load the standard library: call Prewarm to have that
// happen in the background, ahead of the requests that need it.
func NewService(cacheSize int, version string, opts ...Option) (*Service, error) {
	return newService(cacheSize, version, opts)
}

// TestWithholdCapabilitiesEnv names, comma-separated, the capabilities a
// command's service deliberately lacks, so a conformance run can test a
// client's fallback for each.
const TestWithholdCapabilitiesEnv = "OPENSYSML_TEST_WITHHOLD_CAPABILITIES"

// WithheldCapabilitiesForTesting reads TestWithholdCapabilitiesEnv, dropping
// blanks; nil when it is unset.
func WithheldCapabilitiesForTesting() []string {
	var names []string
	for _, name := range strings.Split(os.Getenv(TestWithholdCapabilitiesEnv), ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// NewServiceWithUnavailableCapabilitiesForTesting creates a service that
// deliberately lacks named capabilities for conformance testing.
func NewServiceWithUnavailableCapabilitiesForTesting(cacheSize int, version string, unavailable []string, opts ...Option) (*Service, error) {
	return newService(cacheSize, version, append(opts, func(o *serviceOptions) { o.unavailable = unavailable }))
}

func newService(cacheSize int, version string, opts []Option) (*Service, error) {
	var options serviceOptions
	for _, opt := range opts {
		opt(&options)
	}
	cache, err := NewCache(cacheSize)
	if err != nil {
		return nil, err
	}
	availability, err := newCapabilityAvailability(options.unavailable)
	if err != nil {
		return nil, err
	}
	budgets, err := runtime.BudgetsFromEnv()
	if err != nil {
		return nil, err
	}
	jobs, err := analysis.JobsFromEnv()
	if err != nil {
		return nil, err
	}
	prewarm, err := indexPrewarmFromEnv()
	if err != nil {
		return nil, err
	}
	maxHeldObjects, err := maxHeldObjectsFromEnv()
	if err != nil {
		return nil, err
	}
	maxHeldEvents, err := maxHeldEventsFromEnv()
	if err != nil {
		return nil, err
	}
	registry, err := engineset.DefaultFromEnv()
	if err != nil {
		return nil, err
	}
	engines, err := registry.Serving(options.serve)
	if err != nil {
		return nil, err
	}
	if len(options.serve) == 0 {
		availability.withhold(CapabilityEnginesExternal)
	}
	var confinedTo *fileRoot
	if options.confined {
		root, err := newFileRoot(options.fileRoot)
		if err != nil {
			return nil, err
		}
		confinedTo = root
	}
	service := &Service{
		fileRoot:       confinedTo,
		cache:          cache,
		libIndexes:     newLibraryBase(buildLibraryIndex),
		lineages:       newLineages(maxLineages),
		prewarm:        prewarm > 0,
		budgets:        budgets,
		jobs:           jobs,
		maxHeldObjects: maxHeldObjects,
		maxHeldEvents:  maxHeldEvents,
		engines:        engines,
		version:        version,
		capabilities:   availability,
		records:        options.records,
		parseSource:    parseSourceFile,
	}
	if options.userLibraryPath != "" {
		if err := service.loadUserLibrary(options.userLibraryPath); err != nil {
			return nil, err
		}
	}
	return service, nil
}

// Isolated is a service that answers as s does but holds its own models: its
// cache, held objects and lineages are no other service's. It reads the library
// index s holds, so only s is closed.
func (s *Service) Isolated() (*Service, error) {
	cache, err := NewCache(s.cache.maxSize)
	if err != nil {
		return nil, err
	}
	own := *s
	own.cache = cache
	own.lineages = newLineages(maxLineages)
	return &own, nil
}

// Prewarm starts building the service's standard library index in the
// background, so the first model to arrive is not the one that pays for the
// library. It returns immediately and is safe to call more than once.
func (s *Service) Prewarm() <-chan struct{} {
	if !s.prewarm {
		return closedChannel
	}
	return s.libIndexes.prewarm()
}

// closedChannel is what Prewarm answers when there is nothing to wait for.
var closedChannel = func() chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}()

// Close waits for a background library build in flight and releases the
// service's reference to the shared index. The service still answers
// afterwards, building the library on the request that needs it.
func (s *Service) Close() {
	s.libIndexes.close()
}

// GetServerInfo reports the service's build version and capabilities. A service
// too old to have this RPC fails the call with UNIMPLEMENTED, which is itself
// the answer that it predates every capability.
func (s *Service) GetServerInfo(ctx context.Context, req *pb.ServerInfoRequest) (*pb.ServerInfoResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &pb.ServerInfoResponse{
		Version:               s.version,
		Capabilities:          s.capabilities.names(),
		UserLibraryConfigured: s.userLibrary != nil,
	}, nil
}

// Supports reports whether the service has a capability, as GetServerInfo
// lists it; an in-process caller asks before choosing an RPC the way a remote
// client reads the advertised list first.
func (s *Service) Supports(capability string) bool { return s.capabilities.has(capability) }

func (s *Service) requireCapability(capability string) error {
	if s.capabilities.has(capability) {
		return nil
	}
	return statusErrorf(connect.CodeUnimplemented, "capability %q is unavailable", capability)
}

// requireValueCapabilities refuses a supplied value of a kind whose capability
// is unavailable, rather than reading it as something else.
func (s *Service) requireValueCapabilities(pv *pb.Value) error {
	if protoconv.ValueCarriesComplex(pv) {
		if err := s.requireCapability(CapabilityComplexValues); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesStructured(pv) {
		if err := s.requireCapability(CapabilityStructuredValues); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesMeasurementRef(pv) {
		if err := s.requireCapability(CapabilityMeasurementRefs); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesFunction(pv) {
		if err := s.requireCapability(CapabilityFunctionValues); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesInfinity(pv) {
		if err := s.requireCapability(CapabilityInfinityValue); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesSet(pv) {
		if err := s.requireCapability(CapabilitySetValues); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesTensor(pv) {
		if err := s.requireCapability(CapabilityTensorValues); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesMetaobject(pv) {
		if err := s.requireCapability(CapabilityMetaobjectValues); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesBigInt(pv) {
		if err := s.requireCapability(CapabilityBigIntValues); err != nil {
			return err
		}
	}
	if protoconv.ValueCarriesRational(pv) {
		return s.requireCapability(CapabilityRationalValues)
	}
	return nil
}

// newRuntime returns a runtime context under the service's budgets on a worker the request holds
// alone, so concurrent requests share nothing mutable; the deferred release hands the worker on warm.
func (s *Service) newRuntime(ctx context.Context, cached *CachedModel) (*runtime.Context, func()) {
	w, release := cached.worker()
	return s.newRuntimeOver(ctx, w), release
}

// newRuntimeOver builds a runtime context under the service's budgets on a worker;
// every explored run gets one of its own.
func (s *Service) newRuntimeOver(ctx context.Context, w *analysis.Worker) *runtime.Context {
	return s.newRuntimeContext(ctx, w.Model)
}

// newRuntimeContext builds a runtime context over model under the service's budgets,
// binding the tool runner to ctx so a request's end ends a tool it started.
func (s *Service) newRuntimeContext(ctx context.Context, model *runtime.Model) *runtime.Context {
	rt := runtime.NewContext(model, s.budgets.MaxSteps)
	if err := rt.SetBudgets(s.budgets); err != nil {
		// Unreachable: NewService validated these budgets.
		panic(fmt.Sprintf("grpc: invalid service budgets: %v", err))
	}
	// The runner puts tool-computed actions and calcs of contexts held outside a plan —
	// feature values, documents, calc usages — to the engines as Compute questions.
	schedule := rt.Schedule()
	if schedule == (runtime.SchedulePolicy{}) {
		schedule = runtime.DefaultSchedulePolicy
	}
	rt.SetToolRunner(s.engines.ToolRunner(ctx, rt, analysis.BudgetOf(s.budgets, schedule, analysis.Compute, s.jobs), analysis.Auto()))
	return rt
}

// model is the cached model as the engines reach it: a worker per plan over the shared
// index, a context per run under the service's budgets.
func (s *Service) model(cached *CachedModel) *analysis.Model {
	return &analysis.Model{
		Semantics: cached.Semantics,
		// Plans rebind the runner on the worker themselves, so the fresh context
		// binds to the background.
		Fresh: func(w *analysis.Worker) (*runtime.Context, error) {
			return s.newRuntimeOver(context.Background(), w), nil
		},
	}
}

// schedulePolicy reads a request's schedule field. Empty is the default policy;
// anything else needs the schedule capability and must spell a policy, and an
// exploring one needs the schedule_explore capability too.
func (s *Service) schedulePolicy(spelling string) (runtime.SchedulePolicy, error) {
	if spelling == "" {
		return runtime.DefaultSchedulePolicy, nil
	}
	if err := s.requireCapability(CapabilitySchedule); err != nil {
		return runtime.SchedulePolicy{}, err
	}
	if runtime.ReplaySpelling(spelling) {
		return runtime.SchedulePolicy{}, statusError(connect.CodeInvalidArgument,
			fmt.Sprintf("invalid scheduling policy %q: a replay follows a witness file of the caller's, which a request does not carry", spelling))
	}
	policy, err := runtime.ParseSchedulePolicy(spelling)
	if err != nil {
		return runtime.SchedulePolicy{}, statusError(connect.CodeInvalidArgument, err.Error())
	}
	if _, explores := policy.Exploration(); explores {
		if err := s.requireCapability(CapabilityScheduleExplore); err != nil {
			return runtime.SchedulePolicy{}, err
		}
	}
	return policy, nil
}

// sourceInput is one document a parse request named, read and ready to parse.
type sourceInput struct {
	name     string
	language string
	content  string
	kind     source.Kind
	warnings []string
}

// ParseFile parses a SysML file and caches the result
func (s *Service) ParseFile(ctx context.Context, req *pb.ParseFileRequest) (*pb.ParseFileResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.StrictConformance {
		if err := s.requireCapability(CapabilityStrictConformance); err != nil {
			return nil, err
		}
	}
	if _, inline := req.Source.(*pb.ParseFileRequest_Content); inline && req.Language != "" {
		if err := s.requireCapability(CapabilityInlineLanguage); err != nil {
			return nil, err
		}
	}

	var input sourceInput
	var err error
	switch src := req.Source.(type) {
	case *pb.ParseFileRequest_Content:
		input, err = s.inlineInput("<content>", req.Language, src.Content)
	case *pb.ParseFileRequest_FilePath:
		input, err = s.fileInput(src.FilePath)
	default:
		return nil, statusError(connect.CodeInvalidArgument, "source must be file_path or content")
	}
	if err != nil {
		return nil, err
	}

	mode := diag.ConformanceModeOf(req.StrictConformance)
	modelHash, model, err := s.parseModel(ctx, []sourceInput{input}, mode, false)
	if err != nil {
		return nil, err
	}
	return s.buildParseResponse(modelHash, model), nil
}

// ParseSources parses several documents as one model, so a name one document
// declares resolves in another.
func (s *Service) ParseSources(ctx context.Context, req *pb.ParseSourcesRequest) (*pb.ParseSourcesResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityParseSources); err != nil {
		return nil, err
	}
	if req.StrictConformance {
		if err := s.requireCapability(CapabilityStrictConformance); err != nil {
			return nil, err
		}
	}
	if len(req.Documents) == 0 {
		return nil, statusError(connect.CodeInvalidArgument, "documents must name at least one document")
	}
	if req.BaseModelHash != "" {
		if err := s.requireCapability(CapabilityParseSourcesAffected); err != nil {
			return nil, err
		}
	}
	// A service that predates the field would keep the model, which is exactly
	// what a transient caller asked it not to do: refuse rather than evict.
	if req.Keep != nil {
		if err := s.requireCapability(CapabilityParseSourcesKeep); err != nil {
			return nil, err
		}
	}

	inputs := make([]sourceInput, 0, len(req.Documents))
	named := make(map[string]int, len(req.Documents))
	for position, doc := range req.Documents {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		input, err := s.documentInput(doc, position)
		if err != nil {
			return nil, err
		}
		if first, taken := named[input.name]; taken {
			return nil, statusErrorf(connect.CodeInvalidArgument,
				"documents %d and %d are both named %q: each document of a model needs its own name",
				first, position, input.name)
		}
		named[input.name] = position
		inputs = append(inputs, input)
	}

	keep := req.Keep == nil || req.GetKeep()
	modelHash, model, err := s.parseModelKeeping(ctx, inputs, diag.ConformanceModeOf(req.StrictConformance),
		true, keep)
	if err != nil {
		return nil, err
	}
	roots := make([]*pb.SymbolInfo, 0, len(model.Documents))
	for _, doc := range model.Documents {
		roots = append(roots, s.rootSymbol(model, doc))
	}
	var base *CachedModel
	if req.BaseModelHash != "" {
		if keep {
			base, _ = s.cache.Get(req.BaseModelHash)
		} else {
			base, _ = s.cache.Peek(req.BaseModelHash)
		}
	}
	resp := &pb.ParseSourcesResponse{
		ModelHash:   modelHash,
		Roots:       roots,
		Diagnostics: s.modelDiagnostics(model),
	}
	if req.BaseModelHash != "" {
		resp.Affected = affectedDocuments(base, model)
	}
	return resp, nil
}

// documentInput reads one document of a ParseSources request. position names an
// inline document the request left unnamed, so two of them stay distinct.
func (s *Service) documentInput(doc *pb.SourceDocument, position int) (sourceInput, error) {
	switch src := doc.GetSource().(type) {
	case *pb.SourceDocument_Content:
		if doc.Language != "" {
			if err := s.requireCapability(CapabilityInlineLanguage); err != nil {
				return sourceInput{}, err
			}
		}
		name := doc.Name
		if name == "" {
			name = fmt.Sprintf("<content-%d>", position)
		}
		return s.inlineInput(name, doc.Language, src.Content)
	case *pb.SourceDocument_FilePath:
		return s.fileInput(src.FilePath)
	default:
		return sourceInput{}, statusErrorf(connect.CodeInvalidArgument,
			"document %d must carry file_path or content", position)
	}
}

// Files and direct conversions can infer KerML without a language field.
// Their cache entries must stay distinct from same-named inline SysML.
func (input sourceInput) cacheLanguage() string {
	if input.language == "" && input.kind == source.KindKerML {
		return "kerml"
	}
	return input.language
}

// inlineInput is inline content as a document of the language named, SysML when the request
// named none. Content in a graph format (api-json, ttl) is read as the notation of its model.
func (s *Service) inlineInput(name, language, content string) (sourceInput, error) {
	switch language {
	case "", "sysml":
		return sourceInput{name: name, language: language, content: content, kind: source.KindSysML}, nil
	case "kerml":
		return sourceInput{name: name, language: language, content: content, kind: source.KindKerML}, nil
	case convert.FormatAPIJSON.String(), convert.FormatTurtle.String():
	default:
		return sourceInput{}, statusErrorf(connect.CodeInvalidArgument,
			"language must be sysml, kerml, api-json or ttl, got %q", language)
	}
	if err := s.requireCapability(CapabilityParseGraphFormats); err != nil {
		return sourceInput{}, err
	}
	from := convert.FormatAPIJSON
	if language == convert.FormatTurtle.String() {
		from = convert.FormatTurtle
	}
	return s.graphInput(name, language, []byte(content), from)
}

func (s *Service) graphInput(name, language string, data []byte, from convert.Format) (sourceInput, error) {
	var warnings []string
	text, written, err := convert.ModelNotationWithLibrary(name, data, from, func(message string) {
		warnings = append(warnings, message)
	}, s.exportLibrary())
	if err != nil {
		return sourceInput{}, statusError(connect.CodeInvalidArgument, err.Error())
	}
	return sourceInput{
		name: name, language: language, content: string(text), kind: notationKind(written), warnings: warnings,
	}, nil
}

// notationKind is the grammar convert.ModelNotation named for the notation it wrote.
func notationKind(language string) source.Kind {
	if language == "kerml" {
		return source.KindKerML
	}
	return source.KindSysML
}

// readNamedFile reads the file a request names by path: any path when the service
// is not confined, and otherwise only one under the root it is confined to.
func (s *Service) readNamedFile(path string) ([]byte, error) {
	if s.fileRoot != nil {
		return s.fileRoot.read(path)
	}
	// #nosec G304 -- reading the file the client names is the point of an unconfined service.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, statusErrorf(connect.CodeNotFound, msgFileNotFound, err)
	}
	return data, nil
}

// namedFilePath is the path readNamedFile reads for path, for what opens the file again.
func (s *Service) namedFilePath(path string) string {
	if s.fileRoot != nil {
		return s.fileRoot.path(path)
	}
	return path
}

// fileInput reads a document from the path the client named; a .json, .ttl or .turtle file is
// read as the notation of the model it holds.
func (s *Service) fileInput(path string) (sourceInput, error) {
	data, err := s.readNamedFile(path)
	if err != nil {
		return sourceInput{}, err
	}
	if from, err := convert.FormatOfPath(path); err == nil && (from == convert.FormatAPIJSON || from == convert.FormatTurtle) {
		if from == convert.FormatTurtle {
			if err := s.requireCapability(CapabilityParseGraphFormats); err != nil {
				return sourceInput{}, err
			}
		}
		return s.graphInput(path, "", data, from)
	}
	return sourceInput{
		name: path, content: string(data), kind: source.KindOf(path),
	}, nil
}

// parseModel parses the documents into one model and caches it, or returns the
// cached model when these very documents were parsed before. Every document goes
// into one index, so a name one declares resolves in the others.
//
// Semantic analysis runs only when every document parsed clean, per the tier
// gating in AGENTS.md §4: a document that failed to parse contributes no symbols,
// so analyzing its siblings would report names as unresolved that the model
// declares.
//
// With incremental, a document set parsed before is answered from its lineage
// (lineage.go): ParseSources, whose model of many documents is reparsed after
// each edit. ParseFile's one document is cheap to parse whole.
func (s *Service) parseModel(ctx context.Context, inputs []sourceInput, mode diag.ConformanceMode, incremental bool) (string, *CachedModel, error) {
	return s.parseModelKeeping(ctx, inputs, mode, incremental, true)
}

// modelHashOf is the cache key of the model of inputs under mode.
func (s *Service) modelHashOf(mode diag.ConformanceMode, inputs []sourceInput) string {
	key := newModelKey()
	if s.userLibrary != nil {
		key.field("user_library")
		key.field(s.userLibrary.identity)
	}
	key.format("%s\x00%d", mode.String(), len(inputs))
	for _, input := range inputs {
		for _, field := range []string{input.name, input.cacheLanguage(), input.content} {
			key.field(field)
		}
		// A graph names no grammar in its language, so the one its notation was written in is keyed.
		if input.language == convert.FormatAPIJSON.String() || input.language == convert.FormatTurtle.String() {
			key.field(input.kind.String())
		}
		if len(input.warnings) > 0 {
			key.format("\x00%d", len(input.warnings))
			for _, warning := range input.warnings {
				key.field(warning)
			}
		}
	}
	return key.sum()
}

// parseModelKeeping is parseModel, but when keep is unset it neither inserts
// into the parsed-model cache nor looks up an entry there.
func (s *Service) parseModelKeeping(ctx context.Context, inputs []sourceInput, mode diag.ConformanceMode, incremental, keep bool) (string, *CachedModel, error) {
	if err := s.validateLibraryInputs(inputs, mode); err != nil {
		return "", nil, err
	}
	var delta *symbols.Changes
	store := func(hash string, model *CachedModel) (string, *CachedModel, error) {
		if err := s.checkLibraryBindings(ctx, model, delta); err != nil {
			return "", nil, err
		}
		if keep {
			model = s.cache.Add(hash, model)
		}
		return hash, model, nil
	}
	// Keyed by what was read, not by the hash a request carried: a hash
	// disagreeing with its content would serve another model. Each document's
	// name is part of the key, since its diagnostics name the document they came
	// from. The conformance mode is part of the key: the same source asks a
	// different question in each mode, so one mode's diagnostics may not serve
	// the other. Every field is length-delimited, so no document set can spell
	// the key of another whose names or contents carry the delimiter.
	modelHash := s.modelHashOf(mode, inputs)
	// A transient undo compares against the kept answer's analysis stamps;
	// Peek reuses it without promoting the entry or inserting a new one.
	lookup := s.cache.Get
	if !keep {
		lookup = s.cache.Peek
	}
	if cached, ok := lookup(modelHash); ok {
		return modelHash, cached, nil
	}
	// A done ctx stops the parse at its next document or analysis pass, as its
	// error; what was parsed so far is dropped, never cached.
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}

	// A set parsed before is answered from its lineage: only changed documents
	// are parsed again (lineage.go), which a restored set still primes.
	if incremental {
		model, ok, err := s.parseFromLineage(ctx, inputs, mode)
		if err != nil {
			return "", nil, err
		}
		if ok {
			return store(modelHash, model)
		}
	}

	// Records another process wrote answer a set the lineage did not, without a
	// parse and without running the passes; a miss falls through.
	if model, restoredDelta, err := s.restoreFromDisk(ctx, inputs, mode, modelHash); err != nil {
		return "", nil, err
	} else if model != nil {
		delta = restoredDelta
		return store(modelHash, model)
	}

	// Take an index carrying the standard library, which type resolution needs:
	// an overlay over the one library index the service holds. The model's own
	// documents go into the overlay alone, so what they resolve against does not
	// depend on prewarming or on any other model.
	idx, library := s.libIndexes.get()
	if s.userLibrary != nil {
		idx.TrackChanges()
	}

	documents := make([]*CachedDocument, 0, len(inputs))
	parsedClean := true
	for _, input := range inputs {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		// A document whose bytes a record holds is decoded here, so an edit
		// to one document in a set parses only that one (parsecache.go).
		doc, _ := s.parseDocument(input)
		idx.AddDocumentWithKind(input.name, doc.Root, input.kind)
		if len(doc.ParseDiags) > 0 {
			parsedClean = false
		}
		documents = append(documents, doc)
	}

	// Registers what a wildcard import re-exports, so a qualified name reaches a
	// symbol another document imported. Only sound once every document is in.
	idx.ExpandWildcardImports()
	if s.userLibrary != nil {
		changes := idx.TakeChanges()
		delta = &changes
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}

	if parsedClean {
		// One batch over the model, as a workspace analyzes one: the index is
		// linked once and the workspace-wide audits gather once, where a context
		// of its own per document gathered them over every document again.
		names := make([]string, len(inputs))
		for i, input := range inputs {
			names[i] = input.name
		}
		// The documents' text goes with the batch: a document's prose bodies are
		// planned from it, and without it every such body is an error.
		batch := &passes.Batch{
			Documents: names, Gathers: s.projectGathers(mode), Record: s.records != nil,
			Source: documentSourceText(documents, library),
		}
		passes.PrepareBatch(idx, batch)
		if _, ok := s.analysisFromRecord(modelHash, idx, documents); !ok {
			reads := make(map[string]*resolve.Reads, len(documents))
			for i, doc := range documents {
				if err := ctx.Err(); err != nil {
					return "", nil, err
				}
				var runReads *resolve.Reads
				doc.Unfiltered, runReads, _ = passes.AnalyzeInBatch(inputs[i].name, inputs[i].kind, doc.Root,
					doc.Diagnostics, idx, passes.Options{Conformance: mode, Context: ctx, ModelHygiene: true, UnusedDefinitions: true, RedefinitionsOutsideInheritance: true}, batch)
				reads[inputs[i].name] = runReads
			}
			// An analysis its context stopped between passes holds part of a report,
			// which is neither recorded nor answered.
			if err := ctx.Err(); err != nil {
				return "", nil, err
			}
			s.recordAnalysis(modelHash, idx, documents, reads)
		}
		for _, doc := range documents {
			doc.Diagnostics = passes.WithoutLints(doc.Unfiltered, nil, nil)
		}
	}

	// A parse racing another of the same model keeps the entry already cached,
	// so the objects held on it stay reachable under the hash.
	model := &CachedModel{Documents: documents, Index: idx, Library: library, Mode: mode, Findings: modelFindings(idx, documents)}
	return store(modelHash, model)
}

// GetSymbol retrieves symbol information by qualified name or by element id, as the
// request's lookup states; without one, symbol_id is read name first, then id.
func (s *Service) GetSymbol(ctx context.Context, req *pb.GetSymbolRequest) (*pb.SymbolResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Lookup cached model
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}

	for _, name := range req.Properties {
		if strings.TrimSpace(name) == "" {
			return nil, statusError(connect.CodeInvalidArgument, "a property name is empty")
		}
	}
	derived := s.capabilities.has(CapabilitySymbolDerivedReads)
	var reader *elementReader
	if derived && len(req.Properties) > 0 {
		reader = cached.elementReader()
		if req.IncludeImplied && s.capabilities.has(CapabilityElementPropertiesImplied) {
			reader = cached.impliedElementReader()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	syms := s.lookupSymbol(cached, req)
	// An element that is no member of any scope is held by its id alone, which a name does not read.
	byIDAlone := len(syms) == 0 && derived && !s.looksUpSymbolByName(req)
	heldByID := false
	if byIDAlone {
		if reader == nil {
			reader = cached.elementReader()
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if reader.idsRefusal == nil {
			if sym, ok := reader.ids.Symbol(req.SymbolId); ok {
				syms, heldByID = []*symbols.Symbol{sym}, true
			}
		}
	}
	if len(syms) == 0 {
		return s.symbolNotFound(cached, req, reader, byIDAlone), nil
	}

	opts := symbolfacts.Options{IncludeLibraryMembers: req.IncludeLibraryMembers}
	if req.MemberOf != "" && s.capabilities.has(CapabilitySymbolMemberDirection) {
		owners := cached.LookupElementID(req.MemberOf)
		if len(owners) == 0 {
			return unknownSymbolID(cached, req.MemberOf), nil
		}
		opts.MemberOf = owners[0]
	}
	opts.AllSupertypes = derived && req.AllSupertypes

	// Convert first match to proto
	info := s.symbolToProtoWith(syms[0], cached.SymbolContext(), opts)
	resp := &pb.SymbolResponse{Symbol: info}
	if reader != nil {
		reader.completeSymbol(info, syms[0], req, heldByID && !slices.Contains(cached.LookupSymbol(info.Id), syms[0]), heldByID)
		resp.ExcludedDocuments = reader.exclusions
	}
	return resp, nil
}

// symbolNotFound answers a GetSymbol that read no symbol: the library element the
// reader holds under the id alone when there is one, else why nothing is read.
func (s *Service) symbolNotFound(cached *CachedModel, req *pb.GetSymbolRequest, reader *elementReader, byIDAlone bool) *pb.SymbolResponse {
	if req.Lookup == pb.LookupKind_LOOKUP_KIND_ELEMENT_ID && s.capabilities.has(CapabilitySymbolLookupKind) {
		if err := cached.UnrecordedID(req.SymbolId); err != nil {
			return &pb.SymbolResponse{Error: fmt.Sprintf("symbol not found: %v", err)}
		}
	}
	if byIDAlone && reader.idsRefusal == nil {
		if info := reader.libraryElementSymbol(req.SymbolId, req.Properties, s.looksUpSymbolByID(req)); info != nil {
			return &pb.SymbolResponse{Symbol: s.filterSymbolInfo(info), ExcludedDocuments: reader.exclusions}
		}
	}
	return &pb.SymbolResponse{Error: fmt.Sprintf("symbol not found: %s", req.SymbolId)}
}

// unknownSymbolID answers an id that reads no symbol, with why when the model records it.
func unknownSymbolID(cached *CachedModel, id string) *pb.SymbolResponse {
	if err := cached.UnrecordedID(id); err != nil {
		return &pb.SymbolResponse{Error: fmt.Sprintf("symbol not found: %v", err)}
	}
	return &pb.SymbolResponse{Error: fmt.Sprintf("symbol not found: %s", id)}
}

// completeSymbol fills what the reader knows of sym into info: the properties asked for,
// and the id and owner of one held by the reader's id alone (unread: no id of its own reads it).
func (r *elementReader) completeSymbol(info *pb.SymbolInfo, sym *symbols.Symbol, req *pb.GetSymbolRequest, unread, heldByID bool) {
	if info.Id == "" || unread {
		info.Id = req.SymbolId
	}
	if heldByID && info.OwnerId == "" {
		info.OwnerId = r.ownerID(sym)
	}
	if len(req.Properties) > 0 {
		info.Properties = r.symbolProperties(sym, info.Id, req.Properties)
	}
}

// GetDiagnostics retrieves all diagnostics for a parsed model (parser + semantic passes)
func (s *Service) GetDiagnostics(ctx context.Context, req *pb.DiagnosticsRequest) (*pb.DiagnosticsResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Lookup cached model
	disabled, err := lintSelection(req.DisableLint)
	if err != nil {
		return nil, err
	}
	enabled, err := lintSelection(req.EnableLint)
	if err != nil {
		return nil, err
	}
	cached, err := s.diagnosticsTarget(req)
	if err != nil {
		return nil, err
	}
	if len(disabled)+len(enabled) == 0 {
		return &pb.DiagnosticsResponse{Diagnostics: s.modelDiagnostics(cached)}, nil
	}

	// A selection of its own is converted for this response alone: the cached
	// conversion is the default selection's.
	var pbDiags []*pb.Diagnostic
	for _, doc := range cached.Documents {
		pbDiags = append(pbDiags, s.diagnosticsToProto(doc, doc.lintSelected(disabled, enabled))...)
	}
	// The workspace findings are no lints, so the selection leaves them as they are.
	pbDiags = append(pbDiags, s.findingDiagnostics(cached)...)
	return &pb.DiagnosticsResponse{Diagnostics: pbDiags}, nil
}

// lintSelection reads the lint codes a request names into the set
// passes.WithoutLints takes; a code naming no lint is INVALID_ARGUMENT.
func lintSelection(codes []string) (map[string]bool, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	if err := passes.CheckLintCodes(codes); err != nil {
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}
	set := make(map[string]bool, len(codes))
	for _, code := range codes {
		set[code] = true
	}
	return set, nil
}

// modelDiagnostics are every document's diagnostics in document order, each in its own
// source, the parse's among them once as the passes report them; the list is the response's own.
func (s *Service) modelDiagnostics(model *CachedModel) []*pb.Diagnostic {
	var pbDiags []*pb.Diagnostic
	for _, doc := range model.Documents {
		pbDiags = append(pbDiags, doc.protoDiagnostics(s.documentDiagnostics)...)
	}
	return append(pbDiags, s.findingDiagnostics(model)...)
}

// findingDiagnostics converts the model's workspace findings, each located in
// the document it is on: with its span's position when that is one of the
// model's documents, by file name alone when it is a library document.
func (s *Service) findingDiagnostics(model *CachedModel) []*pb.Diagnostic {
	if len(model.Findings) == 0 {
		return nil
	}
	sources := make(map[string]*source.SourceFile, len(model.Documents))
	for _, doc := range model.Documents {
		sources[doc.Source.Name()] = doc.Source
	}
	pbDiags := make([]*pb.Diagnostic, 0, len(model.Findings))
	for _, f := range model.Findings {
		// A finding on the shared user documents belongs to the library target.
		if s.userLibrary != nil && sources[f.Document] == nil {
			if _, shared := s.userLibrary.files[f.Document]; shared {
				continue
			}
		}
		if sf := sources[f.Document]; sf != nil {
			pbDiags = append(pbDiags, DiagnosticToProto(f.Diagnostic, sf))
			continue
		}
		pbDiags = append(pbDiags, &pb.Diagnostic{
			Severity: f.Diagnostic.Severity.String(),
			Message:  f.Diagnostic.Message,
			Code:     f.Diagnostic.Code,
			Span:     &pb.Span{File: f.Document},
		})
	}
	return s.filterDiagnosticCapabilities(pbDiags)
}

// documentDiagnostics converts one document's diagnostics, then its warnings, to
// protobuf, filtered by the service's capabilities, which are fixed when it is built.
func (s *Service) documentDiagnostics(doc *CachedDocument) []*pb.Diagnostic {
	return s.diagnosticsToProto(doc, doc.Diagnostics)
}

// diagnosticsToProto converts diagnostics, a selection of doc's, then doc's
// warnings, to protobuf, filtered by the service's capabilities.
func (s *Service) diagnosticsToProto(doc *CachedDocument, diagnostics []diag.Diagnostic) []*pb.Diagnostic {
	if len(diagnostics)+len(doc.Warnings) == 0 {
		return nil
	}
	pbDiags := make([]*pb.Diagnostic, 0, len(diagnostics)+len(doc.Warnings))
	for _, diag := range diagnostics {
		pbDiags = append(pbDiags, DiagnosticToProto(diag, doc.Source))
	}
	for _, warning := range doc.Warnings {
		pbDiags = append(pbDiags, &pb.Diagnostic{
			Severity: diag.SeverityWarning.String(),
			Message:  warning,
			Span:     &pb.Span{File: doc.Source.Name()},
		})
	}
	return s.filterDiagnosticCapabilities(pbDiags)
}

// Evaluate evaluates a SysML expression in the context of a parsed model
func (s *Service) Evaluate(ctx context.Context, req *pb.EvaluateRequest) (*pb.EvaluateResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.SubjectSymbolId != "" {
		if err := s.requireCapability(CapabilityEvaluateSubject); err != nil {
			return nil, err
		}
	}
	unitSystem, err := s.unitSystemOf(req.UnitSystem)
	if err != nil {
		return nil, err
	}

	// Lookup cached model
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}

	// Parse expression
	exprSource := source.New("<expression>", []byte(req.Expression))
	p := parser.New(exprSource)
	exprNode := p.ParseExpression()

	// Check for parse errors
	if len(p.Diagnostics) > 0 {
		var pbDiags []*pb.Diagnostic
		for _, diag := range p.Diagnostics {
			pbDiags = append(pbDiags, ParserDiagnosticToProto(diag, exprSource))
		}
		return &pb.EvaluateResponse{
			Diagnostics: s.filterDiagnosticCapabilities(pbDiags),
			Error:       "expression parse failed",
		}, nil
	}

	// The request states one expression, so text the parser leaves unread is
	// reported rather than evaluating the prefix it did read (`1 = 1` answering 1).
	if p.Offset() < len(strings.TrimRight(req.Expression, " \t\r\n")) {
		return &pb.EvaluateResponse{
			Error: fmt.Sprintf("expression parse failed: unexpected %q after the expression",
				strings.TrimSpace(req.Expression[p.Offset():])),
		}, nil
	}

	// A subject is both what the expression is evaluated against and, unless a
	// context is named, the namespace its features are named in — the way the
	// prompt evaluates in the context it pinned.
	var subject *symbols.Symbol
	if req.SubjectSymbolId != "" {
		syms := cached.LookupSymbol(req.SubjectSymbolId)
		if len(syms) == 0 {
			return &pb.EvaluateResponse{
				Error: fmt.Sprintf("subject not found: %s", req.SubjectSymbolId),
			}, nil
		}
		subject = syms[0]
	}

	// Determine scope
	var scope *symbols.Scope
	if req.ContextSymbolId != "" {
		// Lookup context symbol
		syms := cached.LookupSymbol(req.ContextSymbolId)
		if len(syms) > 0 && syms[0].Scope != nil {
			scope = syms[0].Scope
		}
	}
	if scope == nil && subject != nil {
		scope = evalScope(subject, cached)
	}
	if scope == nil {
		// Use document root as default scope
		scope = cached.PrimaryRoot()
	}

	runtimeCtx, release := s.newRuntime(ctx, cached)
	defer release()
	reportIn(runtimeCtx, unitSystem)

	var self *runtime.Instance
	if subject != nil {
		inst, err := runtimeCtx.Instantiate(subject)
		if err != nil {
			return &pb.EvaluateResponse{
				Error: fmt.Sprintf("instantiation of subject %s failed: %v", req.SubjectSymbolId, err),
			}, nil
		}
		self = inst
	}

	// The expression is the request's, not the model's: the worker keeps what it
	// resolved of the model, not what it memoized about the expression's nodes.
	evalCtx := runtime.NewEvalContextIn(runtimeCtx, scope, self)
	var result runtime.Value
	runtimeCtx.Resolver().Scratch(astcodec.Reachable(exprNode), func() { result, err = evalCtx.Eval(exprNode) })
	if err != nil {
		return &pb.EvaluateResponse{
			Error:      fmt.Sprintf("evaluation failed: %v", err),
			UnitSystem: string(unitSystem),
		}, nil
	}

	return &pb.EvaluateResponse{
		Result:     s.valueToProto(runtimeCtx, result, cached),
		UnitSystem: string(unitSystem),
	}, nil
}

// unitSystemOf reads a request's unit_system field. Empty is no system; anything else
// needs the unit-system capability and must name a system.
func (s *Service) unitSystemOf(name string) (semantics.UnitSystem, error) {
	if name == "" {
		return semantics.UnitSystemNone, nil
	}
	if err := s.requireCapability(CapabilityUnitSystem); err != nil {
		return semantics.UnitSystemNone, err
	}
	system, err := semantics.ParseUnitSystem(name)
	if err != nil {
		return semantics.UnitSystemNone, statusErrorf(connect.CodeInvalidArgument, "%v", err)
	}
	if system == semantics.UnitSystemNone {
		return semantics.UnitSystemNone, statusErrorf(connect.CodeInvalidArgument, "unknown unit system %q: expected %s or %s", name, semantics.UnitSystemSI, semantics.UnitSystemUSCustomary)
	}
	return system, nil
}

// reportIn has rt report computed quantities in system, which unitSystemOf read, and
// returns what restores the system rt reported in before.
func reportIn(rt *runtime.Context, system semantics.UnitSystem) func() {
	was := rt.UnitSystem()
	// Both are systems a context was already given or unitSystemOf parsed.
	_ = rt.SetUnitSystem(system)
	return func() { _ = rt.SetUnitSystem(was) }
}

// evalScope is the namespace a subject's features are named in: its own scope,
// so a member is named unqualified, else the scope it was declared in. Mirrors
// the REPL's contextScope.
func evalScope(sym *symbols.Symbol, cached *CachedModel) *symbols.Scope {
	switch {
	case sym == nil:
		return nil
	case sym.Scope != nil:
		return sym.Scope
	case sym.OwnerScope != nil:
		return sym.OwnerScope
	default:
		return cached.PrimaryRoot()
	}
}

// Instantiate creates a runtime instance of a part/usage
func (s *Service) Instantiate(ctx context.Context, req *pb.InstantiateRequest) (*pb.InstantiateResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Lookup cached model
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Lookup symbol
	syms := cached.LookupSymbol(req.SymbolId)
	if len(syms) == 0 {
		return &pb.InstantiateResponse{
			Error: fmt.Sprintf("symbol not found: %s", req.SymbolId),
		}, nil
	}
	sym := syms[0]

	// The object outlives the request: a later RunDocumentQuery on the model
	// binds it by id or by the name it was created under.
	held, built := s.objects(ctx, cached)
	defer built()
	defer held.lock(ctx)()
	runtimeCtx := held.rt

	// A caller that goes away raises the runtime's interrupt, so no further object is made.
	var gone atomic.Bool
	defer context.AfterFunc(ctx, func() { gone.Store(true) })()
	runtimeCtx.SetInterrupt(&gone)
	defer runtimeCtx.SetInterrupt(nil)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Serializing the graph materializes the objects under the root, so it is
	// part of the creation: past the held-objects bound, none of them stays.
	var graph protoconv.InstanceGraph
	inst, err := runtimeCtx.InstantiateWhole(sym, func(inst *runtime.Instance) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		graph = s.instanceGraphToProto(runtimeCtx, inst, cached)
		for _, err := range graph.Errors {
			if errors.Is(err, runtime.ErrInstanceLimitExceeded) {
				return err
			}
		}
		// A context done by now fails the read, which abandons the objects just made.
		return ctx.Err()
	})
	if err != nil {
		if stopped := ctx.Err(); stopped != nil {
			return nil, stopped
		}
		if status := held.exhausted(err); status != nil {
			return nil, status
		}
		return &pb.InstantiateResponse{
			Error: fmt.Sprintf("instantiation failed: %v", err),
		}, nil
	}
	held.hold(sym, inst)

	// A graph cut short says so: the response then names ids it does not hold.
	diagnostics := RunNoteDiagnosticsToProto(runtimeCtx.StartFailureNotes(inst), cached)
	if s.capabilities.has(CapabilityGraphCutoffWarnings) {
		diagnostics = append(diagnostics, graph.CutoffDiagnostics(nil)...)
	}
	return &pb.InstantiateResponse{
		Instance:    graph.Root,
		Instances:   graph.All,
		Diagnostics: diagnostics,
	}, nil
}

// ExecuteAction executes an action definition
func (s *Service) ExecuteAction(ctx context.Context, req *pb.ExecuteActionRequest) (*pb.ExecuteActionResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	unitSystem, err := s.unitSystemOf(req.UnitSystem)
	if err != nil {
		return nil, err
	}
	resp, err := s.executeAction(ctx, req, unitSystem)
	if resp != nil {
		resp.UnitSystem = string(unitSystem)
	}
	return resp, err
}

// executeAction answers ExecuteAction, reporting computed quantities in unitSystem.
func (s *Service) executeAction(ctx context.Context, req *pb.ExecuteActionRequest, unitSystem semantics.UnitSystem) (*pb.ExecuteActionResponse, error) {
	schedule, err := s.schedulePolicy(req.Schedule)
	if err != nil {
		return nil, err
	}
	_, explores := schedule.Exploration()
	if req.Trace && explores {
		return nil, statusError(connect.CodeInvalidArgument, "action traces are unavailable under an explore schedule")
	}
	if req.Trace {
		if err := s.requireCapability(CapabilityActionTrace); err != nil {
			return nil, err
		}
	}
	if len(req.Events) > 0 && explores {
		return nil, statusError(connect.CodeInvalidArgument, "events cannot be posted under an explore schedule")
	}
	if len(req.Events) > 0 && req.PerformerSymbolId == "" {
		return nil, statusError(connect.CodeInvalidArgument, "events are posted to the object performing the action: name one in performer_symbol_id")
	}
	if req.PerformerSymbolId != "" {
		if err := s.requireCapability(CapabilityPerformer); err != nil {
			return nil, err
		}
	}
	opts, err := readRunOptions(req.Advance, req.Seed, req.Draws, req.ClockStep)
	if err != nil {
		return nil, err
	}

	// Lookup cached model
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}

	// An inherited action is named by the subtype too (Sub::inherited).
	syms := cached.LookupDeclaredMember(req.ActionSymbolId)
	if len(syms) == 0 {
		return &pb.ExecuteActionResponse{
			Error: fmt.Sprintf("action not found: %s", req.ActionSymbolId),
		}, nil
	}
	action := syms[0]

	runtimeCtx, release := s.newRuntime(ctx, cached)
	defer release()
	reportIn(runtimeCtx, unitSystem)
	opts.apply(runtimeCtx)
	var traceRecorder *runtime.TraceRecorder
	if req.Trace {
		traceRecorder = runtime.NewEventRecorder(s.maxHeldEvents)
		runtimeCtx.SetTrace(traceRecorder)
	}

	// Converted against the model's index, so a quantity input keeps the base
	// units it is commensurable with instead of binding an unusable value.
	readInputs := func(ctx *runtime.Context) (map[string]runtime.Value, *pb.ExecuteActionResponse, error) {
		if len(req.Inputs) == 0 {
			return nil, nil, nil
		}
		inputs := make(map[string]runtime.Value, len(req.Inputs))
		for name, pv := range req.Inputs {
			if err := s.requireValueCapabilities(pv); err != nil {
				return nil, nil, err
			}
			val, cerr := cached.protoToRuntimeValue(ctx, pv, ctx.Semantics())
			if cerr != nil {
				return nil, &pb.ExecuteActionResponse{
					Error: fmt.Sprintf("input %q could not be read: %v", name, cerr),
				}, nil
			}
			inputs[name] = val
		}
		return inputs, nil, nil
	}
	inputs, resp, err := readInputs(runtimeCtx)
	if resp != nil || err != nil {
		return resp, err
	}

	if explores {
		// Inputs are read and the performer made again on each run's own context,
		// so an object among them belongs to the run that binds it.
		x, err := s.exploreWith(ctx, req.ActionSymbolId, schedule, analysis.Auto(), cached, opts, func(rt *runtime.Context) (runtime.Outcome, error) {
			reportIn(rt, unitSystem)
			inputs, resp, err := readInputs(rt)
			if err != nil {
				return runtime.Outcome{}, err
			}
			if resp != nil {
				return runtime.Outcome{}, errors.New(resp.Error)
			}
			self, err := s.performer(cached, rt, req.PerformerSymbolId)
			if err != nil {
				return runtime.Outcome{}, err
			}
			outcome, err := opts.actionOutcome(rt, action, self, inputs)
			if err != nil {
				return runtime.Outcome{}, fmt.Errorf("action execution failed: %w", err)
			}
			return outcome, nil
		})
		if err != nil {
			return nil, err
		}
		if x.setupErr != nil {
			return &pb.ExecuteActionResponse{Error: x.setupErr.Error()}, nil
		}
		return &pb.ExecuteActionResponse{Outcomes: x.outcomes, Exploration: x.status}, nil
	}
	if err := runtimeCtx.SetSchedule(schedule); err != nil {
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}
	self, err := s.performer(cached, runtimeCtx, req.PerformerSymbolId)
	if err != nil {
		trace, dropped := s.traceToProto(runtimeCtx, cached, traceRecorder)
		return &pb.ExecuteActionResponse{Error: err.Error(), Trace: trace, TraceDropped: dropped}, nil
	}
	events, err := eventMessages(cached, runtimeCtx, action, req.Events, self)
	if err != nil {
		trace, dropped := s.traceToProto(runtimeCtx, cached, traceRecorder)
		return &pb.ExecuteActionResponse{Error: err.Error(), Trace: trace, TraceDropped: dropped}, nil
	}

	// Execute action with the supplied inputs
	ran, _, err := performOn(ctx, s, runtimeCtx, analysis.Auto(), req.ActionSymbolId, func(rt *runtime.Context) (actionRun, error) {
		return opts.runAction(rt, action, self, inputs, events)
	}, func(ran actionRun, err error) analysis.Answer { return heldAnswer(ran.outputs, err) })
	if gone := callerGone(ctx, err); gone != nil {
		return nil, gone
	}
	// The choices the run made are reported with its outcome, failed or not: a
	// failure may hang on the order taken.
	diags := s.filterDiagnosticCapabilities(RunNoteDiagnosticsToProto(runtimeCtx.Notes(), cached))
	trace, dropped := s.traceToProto(runtimeCtx, cached, traceRecorder)
	if err != nil {
		return &pb.ExecuteActionResponse{
			Error:        fmt.Sprintf("action execution failed: %v", err),
			Diagnostics:  diags,
			FinalTime:    s.finalTime(runtimeCtx),
			Trace:        trace,
			TraceDropped: dropped,
		}, nil
	}

	return &pb.ExecuteActionResponse{
		Outputs:             s.valuesToProto(runtimeCtx, ran.outputs, cached),
		Diagnostics:         diags,
		FinalTime:           s.finalTime(runtimeCtx),
		PerformerAttributes: s.valuesToProto(runtimeCtx, ran.performer, cached),
		OrderDependent:      s.orderDependent(runtimeCtx, ran.outputs),
		Trace:               trace,
		TraceDropped:        dropped,
	}, nil
}

// eventMessages builds the messages ExecuteAction's events post to self, in
// order: a signal definition's message where the name resolves to one, qualified
// or from action's namespaces, else one matched by name alone, as the REPL's
// %send sends an undeclared signal.
func eventMessages(cached *CachedModel, rt *runtime.Context, action *symbols.Symbol, events []string, self *runtime.Instance) ([]runtime.Message, error) {
	messages := make([]runtime.Message, 0, len(events))
	for _, event := range events {
		sym := resolveEvent(cached.LookupNamedMember, action, event)
		if sym == nil {
			messages = append(messages, runtime.NamedSignalMessage(event, self))
			continue
		}
		msg, err := rt.SignalMessage(sym, nil, self)
		if err != nil {
			return nil, fmt.Errorf("event %s: %w", event, err)
		}
		messages = append(messages, msg)
	}
	return messages, nil
}

// orderDependent is, for each value an unresolved choice point of the run
// touches, how many do, under the order_dependence capability.
func (s *Service) orderDependent(runtimeCtx *runtime.Context, values map[string]runtime.Value) map[string]int32 {
	if !s.capabilities.has(CapabilityOrderDependence) {
		return nil
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	var out map[string]int32
	for name, n := range runtimeCtx.OrderDependentAmong(names) {
		if out == nil {
			out = make(map[string]int32)
		}
		out[name] = int32(n) // #nosec G115 -- choice points per run are bounded by the depth budget
	}
	return out
}

// finalTime is the run's clock when it ended, under the final_time capability.
func (s *Service) finalTime(runtimeCtx *runtime.Context) float64 {
	if !s.capabilities.has(CapabilityFinalTime) {
		return 0
	}
	return runtimeCtx.Clock().Now()
}

// performer is the object a request's behavior is performed by, made on rt: the
// part/usage it named or the one a declaration-rooted path reaches; none when unnamed.
func (s *Service) performer(cached *CachedModel, rt *runtime.Context, symbolID string) (*runtime.Instance, error) {
	v := &verifyContext{service: s, cached: cached, runtime: rt, release: releaseNothing}
	return v.performer(symbolID)
}

// ExecuteState executes a state machine
func (s *Service) ExecuteState(ctx context.Context, req *pb.ExecuteStateRequest) (*pb.ExecuteStateResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	schedule, err := s.schedulePolicy(req.Schedule)
	if err != nil {
		return nil, err
	}
	_, explores := schedule.Exploration()
	if req.Trace && explores {
		return nil, statusError(connect.CodeInvalidArgument, "state traces are unavailable under an explore schedule")
	}
	if req.Trace {
		if err := s.requireCapability(CapabilityStateTrace); err != nil {
			return nil, err
		}
	}
	if req.PerformerSymbolId != "" {
		if err := s.requireCapability(CapabilityPerformer); err != nil {
			return nil, err
		}
	}
	opts, err := readRunOptions(req.Advance, req.Seed, req.Draws, req.ClockStep)
	if err != nil {
		return nil, err
	}

	// Lookup cached model
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}

	// An inherited state machine is named by the subtype too (Sub::inherited).
	syms := cached.LookupDeclaredMember(req.StateMachineSymbolId)
	if len(syms) == 0 {
		return &pb.ExecuteStateResponse{
			Error: fmt.Sprintf("state machine not found: %s", req.StateMachineSymbolId),
		}, nil
	}
	stateMachine := syms[0]

	if explores {
		x, err := s.exploreWith(ctx, req.StateMachineSymbolId, schedule, analysis.Auto(), cached, opts, func(rt *runtime.Context) (runtime.Outcome, error) {
			self, err := s.performer(cached, rt, req.PerformerSymbolId)
			if err != nil {
				return runtime.Outcome{}, err
			}
			return opts.stateOutcome(rt, stateMachine, self, req.Events)
		})
		if err != nil {
			return nil, err
		}
		if x.setupErr != nil {
			return &pb.ExecuteStateResponse{Error: x.setupErr.Error()}, nil
		}
		return &pb.ExecuteStateResponse{Outcomes: x.outcomes, Exploration: x.status}, nil
	}

	runtimeCtx, release := s.newRuntime(ctx, cached)
	defer release()
	opts.apply(runtimeCtx)
	if err := runtimeCtx.SetSchedule(schedule); err != nil {
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}
	var traceRecorder *runtime.TraceRecorder
	if req.Trace {
		traceRecorder = runtime.NewEventRecorder(s.maxHeldEvents)
		runtimeCtx.SetTrace(traceRecorder)
	}
	self, err := s.performer(cached, runtimeCtx, req.PerformerSymbolId)
	if err != nil {
		trace, dropped := s.traceToProto(runtimeCtx, cached, traceRecorder)
		return &pb.ExecuteStateResponse{Error: err.Error(), Trace: trace, TraceDropped: dropped}, nil
	}

	// The final context is the outcome an exploration compares: the machine's own
	// data and, under `this.`, the performer's attributes.
	ran, _, err := performOn(ctx, s, runtimeCtx, analysis.Auto(), req.StateMachineSymbolId, func(rt *runtime.Context) (stateRun, error) {
		outcome, err := opts.stateOutcome(rt, stateMachine, self, req.Events)
		return stateRun{final: outcome.Outputs, visited: outcome.StateVisits}, err
	}, func(ran stateRun, err error) analysis.Answer { return heldAnswer(ran.final, err) })
	if gone := callerGone(ctx, err); gone != nil {
		return nil, gone
	}
	finalContext, statesVisited := ran.final, ran.visited
	diags := s.filterDiagnosticCapabilities(RunNoteDiagnosticsToProto(runtimeCtx.Notes(), cached))
	trace, dropped := s.traceToProto(runtimeCtx, cached, traceRecorder)
	if err != nil {
		return &pb.ExecuteStateResponse{
			Error:        fmt.Sprintf("state machine execution failed: %v", err),
			Diagnostics:  diags,
			FinalTime:    s.finalTime(runtimeCtx),
			Trace:        trace,
			TraceDropped: dropped,
		}, nil
	}

	// Convert final context to protobuf
	pbContext := make(map[string]*pb.Value)
	for name, val := range finalContext {
		pbContext[name] = s.valueToProto(runtimeCtx, val, cached)
	}

	return &pb.ExecuteStateResponse{
		StatesVisited:  statesVisited,
		FinalContext:   pbContext,
		Diagnostics:    diags,
		FinalTime:      s.finalTime(runtimeCtx),
		Trace:          trace,
		TraceDropped:   dropped,
		OrderDependent: s.orderDependent(runtimeCtx, finalContext),
	}, nil
}

func (s *Service) traceToProto(rt *runtime.Context, cached *CachedModel, recorder *runtime.TraceRecorder) ([]*pb.DocumentEvent, int32) {
	if recorder == nil {
		return nil, 0
	}
	events := queryexec.EventsFromTrace(rt, recorder.Records())
	trace := make([]*pb.DocumentEvent, len(events))
	qctx := queryexec.Context{Index: cached.Index, Model: rt.Semantics()}
	for i, event := range events {
		trace[i] = documentEvent(qctx, event)
		if _, value, ok := event.Assigned(); ok {
			trace[i].Value = s.valueToProto(rt, value, cached)
		}
	}
	dropped, _ := recorder.Dropped()
	return trace, traceDroppedCountToInt32(int64(dropped))
}

func traceDroppedCountToInt32(dropped int64) int32 {
	if dropped < 0 {
		return 0
	}
	if dropped > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(dropped)
}

// buildParseResponse constructs ParseFileResponse from cached model
func (s *Service) buildParseResponse(modelHash string, model *CachedModel) *pb.ParseFileResponse {
	return &pb.ParseFileResponse{
		ModelHash:   modelHash,
		Root:        s.rootSymbol(model, model.Primary()),
		Diagnostics: s.modelDiagnostics(model),
	}
}

// rootSymbol is one document's root namespace: the index's own root symbol for
// it, else the document's root scope described as one, which is what a document
// declaring no root symbol has.
func (s *Service) rootSymbol(model *CachedModel, doc *CachedDocument) *pb.SymbolInfo {
	if doc.Root == nil {
		return nil
	}
	rootScope := model.Index.DocumentRoot(doc.Source.Name())
	return s.symbolInfoToProto(symbolfacts.Root(model.SymbolContext(), rootScope), model.Index)
}

// modelKey hashes a model's cache key as its fields arrive, so no copy of the
// source text is built to be hashed.
type modelKey struct {
	hash  hash.Hash
	chunk [4096]byte
}

func newModelKey() *modelKey { return &modelKey{hash: sha256.New()} }

func (k *modelKey) format(layout string, args ...any) {
	fmt.Fprintf(k.hash, layout, args...)
}

// field writes one length-delimited field.
func (k *modelKey) field(text string) {
	k.format("\x00%d\x00", len(text))
	for len(text) > 0 {
		n := copy(k.chunk[:], text)
		k.hash.Write(k.chunk[:n])
		text = text[n:]
	}
}

// sum is the key in hexadecimal.
func (k *modelKey) sum() string { return hex.EncodeToString(k.hash.Sum(nil)) }

// resolveEvent finds the definition an event name denotes: as written, else as
// each namespace enclosing action sees it, innermost first; nil for none.
func resolveEvent(lookup func(string) []*symbols.Symbol, action *symbols.Symbol, event string) *symbols.Symbol {
	if syms := lookup(event); len(syms) > 0 {
		return syms[0]
	}
	for owner := action.Owner(); owner != nil; owner = owner.Owner() {
		if syms := lookup(symbols.FQNOf(owner) + "::" + event); len(syms) > 0 {
			return syms[0]
		}
	}
	return nil
}

// looksUpSymbolByName reports whether the request reads its symbol as a qualified name alone, which no element id
// answers; one stating no kind reads a name first and then an id, with resolve_name or without.
func (s *Service) looksUpSymbolByName(req *pb.GetSymbolRequest) bool {
	return s.capabilities.has(CapabilitySymbolLookupKind) && req.Lookup == pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME
}

// looksUpSymbolByID reports whether req reads its symbol_id as an element id alone.
func (s *Service) looksUpSymbolByID(req *pb.GetSymbolRequest) bool {
	return s.capabilities.has(CapabilitySymbolLookupKind) && req.Lookup == pb.LookupKind_LOOKUP_KIND_ELEMENT_ID
}

// lookupSymbol finds what a GetSymbol request names, as the kind it states or name first.
func (s *Service) lookupSymbol(cached *CachedModel, req *pb.GetSymbolRequest) []*symbols.Symbol {
	if s.capabilities.has(CapabilitySymbolLookupKind) {
		switch req.Lookup {
		case pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME:
			return cached.ResolveQualifiedName(req.SymbolId)
		case pb.LookupKind_LOOKUP_KIND_ELEMENT_ID:
			return cached.LookupElementID(req.SymbolId)
		}
	}
	if req.ResolveName && s.capabilities.has(CapabilitySymbolNameResolution) {
		return cached.ResolveName(req.SymbolId)
	}
	return cached.LookupSymbol(req.SymbolId)
}
