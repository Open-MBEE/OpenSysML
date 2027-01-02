package org.openmbee.opensysml;

import java.util.Objects;
import java.util.Set;
import java.util.TreeSet;

/**
 * What a running service says it can do.
 *
 * <p>Capability negotiation uses names rather than {@link #serviceVersion()}: the version is
 * informational ({@code "dev"} for an unreleased build) and versions of forks are not comparable.
 */
public final class Capabilities {

  /** {@code SymbolInfo} carries type facts, multiplicity and specializations. */
  public static final String TYPE_FACTS = "type_facts";

  /** The {@code Convert} RPC writes a model back out. */
  public static final String CONVERT = "convert";

  /** The {@code Migrate} RPC migrates a SysML v1 model to v2, accounting for every element. */
  public static final String MIGRATE = "migrate";

  /**
   * {@code Migrate} binds the model to a repository project and writes each v1 {@code xmi:id} as
   * its declaration's identity; a service without it ignores the project id.
   */
  public static final String MIGRATE_PROJECT_ID = "migrate_project_id";

  /** The verification RPCs answer whether constraints and requirements hold. */
  public static final String VERIFICATION = "verification";

  /** A verification, satisfaction or analysis response carries what a case body answered. */
  public static final String VERIFICATION_VERDICTS = "verification_verdicts";

  /** The verification RPCs answer {@code holds} and {@code satisfiable} questions, reporting a verdict's status and witness. */
  public static final String VERIFICATION_QUESTIONS = "verification_questions";

  /** Every {@code Verdict} carries {@code notes}: what a solver's answer assumes and what it leaves uncovered. A service without it answers with none. */
  public static final String VERDICT_NOTES = "verdict_notes";

  /** {@code VerifyConstraint} and {@code VerifyRequirement} bind {@code arguments} and {@code named_arguments} to the element's {@code in} parameters. */
  public static final String VERIFICATION_ARGUMENTS = "verification_arguments";

  /** An analysis response carries each call the run made to a calc held as a value, such as a trade study's evaluation of every alternative. */
  public static final String CASE_EVALUATIONS = "case_evaluations";

  /** The {@code Query} RPC evaluates a SysML v2 API and Services Query. */
  public static final String QUERY = "query";

  /** {@code Query.orderBy} sorts the matched elements; a service without it would ignore it. */
  public static final String QUERY_ORDER_BY = "query_order_by";

  /** The {@code Query} RPC evaluates OSLC Query text. */
  public static final String OSLC_QUERY = "oslc_query";

  /** An enumeration literal travels as itself rather than as a null. */
  public static final String ENUM_VALUES = "enum_values";

  /** {@code Evaluate} honours a subject symbol instead of ignoring it. */
  public static final String EVALUATE_SUBJECT = "evaluate_subject";

  /** A valueless feature of a value type is reported as unset. */
  public static final String UNSET_VALUE = "unset_value";

  /** A model-level result the model leaves open travels as itself rather than as an unsupported null. */
  public static final String UNDETERMINED_VALUE = "undetermined_value";

  /**
   * A coordinate frame and a coordinate transformation travel as themselves rather than as
   * unsupported nulls.
   */
  public static final String COORDINATE_FRAME_VALUES = "coordinate_frame_values";

  /** An Integer beyond int64 travels as {@code big_int_value} rather than as an unsupported null. */
  public static final String BIG_INT_VALUES = "big_int_values";

  /**
   * An exact Rational no double holds travels as {@code rational_value} rather than as an
   * unsupported null.
   */
  public static final String RATIONAL_VALUES = "rational_values";

  /** A model converts with only the documents {@code documents} names written, the rest linked by id. */
  public static final String CONVERT_DOCUMENTS = "convert_documents";

  /** api-json converts as the compact document, optionally without derived properties. */
  public static final String CONVERT_COMPACT = "convert_compact";

