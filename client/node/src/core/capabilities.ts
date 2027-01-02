// What a connected service can do. A client asks by capability name, never by
// version: the service does not answer UNIMPLEMENTED for a capability it lacks,
// so the advertised list is the only reliable answer.

import { OpenSysMLError } from "./errors.js";
import { PLATFORM_PACKAGE_PREFIX } from "./package.js";

/** Static type facts on a symbol: `typeInfo`, `multiplicity`, `specializations`. */
export const CAPABILITY_TYPE_FACTS = "type_facts";
/** Populated `SymbolInfo.attributes`. */
export const CAPABILITY_SYMBOL_ATTRIBUTES = "symbol_attributes";
/** Populated `SymbolInfo.members`: every member, own and inherited, with its provenance. */
export const CAPABILITY_SYMBOL_MEMBERS = "symbol_members";
/** `GetSymbolRequest.memberOf` honoured: a feature's direction stated relative to the type it is read as a member of. */
export const CAPABILITY_SYMBOL_MEMBER_DIRECTION = "symbol_member_direction";
/** `GetSymbolRequest.resolveName` honoured; without it every id is read as one the service reported. */
export const CAPABILITY_SYMBOL_NAME_RESOLUTION = "symbol_name_resolution";
/** Populated `SymbolInfo.annotating_metadata_ids`: the metadata usages annotating a symbol. */
export const CAPABILITY_SYMBOL_ANNOTATING_METADATA = "symbol_annotating_metadata";
export const CAPABILITY_SYMBOL_WRITTEN_FACTS = "symbol_written_facts";
/** The `lookup` of `GetSymbolRequest` and `GetElementPropertiesRequest` honoured: a name read only as a name, an id only as an id. */
export const CAPABILITY_SYMBOL_LOOKUP_KIND = "symbol_lookup_kind";
/** The `GetElementProperties` RPC: an element's metamodel properties by their specification names. */
export const CAPABILITY_ELEMENT_PROPERTIES = "element_properties";
/** The `InvokeElementOperation` RPC: a metamodel operation evaluated on an element by its specification name. */
export const CAPABILITY_ELEMENT_OPERATIONS = "element_operations";
/** `properties` and `all_supertypes` of `GetSymbolRequest` honoured: derived reads answered with the symbol. */
export const CAPABILITY_SYMBOL_DERIVED_READS = "symbol_derived_reads";
/** The `include_implied` of `GetElementPropertiesRequest` honoured: implied relationships read as elements. */
export const CAPABILITY_ELEMENT_PROPERTIES_IMPLIED = "element_properties_implied";
/** `unit_system` honoured on EvaluateCalc, ExecuteAction and RunAnalysis: every computed quantity reported in the unit system named. */
export const CAPABILITY_UNIT_SYSTEM = "unit_system";
/** `RunDocumentQueryRequest.inline_query`: a query expression run in place of a named query. */
export const CAPABILITY_INLINE_DOCUMENT_QUERY = "inline_document_query";
/** The `InstancePaths` RPC, and `Instance.reached_by` on every instantiated object. */
export const CAPABILITY_INSTANCE_PATHS = "instance_paths";
export const CAPABILITY_INSTANCE_FETCH = "instance_fetch";
export const CAPABILITY_GRAPH_CUTOFF_WARNINGS = "graph_cutoff_warnings";
export const CAPABILITY_USER_LIBRARY = "user_library";
/** Evaluating an expression against an instantiated subject. */
export const CAPABILITY_EVALUATE_SUBJECT = "evaluate_subject";
/** An object's values as `Instance.feature_values`. */
export const CAPABILITY_FEATURE_VALUES = "feature_values";
/** An enumeration literal as `Value.enum_literal`. */
export const CAPABILITY_ENUM_VALUES = "enum_values";
/** A valueless feature of a value type as `Value.unset`. */
export const CAPABILITY_UNSET_VALUE = "unset_value";
/** A complex number as `Value.complex`, rather than an unsupported null. */
export const CAPABILITY_COMPLEX_VALUES = "complex_values";
/** An array, a vector and a vector quantity as their own arms, rather than unsupported nulls. */
export const CAPABILITY_STRUCTURED_VALUES = "structured_values";
/** A bare measurement unit (`SI::m`, `m / s`) as `Value.measurement_ref`, rather than an unsupported null. */
export const CAPABILITY_MEASUREMENT_REFS = "measurement_refs";
/** A calc held as a value as `Value.function`, named by its declaration, rather than an unsupported null. */
export const CAPABILITY_FUNCTION_VALUES = "function_values";
/** The unbounded value `*` as `Value.infinity`, rather than an unsupported null. */
export const CAPABILITY_INFINITY_VALUE = "infinity_value";
/** `Diagnostic.code` is populated, so an empty code is a finding none was assigned. */
export const CAPABILITY_DIAGNOSTIC_CODES = "diagnostic_codes";
/** A unique, unordered collection (a `Collections::Set`'s elements) as `Value.set`, rather than an unsupported null. */
export const CAPABILITY_SET_VALUES = "set_values";
/** A tensor quantity of any rank as `Value.tensor_quantity`, rather than an unsupported null. */
export const CAPABILITY_TENSOR_VALUES = "tensor_values";
/** An element reflected on (`x meta T`, the last of `x.metadata`) as `Value.metaobject`, rather than an unsupported null. */
export const CAPABILITY_METAOBJECT_VALUES = "metaobject_values";
/** `finalTime` on an execution response: the run's simulation clock when it ended, in seconds. */
export const CAPABILITY_FINAL_TIME = "final_time";
/** `orderDependent` on an execution response and a feature value, and `orderDependent`/`independent`
 * on a choice-point diagnostic: what a run's values stand only up to. */