  /** api-json names its standard-library references outside the element array. */
  public static final String CONVERT_LIBRARY_REFERENCES = "convert_library_references";

  /** api-json restores the ownerless library stubs of releases before 0.11.0 when asked. */
  public static final String CONVERT_LIBRARY_STUBS = "convert_library_stubs";

  /** api-json writes the inherited member lists of every Namespace and Type when asked. */
  public static final String CONVERT_INHERITED_MEMBERS = "convert_inherited_members";

  /** Convert reports the semantic check's diagnostics, with their severities, alongside the output. */
  public static final String CONVERT_CHECK_DIAGNOSTICS = "convert_check_diagnostics";

  /** api-json writes only the elements named by qualified name, metaclass or annotation type. */
  public static final String CONVERT_PROJECTION = "convert_projection";

  /** A parse names the documents whose results may differ from those of {@code base_model_hash}. */
  public static final String PARSE_SOURCES_AFFECTED = "parse_sources_affected";

  /** A parse can answer without keeping the model, so a transient union evicts nothing. */
  public static final String PARSE_SOURCES_KEEP = "parse_sources_keep";

  /** A rendered document names the file a rendered set writes it to. */
  public static final String RENDER_DOCUMENT_FILE_NAME = "render_document_file_name";

  /** A complex number travels as itself rather than as an unsupported null. */
  public static final String COMPLEX_VALUES = "complex_values";

  /** An array, a vector and a vector quantity travel as themselves rather than as unsupported nulls. */
  public static final String STRUCTURED_VALUES = "structured_values";

  /** A bare measurement unit ({@code SI::m}, {@code m / s}) travels as itself rather than as an unsupported null. */
  public static final String MEASUREMENT_REFS = "measurement_refs";

  /** A calc held as a value travels as the {@code function} naming its declaration rather than as an unsupported null. */
  public static final String FUNCTION_VALUES = "function_values";

  /** The unbounded value {@code *} travels as itself rather than as an unsupported null. */
  public static final String INFINITY_VALUE = "infinity_value";

  /** {@code Diagnostic.code} is populated, so an empty code is a finding none was assigned. */
  public static final String DIAGNOSTIC_CODES = "diagnostic_codes";

  /** A unique, unordered collection travels as a set rather than as an unsupported null. */
  public static final String SET_VALUES = "set_values";

  /** A tensor of quantities of any rank travels as itself rather than as an unsupported null. */
  public static final String TENSOR_VALUES = "tensor_values";

  /** An element reflected on ({@code x meta T}) travels as a metaobject rather than as an unsupported null. */
  public static final String METAOBJECT_VALUES = "metaobject_values";

  /** The {@code ApplyEdits} RPC edits a parsed model's own source. */
  public static final String APPLY_EDITS = "apply_edits";

  /** {@code SymbolInfo} carries the attributes of a symbol rather than none. */
  public static final String SYMBOL_ATTRIBUTES = "symbol_attributes";

  /** {@code SymbolInfo} carries every member of a symbol, own and inherited, with its provenance. */
  public static final String SYMBOL_MEMBERS = "symbol_members";

  /** {@code GetSymbol} states a feature's direction relative to the type it is read as a member of. */
  public static final String SYMBOL_MEMBER_DIRECTION = "symbol_member_direction";

  /** {@code GetSymbol} resolves a qualified name from the root namespace rather than as a reported id. */
  public static final String SYMBOL_NAME_RESOLUTION = "symbol_name_resolution";

  /** {@code SymbolInfo} names the metadata usages annotating a symbol, {@code about} ones included. */
  public static final String SYMBOL_ANNOTATING_METADATA = "symbol_annotating_metadata";

  /** {@code GetSymbol} and {@code GetElementProperties} read a name only as a name, an id only as an id. */
  public static final String SYMBOL_LOOKUP_KIND = "symbol_lookup_kind";

  /** {@code SymbolInfo}'s written facts: short name, owner, metaclass, flags, value, annotations. */
  public static final String SYMBOL_WRITTEN_FACTS = "symbol_written_facts";

  /** {@code GetSymbol} derives the named properties and the supertype closure on request. */
  public static final String SYMBOL_DERIVED_READS = "symbol_derived_reads";

  /** The {@code InvokeElementOperation} RPC: a metamodel operation evaluated on an element by its specification name. */
  public static final String ELEMENT_OPERATIONS = "element_operations";

  /** The {@code GetElementProperties} RPC: an element's metamodel properties by their specification names. */
  public static final String ELEMENT_PROPERTIES = "element_properties";

  /** {@code GetElementProperties}, and a {@code GetSymbol} naming properties, read the implied relationships as elements on request. */
  public static final String ELEMENT_PROPERTIES_IMPLIED = "element_properties_implied";

  /** {@code unit_system} on the computing requests: every computed quantity reported in the unit system named. */
  public static final String UNIT_SYSTEM = "unit_system";

  /** The {@code InstancePaths} RPC, and {@code Instance.reached_by} on every instantiated object. */
  public static final String INSTANCE_PATHS = "instance_paths";

  /** Fetching the graph of an object the model already holds. */
  public static final String INSTANCE_FETCH = "instance_fetch";

  /** {@code ApplyEdits} can add members and delete declarations. */
  public static final String AUTHORING = "authoring";

  /** {@code ApplyEdits} can add connection-like usages. */
  public static final String CONNECTION_AUTHORING = "connection_authoring";

  /** {@code ApplyEdits} can add satisfy usages. */
  public static final String SATISFY_AUTHORING = "satisfy_authoring";

  /** {@code ApplyEdits} can add requirement constraints. */
  public static final String REQUIREMENT_CONSTRAINT_AUTHORING = "requirement_constraint_authoring";

  /** {@code ApplyEdits} accepts additional member modifiers and kinds. */
  public static final String MEMBER_MODIFIERS = "member_modifiers";

  /** {@code ApplyEdits} can add transitions to state bodies. */
  public static final String TRANSITION_AUTHORING = "transition_authoring";

  /** {@code ApplyEdits} can add verify usages and anonymous objectives. */
  public static final String VERIFICATION_OBJECTIVE_AUTHORING =
      "verification_objective_authoring";

  /** {@code ApplyEdits} can add metadata usages and prefixes on new members. */
  public static final String METADATA_AUTHORING = "metadata_authoring";

  /** {@code ApplyEdits} can add metadata prefixes to existing declarations. */
  public static final String METADATA_PREFIX_AUTHORING = "metadata_prefix_authoring";

  /** {@code ApplyEdits} can add `first`/`then` sequencing members to action bodies. */
  public static final String SEQUENCE_AUTHORING = "sequence_authoring";

  /** {@code ApplyEdits} can add the remaining action-body statements and source multiplicities. */
  public static final String ACTION_BODY_STATEMENT_AUTHORING = "action_body_statement_authoring";

  /** {@code ApplyEdits} can add a directed usage with no kind keyword (`in x : T;`). */
  public static final String IMPLICIT_PARAMETERS = "implicit_parameters";

  /** {@code ApplyEdits} can add constraint body expressions and asserted constraints. */
  public static final String CONSTRAINT_BODY_AUTHORING = "constraint_body_authoring";

  /** {@code ApplyEdits} can add state behavior member kinds. */
  public static final String STATE_ACTION_AUTHORING = "state_action_authoring";

  /** {@code ApplyEdits} can add import declarations to namespace bodies. */
  public static final String IMPORT_AUTHORING = "import_authoring";

  /** {@code ApplyEdits} can add documentation to new and existing declarations. */
  public static final String DOCUMENTATION_AUTHORING = "documentation_authoring";

  /** {@code ApplyEdits} can add comments and line notes. */
  public static final String COMMENT_AUTHORING = "comment_authoring";