export const CAPABILITY_ORDER_DEPENDENCE = "order_dependence";
/** `ParseFileRequest.language`, which declares the language of inline content. */
export const CAPABILITY_INLINE_LANGUAGE = "inline_language";
/** A model in a graph format through `ParseFile` and `ParseSources`: inline content whose language
 * is `api-json` or `ttl`, and a `.ttl` or `.turtle` path. */
export const CAPABILITY_PARSE_GRAPH_FORMATS = "parse_graph_formats";
/** `ParseFileRequest.strict_conformance`. */
export const CAPABILITY_STRICT_CONFORMANCE = "strict_conformance";
/** The `Convert` RPC. */
export const CAPABILITY_CONVERT = "convert";
/** The `Migrate` RPC, which migrates a SysML v1 model. */
export const CAPABILITY_MIGRATE = "migrate";
/**
 * `MigrateRequest.project_id`: the migrated model bound to a repository project, with each v1
 * `xmi:id` written as its declaration's identity; a service without it ignores the field.
 */
export const CAPABILITY_MIGRATE_PROJECT_ID = "migrate_project_id";
/** The verification RPCs. */
export const CAPABILITY_VERIFICATION = "verification";
/** The `question` field of the verification RPCs. */
export const CAPABILITY_VERIFICATION_QUESTIONS = "verification_questions";
/** `arguments` and `named_arguments` on VerifyConstraint and VerifyRequirement. */
export const CAPABILITY_VERIFICATION_ARGUMENTS = "verification_arguments";
/** `notes` on every Verdict; a service without it answers with none. */
export const CAPABILITY_VERDICT_NOTES = "verdict_notes";
/** The `Query` RPC. */
export const CAPABILITY_QUERY = "query";
export const CAPABILITY_QUERY_RESULT_VIEW = "query_result_view";
/** `orderBy` on `Query`; a service without it would ignore the field. */
export const CAPABILITY_QUERY_ORDER_BY = "query_order_by";
/** `QueryRequest.oslcQuery`: a query written as OSLC Query 3.0 parameter text, in place of the standard's Query object. */
export const CAPABILITY_OSLC_QUERY = "oslc_query";
/** The `RunDocumentQuery` RPC. */
export const CAPABILITY_DOCUMENT_QUERY = "document_query";
/** The `RenderDocument` RPC. */
export const CAPABILITY_RENDER_DOCUMENT = "render_document";
/** `form` on `RenderDocumentRequest` asking for HTML rather than Markdown. */
export const CAPABILITY_RENDER_DOCUMENT_HTML = "render_document_html";
/** `form` on `RenderDocumentRequest` asking for AsciiDoc, answered in `asciidoc`. */
export const CAPABILITY_RENDER_DOCUMENT_ASCIIDOC = "render_document_asciidoc";
/** The `RenderView` RPC, returning typed diagram data. */
export const CAPABILITY_RENDER_VIEW = "render_view";
/** `form` and the writer options on `RenderViewRequest`, answered in `text`. */
export const CAPABILITY_RENDER_VIEW_FORM = "render_view_form";
/** `roles` on `RenderViewRequest`: the actors and subjects cases have alike drawn as one node. */
export const CAPABILITY_RENDER_VIEW_ROLES = "render_view_roles";
/** `shape` on a rendered node carries its notation outline without parsing a written form. */
export const CAPABILITY_RENDER_NODE_SHAPE = "render_node_shape";
/** The `ExportGraphs` RPC, exporting a behavior's lowered graph as `graphs:1` JSON. */
export const CAPABILITY_EXPORT_GRAPHS = "export_graphs";
export const CAPABILITY_IMPORT_DATA = "import_data";
/** The service imports an edited draw.io file of a view (`ImportDiagram`). */
export const CAPABILITY_IMPORT_DIAGRAM = "import_diagram";
/** `ImportDiagram` honours `structure`: the file authors the model, its drawn shapes and lines declared and its deleted cells' elements deleted. */
export const CAPABILITY_IMPORT_DIAGRAM_STRUCTURE = "import_diagram_structure";
export const CAPABILITY_COMPARE_RESULTS = "compare_results";