  /** {@code ApplyEdits} edits a model of several documents as one batch, answering each edited document by name. */
  public static final String EDIT_DOCUMENTS = "edit_documents";

  /** Inline content may name the notation it is written in. */
  public static final String INLINE_LANGUAGE = "inline_language";

  /**
   * {@code ParseFile} and {@code ParseSources} read a model in a graph format: inline content in
   * {@link Language#API_JSON} or {@link Language#TURTLE}, and a {@code .ttl} or {@code .turtle}
   * path.
   */
  public static final String PARSE_GRAPH_FORMATS = "parse_graph_formats";

  /** The {@code ParseSources} RPC parses several documents as one model. */
  public static final String PARSE_SOURCES = "parse_sources";

  /** The {@code RunDocumentQuery} RPC runs a named document query. */
  public static final String DOCUMENT_QUERY = "document_query";

  /** {@code RunDocumentQueryRequest.inline_query}: a query expression run in place of a name. */
  public static final String INLINE_DOCUMENT_QUERY = "inline_document_query";

  /**
   * {@code as_view} of the two query requests and {@code form} of {@code RenderViewRequest}: an
   * answer written as a {@code QVTSView::QueryResult} view, and such a view rendered as a document.
   */
  public static final String QUERY_RESULT_VIEW = "query_result_view";

  /** The {@code RenderDocument} RPC renders a named document to Markdown. */
  public static final String RENDER_DOCUMENT = "render_document";

  /** The {@code RenderDocument} RPC also renders a named document to HTML. */
  public static final String RENDER_DOCUMENT_HTML = "render_document_html";

  /** The {@code RenderDocument} RPC also renders a named document to AsciiDoc. */
  public static final String RENDER_DOCUMENT_ASCIIDOC = "render_document_asciidoc";

  /** The service renders named and targeted pseudo-views as diagram data. */
  public static final String RENDER_VIEW = "render_view";

  /** The {@code RenderView} RPC also writes the view in a named form, with writer options. */
  public static final String RENDER_VIEW_FORM = "render_view_form";

  /** {@code roles} on a {@code RenderView} request draws the roles cases have alike as one node. */
  public static final String RENDER_VIEW_ROLES = "render_view_roles";

  /** {@code shape} on a rendered node carries its notation outline without parsing a written form. */
  public static final String RENDER_NODE_SHAPE = "render_node_shape";

  /** The {@code ExportGraphs} RPC exports a behavior's lowered graph as {@code graphs:1} JSON. */
  public static final String EXPORT_GRAPHS = "export_graphs";

  /** The {@code ImportData} RPC sets feature values from CSV, TSV, JSON or JSON Lines data. */
  public static final String IMPORT_DATA = "import_data";

  /** The {@code ImportDiagram} RPC imports an edited draw.io file of a view. */
  public static final String IMPORT_DIAGRAM = "import_diagram";

  /**
   * {@code structure} on {@code ImportDiagram}: the file authors the model, its drawn shapes and
   * lines declared and the elements of its deleted cells deleted.
   */
  public static final String IMPORT_DIAGRAM_STRUCTURE = "import_diagram_structure";

  /** The {@code CompareResults} RPC runs a SysML v1 tool's results index and compares. */
  public static final String COMPARE_RESULTS = "compare_results";

  /** The {@code CheckBehavior} RPC searches every schedule of a behavior for violations. */
  public static final String CHECK = "check";

  /** A parse can judge the source as conforming SysML v2. */
  public static final String STRICT_CONFORMANCE = "strict_conformance";

  /** An instance carries what it holds for each feature of its type. */
  public static final String FEATURE_VALUES = "feature_values";

  /** The execution requests take a {@code schedule}, the scheduling policy a run resolves its choice points under. */
  public static final String SCHEDULE = "schedule";

  /** The {@code explore} schedule answers with every {@code outcomes} entry and an {@code exploration} status. */
  public static final String SCHEDULE_EXPLORE = "schedule_explore";

  /** The action and state requests take a {@code performer_symbol_id}, the object the behavior runs on: a declaration or a path from one into its parts. */
  public static final String PERFORMER = "performer";

  /** The {@code RunRuns} RPC runs an action or a Monte Carlo case repeatedly and tables it. */
  public static final String RUNS = "runs";

  /** The {@code SelfCheck} RPC applies the {@code SysMLValidation} library to the model. */
  public static final String SELF_CHECK = "self_check";

  /** The {@code RecordRun} RPC records a case's run, sweep or sample into the model. */
  public static final String RECORD_RUN = "record_run";

  /** The {@code trace} field on {@code ExecuteStateRequest}. */
  public static final String STATE_TRACE = "state_trace";

  /** The {@code trace} field on {@code ExecuteActionRequest}: the run's token steps, waits, accepts, decisions and assignments. */
  public static final String ACTION_TRACE = "action_trace";

  /** The execution responses report {@code final_time}, the run's simulation clock when it ended, in seconds. */
  public static final String FINAL_TIME = "final_time";

  /** {@code ListEngines}, the {@code engine} field selecting an analysis engine, and {@code engine}, {@code strength} and {@code bounds} on the answers. */
  public static final String ENGINES = "engines";

  private final String serviceVersion;
  private final Set<String> names;

  /**
   * Creates a capability set.
   *
   * @param serviceVersion build version the service reported
   * @param names capability names the service advertised
   */
  public Capabilities(String serviceVersion, Set<String> names) {
    this.serviceVersion = Objects.requireNonNull(serviceVersion, "serviceVersion");
    this.names = Set.copyOf(Objects.requireNonNull(names, "names"));
  }

  /**
   * Build version of the service, informational only.
   *
   * @return the version string the service reported
   */
  public String serviceVersion() {
    return serviceVersion;
  }

  /**
   * Every capability name the service advertised.
   *
   * @return an unmodifiable set of names
   */
  public Set<String> names() {
    return names;
  }

  /**
   * Whether the service advertises a capability.
   *
   * @param capability the capability name
   * @return {@code true} when it is advertised
   */
  public boolean has(String capability) {
    return names.contains(Objects.requireNonNull(capability, "capability"));
  }

  /**
   * Requires a capability, failing when the service does not advertise it.
   *
   * @param capability the capability name
   * @throws CapabilityException if the service does not advertise it
   */
  public void require(String capability) {
    if (!has(capability)) {
      String remedy = upgradeRemedy(capability);
      throw new CapabilityException(
          capability,
          "the service does not advertise the "
              + capability
              + " capability, which this operation requires; it advertises "
              + new TreeSet<>(names)
              + "\n  service: sysml-grpc "
              + (serviceVersion.isEmpty() ? "(version unknown)" : serviceVersion)
              + "\n  fix:     "
              + remedy,
          remedy);
    }
  }

  /**
   * How to reach a service that advertises a capability: a release that has it, or a local build.
   *
   * @param capability the capability name
   * @return the remedy text
   */
  public static String upgradeRemedy(String capability) {
    Objects.requireNonNull(capability, "capability");
    return "run a sysml-grpc whose GetServerInfo reports '"
        + capability
        + "': set $"
        + ConnectionOptions.VERSION_ENV
        + " (or ConnectionOptions.downloadVersion) to a release that has it, or build one with"
        + " `make build-grpc` and name it with ConnectionOptions.binaryPath";
  }

  @Override
  public boolean equals(Object other) {
    return other instanceof Capabilities capabilities
        && serviceVersion.equals(capabilities.serviceVersion)
        && names.equals(capabilities.names);
  }

  @Override
  public int hashCode() {
    return Objects.hash(serviceVersion, names);
  }

  @Override
  public String toString() {
    return "Capabilities[version=" + serviceVersion + ", names=" + names + "]";
  }
}