/** The `CheckBehavior` RPC, searching every schedule of a behavior for violations and divergent values. */
export const CAPABILITY_CHECK = "check";
/** What the body of a verification case answered, as `verification_verdicts`. */
export const CAPABILITY_VERIFICATION_VERDICTS = "verification_verdicts";
/** `RunAnalysisResponse.evaluations`: each call the run made to a calc held as a value, such as a trade study's evaluation of every alternative. */
export const CAPABILITY_CASE_EVALUATIONS = "case_evaluations";
/** The `ApplyEdits` RPC. */
export const CAPABILITY_APPLY_EDITS = "apply_edits";
/** Source-preserving add-member and delete authoring operations. */
export const CAPABILITY_AUTHORING = "authoring";
/** The `ApplyEdits` `add_connection` operation. */
export const CAPABILITY_CONNECTION_AUTHORING = "connection_authoring";
/** The `ApplyEdits` `add_satisfy` operation. */
export const CAPABILITY_SATISFY_AUTHORING = "satisfy_authoring";
/** The `ApplyEdits` `add_requirement_constraint` operation. */
export const CAPABILITY_REQUIREMENT_CONSTRAINT_AUTHORING = "requirement_constraint_authoring";
/** The `ApplyEdits` `add_transition` operation. */
export const CAPABILITY_TRANSITION_AUTHORING = "transition_authoring";
/** The `ApplyEdits` `add_verify` operation and anonymous objectives. */
export const CAPABILITY_VERIFICATION_OBJECTIVE_AUTHORING = "verification_objective_authoring";
/** The `ApplyEdits` `add_metadata` operation. */
export const CAPABILITY_METADATA_AUTHORING = "metadata_authoring";
/** `ApplyEdits` metadata prefixes. */
export const CAPABILITY_METADATA_PREFIX_AUTHORING = "metadata_prefix_authoring";
/** `ApplyEdits` can add `first`/`then` action sequencing members. */
export const CAPABILITY_SEQUENCE_AUTHORING = "sequence_authoring";
/** `ApplyEdits` can add action-body statements and succession source multiplicities. */
export const CAPABILITY_ACTION_BODY_STATEMENT_AUTHORING = "action_body_statement_authoring";
/** The `ApplyEdits` `add_import` operation. */
export const CAPABILITY_IMPORT_AUTHORING = "import_authoring";
/** The `ApplyEdits` `add_documentation` operation and `AddMemberEdit.doc`. */
export const CAPABILITY_DOCUMENTATION_AUTHORING = "documentation_authoring";
/** The `ApplyEdits` `add_comment` and `add_note` operations. */
export const CAPABILITY_COMMENT_AUTHORING = "comment_authoring";
/** The additional `AddMemberEdit` modifiers and `ref`/`return` kinds. */
export const CAPABILITY_MEMBER_MODIFIERS = "member_modifiers";
/** `ApplyEdits` adds a directed usage with no kind keyword (`in x : T;`). */
export const CAPABILITY_IMPLICIT_PARAMETERS = "implicit_parameters";
/** Constraint body expressions and asserted constraints in `ApplyEdits`. */
export const CAPABILITY_CONSTRAINT_BODY_AUTHORING = "constraint_body_authoring";
/** State behavior member kinds in `ApplyEdits`. */
export const CAPABILITY_STATE_ACTION_AUTHORING = "state_action_authoring";
/** `ApplyEdits` edits a model of several documents as one batch and answers each edited document by name in `documents`. Not used by this version; see the README. */
export const CAPABILITY_EDIT_DOCUMENTS = "edit_documents";
/** `ParseSources`, parsing several named documents as one model. */
export const CAPABILITY_PARSE_SOURCES = "parse_sources";
/** The `schedule` field of the execution requests, naming the scheduling policy. */
export const CAPABILITY_SCHEDULE = "schedule";
/** The `explore` scheduling policy, answering with every `outcomes` entry and an `exploration` status. */
export const CAPABILITY_SCHEDULE_EXPLORE = "schedule_explore";
/** `performerSymbolId` on the action and state requests: the object the behavior runs on, a declaration or a path from one into its parts. */
export const CAPABILITY_PERFORMER = "performer";
/** `trace` on `ExecuteStateRequest`, returning documented events from one run. */
export const CAPABILITY_STATE_TRACE = "state_trace";
/** `trace` on `ExecuteActionRequest`, returning the run's token steps, waits, accepts, decisions and assignments. */
export const CAPABILITY_ACTION_TRACE = "action_trace";
/** The `ListEngines` RPC, the `engine` field selecting an analysis engine, and `engine`, `strength` and `bounds` on the answers. */
export const CAPABILITY_ENGINES = "engines";
export const CAPABILITY_ENGINES_EXTERNAL = "engines_external";
/** A model-level result the model leaves open as `Value.undetermined`, read as an `undetermined` value. */
export const CAPABILITY_UNDETERMINED_VALUE = "undetermined_value";

/** `Value.coordinate_frame` and `Value.coordinate_transformation`; without it each is an unsupported null. */
export const CAPABILITY_COORDINATE_FRAME_VALUES = "coordinate_frame_values";
/** An Integer beyond int64 as `Value.bigIntValue`, `Quantity.bigIntMagnitude` and `DocumentValue.bigIntValue`; a service without it reads one sent to it as null. */
export const CAPABILITY_BIG_INT_VALUES = "big_int_values";
/** An exact Rational no double holds as `Value.rationalValue`, `Quantity.rationalMagnitude` and `DocumentValue.rationalValue`; a service without it reads one sent to it as null. */
export const CAPABILITY_RATIONAL_VALUES = "rational_values";
/** `ConvertRequest.documents`: a model converted with only the named documents written, the references into the others linked by id. */
export const CAPABILITY_CONVERT_DOCUMENTS = "convert_documents";
/** `ConvertRequest.compact`, `omitDerived` and `keepDerived`: api-json written as the compact document (an id table and handles), optionally without derived properties. */
export const CAPABILITY_CONVERT_COMPACT = "convert_compact";
/** The standard-library name table outside API JSON's element array. */
export const CAPABILITY_CONVERT_LIBRARY_REFERENCES = "convert_library_references";
/** Opt-in ownerless library stubs for legacy API JSON readers. */
export const CAPABILITY_CONVERT_LIBRARY_STUBS = "convert_library_stubs";
/** `ConvertRequest.inheritedMembers`: api-json written with the derived lists that repeat each Namespace's and Type's inherited and imported members; a service without it always writes them. */
export const CAPABILITY_CONVERT_INHERITED_MEMBERS = "convert_inherited_members";
/** `ConvertRequest.includeCheckDiagnostics`: the semantic check's diagnostics, each with its own severity, reported alongside the converted output. */
export const CAPABILITY_CONVERT_CHECK_DIAGNOSTICS = "convert_check_diagnostics";
/** `ConvertRequest.projection`: api-json written for only the elements named by qualified name, metaclass or annotation type. */
export const CAPABILITY_CONVERT_PROJECTION = "convert_projection";
/** `ParseSourcesRequest.baseModelHash` and `ParseSourcesResponse.affected`: the documents whose results may differ from the base model's, so a client re-reads only those after an edit. */
export const CAPABILITY_PARSE_SOURCES_AFFECTED = "parse_sources_affected";
/** `ParseSourcesRequest.keep`: answer a parse without keeping the model, so a transient union cannot evict one the caller holds. */
export const CAPABILITY_PARSE_SOURCES_KEEP = "parse_sources_keep";
/** `RenderDocumentResponse.fileName`: the file a rendered set writes the document to, which the other documents' links to it name. */
export const CAPABILITY_RENDER_DOCUMENT_FILE_NAME = "render_document_file_name";

/**
 * Orders capability names by code unit, the order the service reports them in.
 * Locale-aware collation ignores the underscores that separate their words.
 */
export function byCodeUnit(a: string, b: string): number {
  if (a < b) {
    return -1;
  }
  return a > b ? 1 : 0;
}

/** Self-description of the service a connection talks to. */
export class ServerInfo {
  /** Version the service reports. Informational only; empty when unanswered. */
  readonly version: string;
  readonly capabilities: ReadonlySet<string>;
  /** Whether the service answered the handshake; false means it predates `GetServerInfo`. */
  readonly answered: boolean;
  readonly userLibraryConfigured: boolean;
  /** Where the service came from: the binary this client started, or the address it dialled. */
  readonly origin: string;

  constructor(init: {
    version: string;
    capabilities: Iterable<string>;
    answered: boolean;
    userLibraryConfigured?: boolean;
    origin: string;
  }) {
    this.version = init.version;
    this.capabilities = new Set(init.capabilities);
    this.answered = init.answered;
    this.userLibraryConfigured = init.userLibraryConfigured ?? false;
    this.origin = init.origin;
  }

  has(capability: string): boolean {
    return this.capabilities.has(capability);
  }

  /** Whether the service is configured to serve external execution engines. */
  get servesExternalEngines(): boolean {
    return this.has(CAPABILITY_ENGINES_EXTERNAL);
  }

  /** One-line description of the service, for an error message. */
  describe(): string {
    if (!this.answered) {
      return `${this.origin} (version unknown: too old to answer GetServerInfo, so it predates every capability)`;
    }
    const reported =
      [...this.capabilities].sort(byCodeUnit).join(", ") || "none";
    const version = this.version === "" ? "unknown" : this.version;
    return `${this.origin} (version ${version}, capabilities: ${reported})`;
  }
}

/** The connected service does not report a capability the operation requires. */
export class MissingCapabilityError extends OpenSysMLError {
  readonly capability: string;
  readonly info: ServerInfo;

  constructor(capability: string, info: ServerInfo, remedy: string) {
    super(
      `the sysml-grpc service does not support the ${JSON.stringify(capability)} capability, ` +
        `which this operation requires.\n  service: ${info.describe()}\n  fix:     ${remedy}`,
    );
    this.capability = capability;
    this.info = info;
  }
}

/** Throws unless the service reports `capability`. */
export function requireCapability(
  info: ServerInfo,
  capability: string,
  remedy: string,
): void {
  if (!info.has(capability)) {
    throw new MissingCapabilityError(capability, info, remedy);
  }
}

/** Remedy text for a service that lacks `capability`, naming both routes to one that has it. */
export function upgradeRemedy(capability: string): string {
  return (
    `run a sysml-grpc whose GetServerInfo reports ${JSON.stringify(capability)}: install a ` +
    `newer ${PLATFORM_PACKAGE_PREFIX}<platform> package, point $OPENSYSML_BINARY at a build that ` +
    `has it, or start one yourself and connect to its address`
  );
}

/**
 * Why `info` is not the service that was asked for, or undefined when it is. A
 * release is compared as an exact tag: a build that cannot be shown to be the
 * one asked for is a mismatch.
 */
export function mismatchReason(
  info: ServerInfo,
  options: { version?: string; capabilities?: Iterable<string> } = {},
): string | undefined {
  const reasons: string[] = [];
  if (options.version !== undefined) {
    if (!info.answered) {
      reasons.push(
        `it did not answer GetServerInfo, so it cannot be shown to be the ${options.version} ` +
          `that was asked for`,
      );
    } else if (info.version !== options.version) {
      reasons.push(
        `it reports version ${info.version === "" ? "unknown" : info.version}, but ` +
          `${options.version} was asked for`,
      );
    }
  }
  const missing = [...(options.capabilities ?? [])].filter((capability) => !info.has(capability));
  missing.sort(byCodeUnit);
  if (missing.length > 0) {
    const named = missing.map((capability) => JSON.stringify(capability)).join(", ");
    const noun = missing.length > 1 ? "capabilities" : "capability";
    reasons.push(`it does not report the ${named} ${noun} this client requires`);
  }
  return reasons.length === 0 ? undefined : reasons.join("; ");
}

/**
 * The UNIMPLEMENTED translator for a call whose capabilities were checked
 * before it was sent: a refusal the service still answers with is mapped back
 * to the capability it names — the first one present in its message — rather
 * than arriving as a generic unsupported-operation error.
 */
export function capabilityRefusal(
  info: ServerInfo,
  capabilities: readonly string[],
): ((details: string) => MissingCapabilityError) | undefined {
  if (capabilities.length === 0) {
    return undefined;
  }
  return (details) => {
    const capability = capabilities.find((name) => details.includes(name)) ?? capabilities[0];
    return new MissingCapabilityError(capability, info, upgradeRemedy(capability));
  };
}

/** The `RunRuns` RPC: an action or a Monte Carlo case run repeatedly, the runs tabled. */
export const CAPABILITY_RUNS = "runs";

/** The `SelfCheck` RPC: the reflective SysMLValidation check of every element. */
export const CAPABILITY_SELF_CHECK = "self_check";

/** The `RecordRun` RPC: runs of an analysis case recorded into the model. */
export const CAPABILITY_RECORD_RUN = "record_run";
