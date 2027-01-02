//! The service's conversion, query, document, execution, verification and analysis RPCs.

use std::collections::{BTreeMap, HashMap};

use crate::capabilities::{
    upgrade_remedy, CAPABILITY_ACTION_TRACE, CAPABILITY_BIG_INT_VALUES, CAPABILITY_CHECK,
    CAPABILITY_COMPARE_RESULTS, CAPABILITY_COMPLEX_VALUES, CAPABILITY_CONVERT,
    CAPABILITY_CONVERT_CHECK_DIAGNOSTICS, CAPABILITY_CONVERT_COMPACT, CAPABILITY_CONVERT_DOCUMENTS,
    CAPABILITY_CONVERT_INHERITED_MEMBERS, CAPABILITY_CONVERT_LIBRARY_STUBS,
    CAPABILITY_CONVERT_PROJECTION, CAPABILITY_DOCUMENT_QUERY, CAPABILITY_ELEMENT_OPERATIONS,
    CAPABILITY_ELEMENT_PROPERTIES, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED, CAPABILITY_ENGINES,
    CAPABILITY_ENUM_VALUES, CAPABILITY_EXPORT_GRAPHS, CAPABILITY_FUNCTION_VALUES,
    CAPABILITY_IMPORT_DATA, CAPABILITY_IMPORT_DIAGRAM, CAPABILITY_IMPORT_DIAGRAM_STRUCTURE,
    CAPABILITY_INFINITY_VALUE, CAPABILITY_INLINE_DOCUMENT_QUERY, CAPABILITY_INLINE_LANGUAGE,
    CAPABILITY_MEASUREMENT_REFS, CAPABILITY_METAOBJECT_VALUES, CAPABILITY_MIGRATE,
    CAPABILITY_MIGRATE_PROJECT_ID, CAPABILITY_OSLC_QUERY, CAPABILITY_PARSE_GRAPH_FORMATS,
    CAPABILITY_PARSE_SOURCES, CAPABILITY_PARSE_SOURCES_AFFECTED, CAPABILITY_PARSE_SOURCES_KEEP,
    CAPABILITY_PERFORMER, CAPABILITY_QUERY, CAPABILITY_QUERY_ORDER_BY,
    CAPABILITY_QUERY_RESULT_VIEW, CAPABILITY_RATIONAL_VALUES, CAPABILITY_RECORD_RUN,
    CAPABILITY_RENDER_DOCUMENT, CAPABILITY_RENDER_DOCUMENT_ASCIIDOC,
    CAPABILITY_RENDER_DOCUMENT_HTML, CAPABILITY_RENDER_VIEW_FORM, CAPABILITY_RUNS,
    CAPABILITY_SCHEDULE, CAPABILITY_SCHEDULE_EXPLORE, CAPABILITY_SELF_CHECK, CAPABILITY_SET_VALUES,
    CAPABILITY_STATE_TRACE, CAPABILITY_STRICT_CONFORMANCE, CAPABILITY_STRUCTURED_VALUES,
    CAPABILITY_TENSOR_VALUES, CAPABILITY_UNIT_SYSTEM, CAPABILITY_VERIFICATION,
    CAPABILITY_VERIFICATION_ARGUMENTS, CAPABILITY_VERIFICATION_QUESTIONS,
};
use crate::check::{CheckOptions, CheckResult};
use crate::conversion::{conversion_of, request_of, Conversion, ConvertOptions, ConvertSource};
use crate::document::{
    binding_holds_big_int, binding_holds_rational, binding_rationals_as_reals, bindings_to_wire,
    document_event_from_wire, rendered_view_of, result_of, DocumentForm, DocumentQueryResult,
    DocumentValue, RenderViewCompartments, RenderViewOptions, RenderViewPorts, RenderViewRoles,
    RenderedView,
};
use crate::domain::{ElementRead, Lookup, Model, Value};
use crate::element_operations::{
    operation_arguments_wire, operation_result_of, OperationArgument, OperationResult,
};
use crate::element_properties::{element_properties_of, ElementProperties};
use crate::encode::value_to_wire;
use crate::error::Error;
use crate::graphs::Graphs;
use crate::migration::{
    is_v1, migration_of, path_is_v1, MigrateOptions, MigrateSource, Migration,
    MIGRATED_NOT_CONVERTED,
};
use crate::query::{elements_of, Query, QueryAnswer, QueryElement};
use crate::results::{
    analysis_of, calc_of, comparison_of, diagnostics_of, diagram_import_result_of, exploration_of,
    import_result_of, recording_of, runs_of, satisfaction_of, self_check_of, single_verdict,
    sweep_of, validation_of, value_map, ActionRun, AnalysisResult, CalcResult, Comparison,
    DiagramImportResult, EngineInfo, Exploration, ExploredResponse, ImportResult, Recording,
    RunsResult, Satisfaction, SelfCheckResult, StateRun, SweepRange, SweepTable, Validation,
    Verdict, ENGINE_AUTO, ENGINE_EXPLORE, QUESTION_EVALUATE,
};
use crate::sources::{documents_to_wire, SourceDocument};
use crate::wire;
use crate::wire::FailureReason;
use crate::Connection;

/// The schedule that runs a behavior once per valid order of its choice points.
pub const SCHEDULE_EXPLORE: &str = "explore";

/// Value capabilities a request argument may need, named so an `UNIMPLEMENTED` refusal reads as one.
const VALUE_CAPABILITIES: &[&str] = &[
    CAPABILITY_ENUM_VALUES,
    CAPABILITY_COMPLEX_VALUES,
    CAPABILITY_STRUCTURED_VALUES,
    CAPABILITY_MEASUREMENT_REFS,
    CAPABILITY_FUNCTION_VALUES,
    CAPABILITY_SET_VALUES,
    CAPABILITY_TENSOR_VALUES,
    CAPABILITY_METAOBJECT_VALUES,
    CAPABILITY_INFINITY_VALUE,
];

/// Options for parsing several documents as one model.
#[derive(Clone, Debug, Default, Eq, PartialEq)]
pub struct SourcesOptions {
    /// Refuse a model the service reported errors for, as [`Error::ModelErrors`].
    pub strict: bool,
    /// Require strict SysML v2 conformance.
    pub strict_conformance: bool,
    /// The [`Model::hash`] of a model of the same documents the caller holds results of,
    /// typically the previous `parse_sources` answer: the new model's [`Model::affected`] then
    /// names the documents whose results may differ from it. Empty asks for nothing. Needs the
    /// `parse_sources_affected` capability.
    pub base_model_hash: String,
    /// Whether the service keeps the model; `false` answers a transient parse.
    /// `None` keeps it; needs `parse_sources_keep`.
    pub keep: Option<bool>,
}

/// How to run an action or state machine.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RunOptions {
    /// The scheduling policy choice points resolve under; `None` is the service's default.
    /// An exploring schedule (`explore`, `explore:runs=<n>,depth=<d>`) belongs to the
    /// `explore_*` methods.
    pub schedule: Option<String>,
    /// Qualified name of the part performing the behavior, whose attributes it reads and writes.
    pub performer: Option<String>,
    /// Return the run's documented execution records: a state's, or an action's token steps,
    /// waits, accepts, decisions, assignments and completion.
    pub trace: bool,
    /// Simulated time, in seconds, to run for (`sysml -advance`); `None` runs to completion.
    pub advance: Option<f64>,
    /// The seed the model's own draws are taken from (`sysml -seed`); `None` leaves them to
    /// the schedule.
    pub seed: Option<u64>,
    /// How RandomFunctions draws resolve (`sysml -draws`): `random`, `min`, `max` or `average`.
    pub draws: Option<String>,
    /// The step, in seconds, the run's clock ticks by (`sysml -clock-step`); 0 is continuous.
    pub clock_step: f64,
    /// Signals to post to an action's performer in order, each once every token of the run
    /// waits, as the REPL's `%send` does; needs a performer. (A state run's events are an argument.)
    pub events: Vec<String>,
    /// An action run only: a state run answers no quantities and refuses it.
    /// The unit system computed quantities are reported in (`sysml -unit-system`): `si` or
    /// `us-customary`; `None` reports them as computed. Needs the `unit_system` capability.
    pub unit_system: Option<String>,
}

/// How to invoke a calculation.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct CalcRunOptions {
    /// The engine to ask; `None` or [`ENGINE_AUTO`] lets the service choose.
    pub engine: Option<String>,
    /// The unit system computed quantities are reported in (`sysml -unit-system`): `si` or
    /// `us-customary`; `None` reports them as computed. Needs the `unit_system` capability.
    pub unit_system: Option<String>,
}

/// What to ask a verification and of whom.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct VerifyOptions {
    /// Qualified name of the part or usage to evaluate against.
    pub subject: Option<String>,
    /// Positional arguments bound to the element's `in` parameters in declaration order.
    pub arguments: Vec<Value>,
    /// Arguments bound by parameter name.
    pub named_arguments: BTreeMap<String, Value>,
    /// The engine to ask; `None` or [`ENGINE_AUTO`] lets the service choose.
    pub engine: Option<String>,
    /// The question to ask; `None` or [`QUESTION_EVALUATE`] evaluates the values held.
    pub question: Option<String>,
}

/// How to run an analysis case.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct AnalysisOptions {
    /// Qualified name of a part or usage to instantiate and run the case on.
    pub subject: Option<String>,
    /// Arguments binding the case's `in` parameters in declaration order, the subject excluded.
    pub arguments: Vec<Value>,
    /// Arguments binding parameters by name.
    pub named_arguments: BTreeMap<String, Value>,
    /// The scheduling policy the actions the case performs resolve their choice points under.
    pub schedule: Option<String>,
    /// The engine to ask.
    pub engine: Option<String>,
    /// Run the case only to its first external tool call and answer what the tool would be
    /// given (`sysml -tool-dry-run`), without starting it.
    pub tool_dry_run: bool,
    /// The unit system computed quantities are reported in (`sysml -unit-system`): `si` or
    /// `us-customary`; `None` reports them as computed. Needs the `unit_system` capability.
    pub unit_system: Option<String>,
}

/// How to sweep an analysis case or calc.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct SweepOptions {
    /// Qualified name of a part or usage to instantiate and run an analysis case on.
    pub subject: Option<String>,
    /// Positional arguments every row binds.
    pub arguments: Vec<Value>,
    /// Arguments by name every row binds.
    pub named_arguments: BTreeMap<String, Value>,
    /// Rows to draw uniformly from the ranges rather than step through them; 0 steps.
    pub samples: i64,
    /// Seed the draws are taken from.
    pub seed: u64,
    /// The engine to ask.
    pub engine: Option<String>,
}

/// Options of [`Connection::run_runs`]: what to run, how often and what to observe.
#[derive(Clone, Debug, Default)]
pub struct RunsOptions {
    /// Qualified name of the action to run; give this or `analysis`.
    pub action: Option<String>,
    /// Qualified name of the Simulation::MonteCarlo analysis case.
    pub analysis: Option<String>,
    /// How many runs to make.
    pub runs: i64,
    /// Seed the runs draw from; required unless `draws` fixes them.
    pub seed: Option<u64>,
    /// Draw policy: "random" (the default), "min", "max" or "average".
    pub draws: Option<String>,
    /// Clock step of each run; 0 keeps the default.
    pub clock_step: f64,
    /// The action's features each run reports; none reports every feature and the clock.
    pub observe: Vec<String>,
    /// The action's input parameters by name.
    pub inputs: BTreeMap<String, Value>,
    /// Qualified name of the part whose object performs the action.
    pub performer: Option<String>,
    /// Qualified name of a part or usage to instantiate as the case's subject.
    pub subject: Option<String>,
    /// Positional arguments of the case.
    pub arguments: Vec<Value>,
    /// Arguments of the case by name.
    pub named_arguments: BTreeMap<String, Value>,
    /// The engine to ask.
    pub engine: Option<String>,
}

/// Options of [`Connection::record_run`]: how the case runs and where its records go.
#[derive(Clone, Debug, Default)]
pub struct RecordOptions {
    /// Qualified name of a part or usage to instantiate as the subject.
    pub subject: Option<String>,
    /// Positional arguments.
    pub arguments: Vec<Value>,
    /// Arguments by name.
    pub named_arguments: BTreeMap<String, Value>,
    /// Package the records go into; none is a Records package beside the case's own.
    pub into: Option<String>,
    /// Ranges to run the case over as a sweep, recording each completed row.
    pub ranges: Vec<SweepRange>,
    /// Monte Carlo runs to make and record; 0 runs the case once.
    pub runs: i64,
    /// Seed of the sample's draws; required with `runs`.
    pub seed: Option<u64>,
    /// The engine to ask.
    pub engine: Option<String>,
}

fn explores(schedule: Option<&str>) -> bool {
    schedule.is_some_and(|s| s == SCHEDULE_EXPLORE || s.starts_with("explore:"))
}

/// A state run takes its events as an argument: `RunOptions::events` is an action run's.
/// A state run reports no computed quantity in a unit system: the option is an action run's.
fn refuse_option_unit_system(options: &RunOptions, method: &str) -> Result<(), Error> {
    if options.unit_system.as_deref().is_none_or(str::is_empty) {
        return Ok(());
    }
    Err(Error::InvalidRequest(format!(
        "{method} reports no quantity in a unit system: RunOptions::unit_system is an action run's"
    )))
}

fn refuse_option_events(options: &RunOptions, method: &str) -> Result<(), Error> {
    if options.events.is_empty() {
        return Ok(());
    }
    Err(Error::InvalidRequest(format!(
        "{method} takes its events as an argument, not RunOptions::events"
    )))
}

fn refuse_exploring(schedule: Option<&str>, method: &str) -> Result<(), Error> {
    match schedule {
        Some(schedule) if explores(Some(schedule)) => Err(Error::InvalidRequest(format!(
            "schedule {schedule:?} answers with every outcome, not one run's result: use {method}"
        ))),
        _ => Ok(()),
    }
}

fn require_exploring(schedule: &str) -> Result<(), Error> {
    if explores(Some(schedule)) {
        Ok(())
    } else {
        Err(Error::InvalidRequest(format!(
            "schedule {schedule:?} answers one run's result, not every outcome: spell it \
             'explore' or 'explore:runs=<n>,depth=<d>'"
        )))
    }
}

fn engine_field(engine: Option<&str>) -> String {
    match engine {
        None | Some("") | Some(ENGINE_AUTO) => String::new(),
        Some(engine) => engine.to_owned(),
    }
}

fn question_field(question: Option<&str>) -> String {
    match question {
        None | Some("") | Some(QUESTION_EVALUATE) => String::new(),
        Some(question) => question.to_owned(),
    }
}

fn engine_capabilities(engine: Option<&str>) -> Vec<&'static str> {
    let mut needed = Vec::new();
    if !engine_field(engine).is_empty() {
        needed.push(CAPABILITY_ENGINES);
    }
    if engine == Some(ENGINE_EXPLORE) {
        needed.push(CAPABILITY_SCHEDULE_EXPLORE);
    }
    needed
}

fn question_capabilities(question: Option<&str>) -> Vec<&'static str> {
    if question_field(question).is_empty() {
        Vec::new()
    } else {
        vec![CAPABILITY_VERIFICATION_QUESTIONS]
    }
}

fn schedule_capabilities(schedule: Option<&str>) -> Vec<&'static str> {
    let mut needed = Vec::new();
    if schedule.is_some_and(|s| !s.is_empty()) {
        needed.push(CAPABILITY_SCHEDULE);
    }
    if explores(schedule) {
        needed.push(CAPABILITY_SCHEDULE_EXPLORE);
    }
    needed
}

impl Connection {
    fn require_all(&self, capabilities: &[&str]) -> Result<(), Error> {
        for capability in capabilities {
            self.capabilities()
                .require(capability, upgrade_remedy(capability))?;
        }
        Ok(())
    }

    fn values_to_wire(&self, values: &[Value]) -> Result<Vec<wire::Value>, Error> {
        values
            .iter()
            .map(|value| value_to_wire(value, self.capabilities()))
            .collect()
    }

    fn named_to_wire(
        &self,
        values: &BTreeMap<String, Value>,
    ) -> Result<HashMap<String, wire::Value>, Error> {
        values
            .iter()
            .map(|(name, value)| Ok((name.clone(), value_to_wire(value, self.capabilities())?)))
            .collect()
    }

    /// Parse several documents as one model: files the service reads and named inline content.
    ///
    /// The model's [`Model::documents`] name them in the order given.
    pub fn parse_sources(
        &self,
        documents: &[SourceDocument],
        options: &SourcesOptions,
    ) -> Result<Model, Error> {
        let encoded = documents_to_wire(documents)?;
        let mut capabilities = vec![CAPABILITY_PARSE_SOURCES];
        if documents.iter().any(SourceDocument::has_language) {
            capabilities.push(CAPABILITY_INLINE_LANGUAGE);
        }
        if documents.iter().any(SourceDocument::is_graph) {
            capabilities.push(CAPABILITY_PARSE_GRAPH_FORMATS);
        }
        if options.strict_conformance {
            capabilities.push(CAPABILITY_STRICT_CONFORMANCE);
        }
        if !options.base_model_hash.is_empty() {
            capabilities.push(CAPABILITY_PARSE_SOURCES_AFFECTED);
        }
        if options.keep.is_some() {
            capabilities.push(CAPABILITY_PARSE_SOURCES_KEEP);
        }
        self.require_all(&capabilities)?;
        let response: wire::ParseSourcesResponse = self.gated_rpc(
            "ParseSources",
            wire::ParseSourcesRequest {
                documents: encoded,
                strict_conformance: options.strict_conformance,
                base_model_hash: options.base_model_hash.clone(),
                keep: options.keep,
            },
            &capabilities,
        )?;
        if !response.error.is_empty() {
            return Err(Error::ModelErrors {
                message: response.error,
                diagnostics: diagnostics_of(&response.diagnostics),
            });
        }
        let names = documents
            .iter()
            .map(SourceDocument::document_name)
            .collect();
        let model = Model::from_sources(response, names, self.clone());
        if options.strict {
            model.require_ok()?;
        }
        Ok(model)
    }

    /// Convert a file, inline content or a cached model to `to_format`: `sysml`, `kerml`, `ttl`,
    /// `turtle`, `rdf`, `api-json` or `json`.
    ///
    /// An experimental conversion says so in [`Conversion::experimental_notice`]. A SysML v1
    /// model — `from_format` `xmi`, `uml` or `mdzip`, or a file with that extension — is refused
    /// with [`Error::InvalidRequest`]: it is migrated, not converted, by [`Connection::migrate`].
    pub fn convert(
        &self,
        to_format: &str,
        source: &ConvertSource,
        options: &ConvertOptions,
    ) -> Result<Conversion, Error> {
        let v1_file = match source {
            ConvertSource::File(path) => options.from_format.is_empty() && path_is_v1(path),
            _ => false,
        };
        if is_v1(&options.from_format) || v1_file {
            let name = match source {
                ConvertSource::File(path) => path.display().to_string(),
                _ => "the source".to_owned(),
            };
            return Err(Error::InvalidRequest(format!(
                "{name} {MIGRATED_NOT_CONVERTED}; call migrate with the same source"
            )));
        }
        let mut required = vec![CAPABILITY_CONVERT];
        if !options.documents.is_empty() {
            required.push(CAPABILITY_CONVERT_DOCUMENTS);
        }
        if options.include_library_stubs {
            required.push(CAPABILITY_CONVERT_LIBRARY_STUBS);
        }
        if options.inherited_members {
            required.push(CAPABILITY_CONVERT_INHERITED_MEMBERS);
        }
        if options.compact || options.omit_derived || !options.keep_derived.is_empty() {
            required.push(CAPABILITY_CONVERT_COMPACT);
        }
        if options.include_check_diagnostics {
            required.push(CAPABILITY_CONVERT_CHECK_DIAGNOSTICS);
        }
        if options.projection.as_ref().is_some_and(|p| !p.is_empty()) {
            required.push(CAPABILITY_CONVERT_PROJECTION);
        }
        self.require_all(&required)?;
        let response =
            self.gated_rpc("Convert", request_of(to_format, source, options), &required)?;
        conversion_of(response)
    }

    /// Migrate a SysML v1 model — a Cameo/MagicDraw `.mdzip`, a UML XMI `.xmi` or an Eclipse
    /// UML2 `.uml` export — to `to_format`: `sysml`, `kerml`, `ttl`, `turtle` or `rdf`.
    ///
    /// A migration is ledgered, not lossless: every v1 element lands in the
    /// [`Migration::report`] as mapped, approximated, unmapped or skipped, and the migration is
    /// experimental, as [`Migration::experimental_notice`] says. Inline content is the file's
    /// bytes and needs `from_format` to say which form they are; a `from_format` that is not a
    /// v1 form is refused with [`Error::InvalidRequest`], as a v2 model is converted, not migrated.
    pub fn migrate(
        &self,
        to_format: &str,
        source: &MigrateSource,
        options: &MigrateOptions,
    ) -> Result<Migration, Error> {
        let name = match source {
            MigrateSource::File(path) => path.display().to_string(),
            MigrateSource::Content(_) => "the source".to_owned(),
        };
        if !options.from_format.is_empty() && !is_v1(&options.from_format) {
            return Err(Error::InvalidRequest(format!(
                "{name} is {} input, which is converted, not migrated: only a SysML v1 model                  (xmi, uml or mdzip) is migrated; call convert with the same source",
                options.from_format
            )));
        }
        if matches!(source, MigrateSource::Content(_)) && options.from_format.is_empty() {
            return Err(Error::InvalidRequest(
                "from_format is required for inline content: xmi, uml or mdzip".to_owned(),
            ));
        }
        let source_path = match source {
            MigrateSource::File(path) => Some(std::path::absolute(path)?),
            MigrateSource::Content(_) => None,
        };
        let needed: &[&str] = if options.project_id.is_empty() {
            &[CAPABILITY_MIGRATE]
        } else {
            &[CAPABILITY_MIGRATE, CAPABILITY_MIGRATE_PROJECT_ID]
        };
        self.require_all(needed)?;
        let response = self.gated_rpc(
            "Migrate",
            crate::migration::request_of(to_format, source, options),
            needed,
        )?;
        migration_of(response, source_path)
    }

    /// Run a SysML v2 API & Services query over a loaded model.
    pub fn query(&self, model_hash: &str, query: &Query) -> Result<Vec<QueryElement>, Error> {
        let query = query.to_wire()?;
        let needed: &[&str] = if query.order_by.is_empty() {
            &[CAPABILITY_QUERY]
        } else {
            &[CAPABILITY_QUERY, CAPABILITY_QUERY_ORDER_BY]
        };
        self.require_all(needed)?;
        let response = self.gated_rpc(
            "Query",
            wire::QueryRequest {
                model_hash: model_hash.to_owned(),
                query: Some(query),
                ..Default::default()
            },
            needed,
        )?;
        Ok(elements_of(response))
    }

    /// Run a SysML v2 query and materialize its answer as a `QVTSView::QueryResult` view
    /// (`query_result_view`); refusals carry any attached view on [`crate::QueryViewError`].
    pub fn query_as_view(
        &self,
        model_hash: &str,
        query: &Query,
    ) -> Result<QueryAnswer, crate::error::QueryViewError> {
        let query = query.to_wire()?;
        let needed: &[&str] = if query.order_by.is_empty() {
            &[CAPABILITY_QUERY, CAPABILITY_QUERY_RESULT_VIEW]
        } else {
            &[
                CAPABILITY_QUERY,
                CAPABILITY_QUERY_ORDER_BY,
                CAPABILITY_QUERY_RESULT_VIEW,
            ]
        };
        self.require_all(needed)?;
        let response = self.gated_rpc_view(
            "Query",
            wire::QueryRequest {
                model_hash: model_hash.to_owned(),
                query: Some(query),
                as_view: true,
                ..Default::default()
            },
            needed,
        )?;
        Ok(QueryAnswer::from_wire(response))
    }

    /// Read the metamodel properties of one element by their specification
    /// names (`inheritedFeature`, `connectorEnd`, ...), as the model's API
    /// element form spells them; every property the element carries when
    /// `properties` is empty. The element is a qualified name, the positional
    /// id of an unnamed member (`Owner::@2`) or an element form id.
    pub fn element_properties(
        &self,
        model_hash: &str,
        element: &str,
        properties: &[&str],
    ) -> Result<ElementProperties, Error> {
        self.element_properties_of(model_hash, element, Lookup::Either, properties)
    }

    /// Read the metamodel properties of the element `element` names as the stated kind.
    /// [`Lookup::Either`] is the legacy form: an element form id first, then a name.
    pub fn element_properties_of(
        &self,
        model_hash: &str,
        element: &str,
        lookup: Lookup,
        properties: &[&str],
    ) -> Result<ElementProperties, Error> {
        let read = ElementRead {
            lookup,
            ..ElementRead::default()
        };
        self.element_properties_read(model_hash, element, read, properties)
    }

    /// Read the metamodel properties of one element as `read` states: the kind its string
    /// names, and whether the model's implied relationships are read as elements too, which
    /// is refused by a service without `element_properties_implied`.
    pub fn element_properties_read(
        &self,
        model_hash: &str,
        element: &str,
        read: ElementRead,
        properties: &[&str],
    ) -> Result<ElementProperties, Error> {
        let mut capabilities = vec![CAPABILITY_ELEMENT_PROPERTIES];
        if read.include_implied {
            capabilities.push(CAPABILITY_ELEMENT_PROPERTIES_IMPLIED);
        }
        self.require_all(&capabilities)?;
        let response: wire::GetElementPropertiesResponse = self.gated_rpc(
            "GetElementProperties",
            wire::GetElementPropertiesRequest {
                model_hash: model_hash.to_owned(),
                element_id: element.to_owned(),
                properties: properties.iter().map(|p| (*p).to_owned()).collect(),
                lookup: self.lookup_kind(read.lookup),
                include_implied: read.include_implied,
            },
            &capabilities,
        )?;
        if !response.error.is_empty() {
            if response.error.starts_with("element not found") {
                return Err(Error::SymbolNotFound {
                    name: element.to_owned(),
                    suggestions: Vec::new(),
                });
            }
            return Err(Error::Conversion {
                message: response.error,
                diagnostics: Vec::new(),
            });
        }
        Ok(element_properties_of(response))
    }

    /// Evaluate one operation the KerML or SysML metamodel declares on an element, by its
    /// specification name (`specializes`, `allSupertypes`, `inheritedMemberships`, ...), over
    /// the model with its implied relationships included. The element is named as
    /// [`Connection::element_properties`] names one; arguments are given by parameter name.
    /// An operation that cannot be answered says why in [`OperationResult::unsupported`].
    pub fn invoke_operation(
        &self,
        model_hash: &str,
        element: &str,
        operation: &str,
        arguments: &[OperationArgument],
    ) -> Result<OperationResult, Error> {
        self.invoke_operation_of(model_hash, element, Lookup::Either, operation, arguments)
    }

    /// Evaluate one metamodel operation on the element `element` names as the stated kind.
    pub fn invoke_operation_of(
        &self,
        model_hash: &str,
        element: &str,
        lookup: Lookup,
        operation: &str,
        arguments: &[OperationArgument],
    ) -> Result<OperationResult, Error> {
        let capabilities = [CAPABILITY_ELEMENT_OPERATIONS];
        self.require_all(&capabilities)?;
        let response: wire::InvokeElementOperationResponse = self.gated_rpc(
            "InvokeElementOperation",
            wire::InvokeElementOperationRequest {
                model_hash: model_hash.to_owned(),
                element_id: element.to_owned(),
                lookup: self.lookup_kind(lookup),
                operation: operation.to_owned(),
                arguments: operation_arguments_wire(arguments),
            },
            &capabilities,
        )?;
        if !response.error.is_empty() {
            if response.error.starts_with("element not found") {
                return Err(Error::SymbolNotFound {
                    name: element.to_owned(),
                    suggestions: Vec::new(),
                });
            }
            return Err(Error::Conversion {
                message: response.error,
                diagnostics: Vec::new(),
            });
        }
        Ok(operation_result_of(response))
    }

    /// Select elements with OSLC Query 3.0 parameter text, such as
    /// `oslc.where=rdf:type="PartUsage"&oslc.select=sysml:name`.
    pub fn query_oslc(&self, model_hash: &str, oslc: &str) -> Result<Vec<QueryElement>, Error> {
        if oslc.is_empty() {
            return Err(Error::Query("an OSLC query needs text".to_owned()));
        }
        let capabilities = [CAPABILITY_QUERY, CAPABILITY_OSLC_QUERY];
        self.require_all(&capabilities)?;
        let response = self.gated_rpc(
            "Query",
            wire::QueryRequest {
                model_hash: model_hash.to_owned(),
                oslc_query: oslc.to_owned(),
                ..Default::default()
            },
            &capabilities,
        )?;
        Ok(elements_of(response))
    }

    /// Select elements with OSLC Query 3.0 parameter text and also ask the service for the
    /// `QVTSView::QueryResult` SysML view (`query_result_view` capability).
    pub fn query_oslc_as_view(
        &self,
        model_hash: &str,
        oslc: &str,
    ) -> Result<QueryAnswer, crate::error::QueryViewError> {
        if oslc.is_empty() {
            return Err(Error::Query("an OSLC query needs text".to_owned()).into());
        }
        let capabilities = [
            CAPABILITY_QUERY,
            CAPABILITY_OSLC_QUERY,
            CAPABILITY_QUERY_RESULT_VIEW,
        ];
        self.require_all(&capabilities)?;
        let response = self.gated_rpc_view(
            "Query",
            wire::QueryRequest {
                model_hash: model_hash.to_owned(),
                oslc_query: oslc.to_owned(),
                as_view: true,
                ..Default::default()
            },
            &capabilities,
        )?;
        Ok(QueryAnswer::from_wire(response))
    }

    /// Run a named document query, binding each parameter to its values.
    pub fn run_document_query<K: AsRef<str>>(
        &self,
        model_hash: &str,
        query_id: &str,
        bindings: &[(K, Vec<DocumentValue>)],
    ) -> Result<DocumentQueryResult, Error> {
        self.document_query(
            wire::RunDocumentQueryRequest {
                model_hash: model_hash.to_owned(),
                query_id: query_id.to_owned(),
                ..Default::default()
            },
            bindings,
        )
    }

    /// Run a named document query and also return the `QVTSView::QueryResult` SysML view
    /// (`query_result_view` capability).
    pub fn run_document_query_as_view<K: AsRef<str>>(
        &self,
        model_hash: &str,
        query_id: &str,
        bindings: &[(K, Vec<DocumentValue>)],
    ) -> Result<DocumentQueryResult, crate::error::QueryViewError> {
        self.require_all(&[CAPABILITY_QUERY_RESULT_VIEW])?;
        self.document_query_view(
            wire::RunDocumentQueryRequest {
                model_hash: model_hash.to_owned(),
                query_id: query_id.to_owned(),
                as_view: true,
                ..Default::default()
            },
            bindings,
        )
    }

    /// Run a query expression written in place of a named query — the result
    /// expression of a `calc def` specializing `DocumentQueries::Query` — as
    /// `run_document_query` runs a named one; needs `inline_document_query`.
    pub fn run_inline_document_query<K: AsRef<str>>(
        &self,
        model_hash: &str,
        expression: &str,
        bindings: &[(K, Vec<DocumentValue>)],
    ) -> Result<DocumentQueryResult, Error> {
        self.require_all(&[CAPABILITY_INLINE_DOCUMENT_QUERY])?;
        self.document_query(
            wire::RunDocumentQueryRequest {
                model_hash: model_hash.to_owned(),
                inline_query: expression.to_owned(),
                ..Default::default()
            },
            bindings,
        )
    }

    /// Run an inline document query and also return the `QVTSView::QueryResult` SysML view
    /// (`inline_document_query` + `query_result_view` capabilities).
    pub fn run_inline_document_query_as_view<K: AsRef<str>>(
        &self,
        model_hash: &str,
        expression: &str,
        bindings: &[(K, Vec<DocumentValue>)],
    ) -> Result<DocumentQueryResult, crate::error::QueryViewError> {
        self.require_all(&[
            CAPABILITY_INLINE_DOCUMENT_QUERY,
            CAPABILITY_QUERY_RESULT_VIEW,
        ])?;
        self.document_query_view(
            wire::RunDocumentQueryRequest {
                model_hash: model_hash.to_owned(),
                inline_query: expression.to_owned(),
                as_view: true,
                ..Default::default()
            },
            bindings,
        )
    }

    fn document_query<K: AsRef<str>>(
        &self,
        request: wire::RunDocumentQueryRequest,
        bindings: &[(K, Vec<DocumentValue>)],
    ) -> Result<DocumentQueryResult, Error> {
        self.document_query_view(request, bindings)
            .map_err(crate::error::QueryViewError::into_error)
    }

    fn document_query_view<K: AsRef<str>>(
        &self,
        mut request: wire::RunDocumentQueryRequest,
        bindings: &[(K, Vec<DocumentValue>)],
    ) -> Result<DocumentQueryResult, crate::error::QueryViewError> {
        let mut bindings = bindings_to_wire(bindings)?;
        self.require_all(&[CAPABILITY_DOCUMENT_QUERY])?;
        if !self.capabilities().has(CAPABILITY_RATIONAL_VALUES) {
            bindings.iter_mut().for_each(binding_rationals_as_reals);
        }
        if bindings.iter().any(binding_holds_big_int) {
            self.require_all(&[CAPABILITY_BIG_INT_VALUES])?;
        }
        if bindings.iter().any(binding_holds_rational) {
            self.require_all(&[CAPABILITY_RATIONAL_VALUES])?;
        }
        let mut gated = vec![CAPABILITY_DOCUMENT_QUERY, CAPABILITY_INLINE_DOCUMENT_QUERY];
        if request.as_view {
            gated.push(CAPABILITY_QUERY_RESULT_VIEW);
        }
        request.bindings = bindings;
        let response = self.gated_rpc_view("RunDocumentQuery", request, &gated)?;
        result_of(response).map_err(Into::into)
    }

    /// Render a named document in `form`.
    pub fn render_document(
        &self,
        model_hash: &str,
        document_id: &str,
        form: DocumentForm,
    ) -> Result<String, Error> {
        let mut capabilities = vec![CAPABILITY_RENDER_DOCUMENT];
        match form {
            DocumentForm::Markdown => {}
            DocumentForm::Html => capabilities.push(CAPABILITY_RENDER_DOCUMENT_HTML),
            DocumentForm::AsciiDoc => capabilities.push(CAPABILITY_RENDER_DOCUMENT_ASCIIDOC),
        }
        self.require_all(&capabilities)?;
        let response: wire::RenderDocumentResponse = self.gated_rpc(
            "RenderDocument",
            wire::RenderDocumentRequest {
                model_hash: model_hash.to_owned(),
                document_id: document_id.to_owned(),
                form: match form {
                    DocumentForm::Markdown => String::new(),
                    DocumentForm::Html => "html".to_owned(),
                    DocumentForm::AsciiDoc => "asciidoc".to_owned(),
                },
            },
            &capabilities,
        )?;
        Ok(match form {
            DocumentForm::Markdown => response.markdown,
            DocumentForm::Html => response.html,
            DocumentForm::AsciiDoc => response.asciidoc,
        })
    }

    /// Search every schedule of an action for a violated property, a deadlock, a
    /// failure or a divergent value, as `sysml -check-property` does.
    pub fn check_action(
        &self,
        model_hash: &str,
        action_id: &str,
        inputs: &BTreeMap<String, Value>,
        options: &CheckOptions,
    ) -> Result<CheckResult, Error> {
        self.check_behavior(model_hash, action_id, "", inputs, options)
    }

    /// Search every schedule of a state machine; see [`Connection::check_action`].
    pub fn check_state_machine(
        &self,
        model_hash: &str,
        state_machine_id: &str,
        options: &CheckOptions,
    ) -> Result<CheckResult, Error> {
        self.check_behavior(model_hash, "", state_machine_id, &BTreeMap::new(), options)
    }

    fn check_behavior(
        &self,
        model_hash: &str,
        action_id: &str,
        state_machine_id: &str,
        inputs: &BTreeMap<String, Value>,
        options: &CheckOptions,
    ) -> Result<CheckResult, Error> {
        let inputs = self.named_to_wire(inputs)?;
        let mut capabilities = vec![CAPABILITY_CHECK];
        if options.performer.as_deref().is_some_and(|p| !p.is_empty()) {
            capabilities.push(CAPABILITY_PERFORMER);
        }
        self.require_all(&capabilities)?;
        let response: wire::CheckBehaviorResponse = self.gated_rpc(
            "CheckBehavior",
            wire::CheckBehaviorRequest {
                model_hash: model_hash.to_owned(),
                action_symbol_id: action_id.to_owned(),
                state_machine_symbol_id: state_machine_id.to_owned(),
                inputs,
                performer_symbol_id: options.performer.clone().unwrap_or_default(),
                check_property: options.properties.clone(),
                check_diverge: options.diverge.clone(),
                check_input: options.free_inputs.clone(),
                check_assume: options.assume.clone(),
                check_witness: options.witness,
                check_depth: options.depth,
                check_states: options.states,
                check_unroll: options.unroll,
                check_timeout: options.timeout,
                engine: options.engine.clone().unwrap_or_default(),
            },
            &capabilities,
        )?;
        if !response.error.is_empty() {
            return Err(Error::Execution {
                message: response.error,
                reason: FailureReason::Unspecified,
                diagnostics: Vec::new(),
                trace: Vec::new(),
                trace_dropped: 0,
                final_time: 0.0,
            });
        }
        Ok(CheckResult::from_wire(response))
    }

    /// Export the lowered graph of an action or state machine, and of every
    /// behavior it performs, as the canonical `graphs:1` JSON an external
    /// analysis engine is sent.
    pub fn export_graphs(&self, model_hash: &str, subject: &str) -> Result<Graphs, Error> {
        let capabilities = [CAPABILITY_EXPORT_GRAPHS];
        self.require_all(&capabilities)?;
        let response: wire::ExportGraphsResponse = self.gated_rpc(
            "ExportGraphs",
            wire::ExportGraphsRequest {
                model_hash: model_hash.to_owned(),
                subject: subject.to_owned(),
            },
            &capabilities,
        )?;
        Ok(Graphs::from_wire(response))
    }

    /// Render a named view with minimal ports.
    pub fn render_view(&self, model_hash: &str, view_name: &str) -> Result<RenderedView, Error> {
        self.render_view_with_ports(model_hash, view_name, RenderViewPorts::Minimal)
    }

    /// Render a named view with the requested port selection.
    pub fn render_view_with_ports(
        &self,
        model_hash: &str,
        view_name: &str,
        ports: RenderViewPorts,
    ) -> Result<RenderedView, Error> {
        self.render_view_showing(model_hash, view_name, ports, &[])
    }

    /// Render a named view with the requested port selection, showing the named
    /// optional notation elements (`"edge-labels"`, `"all"`, ...) besides those the
    /// view's rendering shows; the service refuses a name it does not know.
    pub fn render_view_showing(
        &self,
        model_hash: &str,
        view_name: &str,
        ports: RenderViewPorts,
        show: &[&str],
    ) -> Result<RenderedView, Error> {
        self.render_view_bounded(model_hash, view_name, ports, show, 0)
    }

    /// Render a named view as `render_view_showing` does, drawing `depth` levels
    /// of nested elements below each exposed element when `depth` is above 0,
    /// overriding the depth the view states.
    pub fn render_view_bounded(
        &self,
        model_hash: &str,
        view_name: &str,
        ports: RenderViewPorts,
        show: &[&str],
        depth: u32,
    ) -> Result<RenderedView, Error> {
        self.render_view_folded(
            model_hash,
            view_name,
            ports,
            show,
            depth,
            RenderViewCompartments::Positioned,
        )
    }

    /// Render a named view as `render_view_bounded` does, folding a tree's owned
    /// members into compartment rows of their owner as `compartments` says; a row
    /// is a node whose `compartment` names the compartment of its parent.
    pub fn render_view_folded(
        &self,
        model_hash: &str,
        view_name: &str,
        ports: RenderViewPorts,
        show: &[&str],
        depth: u32,
        compartments: RenderViewCompartments,
    ) -> Result<RenderedView, Error> {
        self.render_view_with_roles(
            model_hash,
            view_name,
            ports,
            show,
            depth,
            compartments,
            RenderViewRoles::Separate,
        )
    }

    /// Render a named view as `render_view_folded` does, drawing case actors and subjects as `roles`
    /// says; shared roles need `render_view_roles`.
    #[allow(clippy::too_many_arguments)]
    pub fn render_view_with_roles(
        &self,
        model_hash: &str,
        view_name: &str,
        ports: RenderViewPorts,
        show: &[&str],
        depth: u32,
        compartments: RenderViewCompartments,
        roles: RenderViewRoles,
    ) -> Result<RenderedView, Error> {
        self.render_view_with(
            model_hash,
            view_name,
            &RenderViewOptions {
                ports,
                show: show.iter().map(|s| (*s).to_owned()).collect(),
                depth,
                compartments,
                roles,
                ..RenderViewOptions::default()
            },
        )
    }

    /// Render a named view with full options, including written forms (`dot`, `svg`, `mermaid`,
    /// `markdown`, `html`, `asciidoc`) gated on `render_view_form` and `query_result_view`.
    pub fn render_view_with(
        &self,
        model_hash: &str,
        view_name: &str,
        options: &RenderViewOptions,
    ) -> Result<RenderedView, Error> {
        let mut capabilities = vec![crate::capabilities::CAPABILITY_RENDER_VIEW];
        if options.roles != RenderViewRoles::Separate {
            capabilities.push(crate::capabilities::CAPABILITY_RENDER_VIEW_ROLES);
        }
        if options.has_written_options() {
            capabilities.push(CAPABILITY_RENDER_VIEW_FORM);
        }
        if matches!(
            options.form.to_ascii_lowercase().as_str(),
            "html" | "asciidoc"
        ) {
            capabilities.push(CAPABILITY_QUERY_RESULT_VIEW);
        }
        self.require_all(&capabilities)?;
        let response = self.gated_rpc(
            "RenderView",
            wire::RenderViewRequest {
                model_hash: model_hash.to_owned(),
                view: view_name.to_owned(),
                ports: match options.ports {
                    RenderViewPorts::Minimal => String::new(),
                    RenderViewPorts::Full => "full".to_owned(),
                },
                show: options.show.clone(),
                depth: i32::try_from(options.depth).unwrap_or(i32::MAX),
                compartments: options.compartments.as_wire().to_owned(),
                roles: options.roles.as_wire().to_owned(),
                form: options.form.clone(),
                palette: options.palette.clone(),
                style: options.style.clone(),
                lines: options.lines.clone(),
                direction: options.direction.clone(),
                link: options.link.clone(),
                unplaced: options.unplaced.clone(),
            },
            &capabilities,
        )?;
        Ok(rendered_view_of(response))
    }

    fn run_capabilities(
        &self,
        schedule: Option<&str>,
        performer: Option<&str>,
        trace: Option<&'static str>,
    ) -> Result<Vec<&'static str>, Error> {
        let mut capabilities = schedule_capabilities(schedule);
        if performer.is_some_and(|p| !p.is_empty()) {
            capabilities.push(CAPABILITY_PERFORMER);
        }
        capabilities.extend(trace);
        self.require_all(&capabilities)?;
        Ok(capabilities)
    }

    /// The capability a unit system needs, required of the service: one ignoring the field
    /// would answer in the default units, which reads as a result in the system asked for.
    fn unit_system_capabilities(
        &self,
        unit_system: Option<&str>,
    ) -> Result<Vec<&'static str>, Error> {
        let capabilities = match unit_system {
            Some(system) if !system.is_empty() => vec![CAPABILITY_UNIT_SYSTEM],
            _ => Vec::new(),
        };
        self.require_all(&capabilities)?;
        Ok(capabilities)
    }

    fn run_action(
        &self,
        model_hash: &str,
        action_id: &str,
        inputs: &BTreeMap<String, Value>,
        options: &RunOptions,
        schedule: Option<&str>,
    ) -> Result<wire::ExecuteActionResponse, Error> {
        let inputs = self.named_to_wire(inputs)?;
        let mut capabilities = self.run_capabilities(
            schedule,
            options.performer.as_deref(),
            options.trace.then_some(CAPABILITY_ACTION_TRACE),
        )?;
        capabilities.extend(self.unit_system_capabilities(options.unit_system.as_deref())?);
        self.gated_rpc(
            "ExecuteAction",
            wire::ExecuteActionRequest {
                model_hash: model_hash.to_owned(),
                action_symbol_id: action_id.to_owned(),
                inputs,
                schedule: schedule.unwrap_or_default().to_owned(),
                performer_symbol_id: options.performer.clone().unwrap_or_default(),
                advance: options.advance,
                seed: options.seed,
                draws: options.draws.clone().unwrap_or_default(),
                clock_step: options.clock_step,
                trace: options.trace,
                events: options.events.clone(),
                unit_system: options.unit_system.clone().unwrap_or_default(),
            },
            &capabilities,
        )
    }

    fn run_state<S: AsRef<str>>(
        &self,
        model_hash: &str,
        machine_id: &str,
        events: &[S],
        options: &RunOptions,
        schedule: Option<&str>,
        trace: bool,
    ) -> Result<wire::ExecuteStateResponse, Error> {
        let capabilities = self.run_capabilities(
            schedule,
            options.performer.as_deref(),
            trace.then_some(CAPABILITY_STATE_TRACE),
        )?;
        self.gated_rpc(
            "ExecuteState",
            wire::ExecuteStateRequest {
                model_hash: model_hash.to_owned(),
                state_machine_symbol_id: machine_id.to_owned(),
                events: events.iter().map(|e| e.as_ref().to_owned()).collect(),
                schedule: schedule.unwrap_or_default().to_owned(),
                performer_symbol_id: options.performer.clone().unwrap_or_default(),
                trace,
                advance: options.advance,
                seed: options.seed,
                draws: options.draws.clone().unwrap_or_default(),
                clock_step: options.clock_step,
            },
            &capabilities,
        )
    }

    /// Execute an action once with `inputs` bound to its input parameters.
    pub fn execute_action(
        &self,
        model_hash: &str,
        action_id: &str,
        inputs: &BTreeMap<String, Value>,
        options: &RunOptions,
    ) -> Result<ActionRun, Error> {
        refuse_exploring(options.schedule.as_deref(), "explore_action")?;
        if !options.events.is_empty() && options.performer.as_deref().is_none_or(str::is_empty) {
            return Err(Error::InvalidRequest(
                "events are posted to the object performing the action: name one as performer"
                    .to_owned(),
            ));
        }
        let response = self.run_action(
            model_hash,
            action_id,
            inputs,
            options,
            options.schedule.as_deref(),
        )?;
        let wire = response.clone();
        let diagnostics = diagnostics_of(&response.diagnostics);
        let trace = response
            .trace
            .into_iter()
            .map(document_event_from_wire)
            .collect::<Result<Vec<_>, _>>()?;
        if !response.error.is_empty() {
            return Err(Error::Execution {
                message: response.error,
                reason: FailureReason::Unspecified,
                diagnostics,
                trace,
                trace_dropped: response.trace_dropped,
                final_time: response.final_time,
            });
        }
        Ok(ActionRun {
            outputs: value_map(&response.outputs)?,
            performer: value_map(&response.performer_attributes)?,
            final_time: response.final_time,
            diagnostics,
            trace,
            trace_dropped: response.trace_dropped,
            order_dependent: response.order_dependent.into_iter().collect(),
            wire,
        })
    }

    /// Execute an action once per valid order of its choice points; `schedule` is `explore` or
    /// `explore:runs=<n>,depth=<d>`, and `None` is `explore`.
    pub fn explore_action(
        &self,
        model_hash: &str,
        action_id: &str,
        inputs: &BTreeMap<String, Value>,
        options: &RunOptions,
    ) -> Result<Exploration, Error> {
        if options.trace || !options.events.is_empty() {
            return Err(Error::InvalidRequest(
                "a trace or events describe one run, not an exploration".to_owned(),
            ));
        }
        let schedule = options.schedule.as_deref().unwrap_or(SCHEDULE_EXPLORE);
        require_exploring(schedule)?;
        let response = self.run_action(model_hash, action_id, inputs, options, Some(schedule))?;
        exploration_of(ExploredResponse::Action(Box::new(response)))
    }

    /// Run a state machine once, dispatching `events` in order.
    pub fn execute_state<S: AsRef<str>>(
        &self,
        model_hash: &str,
        machine_id: &str,
        events: &[S],
        options: &RunOptions,
    ) -> Result<StateRun, Error> {
        refuse_exploring(options.schedule.as_deref(), "explore_state")?;
        refuse_option_events(options, "execute_state")?;
        refuse_option_unit_system(options, "execute_state")?;
        let response = self.run_state(
            model_hash,
            machine_id,
            events,
            options,
            options.schedule.as_deref(),
            options.trace,
        )?;
        let wire = response.clone();
        let diagnostics = diagnostics_of(&response.diagnostics);
        if !response.error.is_empty() {
            return Err(state_failure(response, diagnostics)?);
        }
        Ok(StateRun {
            states_visited: response.states_visited,
            final_context: value_map(&response.final_context)?,
            final_time: response.final_time,
            trace: response
                .trace
                .into_iter()
                .map(document_event_from_wire)
                .collect::<Result<_, _>>()?,
            trace_dropped: response.trace_dropped,
            diagnostics,
            order_dependent: response.order_dependent.into_iter().collect(),
            wire,
        })
    }

    /// Run a state machine once per valid order of its choice points, as [`Self::explore_action`].
    pub fn explore_state<S: AsRef<str>>(
        &self,
        model_hash: &str,
        machine_id: &str,
        events: &[S],
        options: &RunOptions,
    ) -> Result<Exploration, Error> {
        refuse_option_events(options, "explore_state")?;
        refuse_option_unit_system(options, "explore_state")?;
        let schedule = options.schedule.as_deref().unwrap_or(SCHEDULE_EXPLORE);
        require_exploring(schedule)?;
        if options.trace {
            return Err(Error::InvalidRequest(
                "a trace describes one run, not an exploration".to_owned(),
            ));
        }
        let response = self.run_state(
            model_hash,
            machine_id,
            events,
            options,
            Some(schedule),
            false,
        )?;
        exploration_of(ExploredResponse::State(Box::new(response)))
    }

    /// The engines the service registers, served or not.
    pub fn list_engines(&self) -> Result<Vec<EngineInfo>, Error> {
        self.engines(false)
    }

    /// The engines, each external one started once and checked against its manifest, as
    /// `sysml -engines -probe` does.
    pub fn probe_engines(&self) -> Result<Vec<EngineInfo>, Error> {
        self.engines(true)
    }

    fn engines(&self, probe: bool) -> Result<Vec<EngineInfo>, Error> {
        self.require_all(&[CAPABILITY_ENGINES])?;
        let response: wire::ListEnginesResponse = self.gated_rpc(
            "ListEngines",
            wire::ListEnginesRequest { probe },
            &[CAPABILITY_ENGINES],
        )?;
        Ok(response.engines.into_iter().map(EngineInfo::from).collect())
    }

    fn verification_capabilities(
        &self,
        engine: Option<&str>,
        question: Option<&str>,
    ) -> Result<Vec<&'static str>, Error> {
        let mut capabilities = vec![CAPABILITY_VERIFICATION];
        capabilities.extend(engine_capabilities(engine));
        capabilities.extend(question_capabilities(question));
        self.require_all(&capabilities)?;
        Ok(capabilities)
    }

    /// The capabilities a verification with its argument bindings needs: those of
    /// its engine and question, and `verification_arguments` once any is bound.
    fn verify_capabilities(&self, options: &VerifyOptions) -> Result<Vec<&'static str>, Error> {
        let mut capabilities =
            self.verification_capabilities(options.engine.as_deref(), options.question.as_deref())?;
        if !options.arguments.is_empty() || !options.named_arguments.is_empty() {
            self.require_all(&[CAPABILITY_VERIFICATION_ARGUMENTS])?;
            capabilities.push(CAPABILITY_VERIFICATION_ARGUMENTS);
            capabilities = with_values(capabilities);
        }
        Ok(capabilities)
    }

    /// Ask whether a constraint holds, as `%verify` does.
    pub fn verify_constraint(
        &self,
        model_hash: &str,
        constraint_id: &str,
        options: &VerifyOptions,
    ) -> Result<Verdict, Error> {
        let capabilities = self.verify_capabilities(options)?;
        let response: wire::VerifyConstraintResponse = self.gated_rpc(
            "VerifyConstraint",
            wire::VerifyConstraintRequest {
                model_hash: model_hash.to_owned(),
                symbol_id: constraint_id.to_owned(),
                subject_symbol_id: options.subject.clone().unwrap_or_default(),
                engine: engine_field(options.engine.as_deref()),
                question: question_field(options.question.as_deref()),
                arguments: self.values_to_wire(&options.arguments)?,
                named_arguments: self.named_to_wire(&options.named_arguments)?,
            },
            &capabilities,
        )?;
        single_verdict(
            response.verdict,
            &response.instances,
            &response.error,
            &response.diagnostics,
            &[],
            self.capabilities(),
        )
    }

    /// Ask whether a requirement holds of its subject, with the verdicts of the cases verifying it.
    pub fn verify_requirement(
        &self,
        model_hash: &str,
        requirement_id: &str,
        options: &VerifyOptions,
    ) -> Result<Verdict, Error> {
        let capabilities = self.verify_capabilities(options)?;
        let response: wire::VerifyRequirementResponse = self.gated_rpc(
            "VerifyRequirement",
            wire::VerifyRequirementRequest {
                model_hash: model_hash.to_owned(),
                symbol_id: requirement_id.to_owned(),
                subject_symbol_id: options.subject.clone().unwrap_or_default(),
                engine: engine_field(options.engine.as_deref()),
                question: question_field(options.question.as_deref()),
                arguments: self.values_to_wire(&options.arguments)?,
                named_arguments: self.named_to_wire(&options.named_arguments)?,
            },
            &capabilities,
        )?;
        single_verdict(
            response.verdict,
            &response.instances,
            &response.error,
            &response.diagnostics,
            &response.verification_verdicts,
            self.capabilities(),
        )
    }

    /// Ask whether the model's satisfaction assertions hold, as `%satisfy` does: those within
    /// `scope`, or every one the model states. `options.subject` must be `None`.
    pub fn verify_satisfaction(
        &self,
        model_hash: &str,
        scope: Option<&str>,
        options: &VerifyOptions,
    ) -> Result<Satisfaction, Error> {
        if let Some(subject) = &options.subject {
            return Err(Error::InvalidRequest(format!(
                "a satisfaction assertion names its own subject; {subject:?} cannot be given"
            )));
        }
        let capabilities =
            self.verification_capabilities(options.engine.as_deref(), options.question.as_deref())?;
        let response = self.gated_rpc(
            "VerifySatisfaction",
            wire::VerifySatisfactionRequest {
                model_hash: model_hash.to_owned(),
                symbol_id: scope.unwrap_or_default().to_owned(),
                engine: engine_field(options.engine.as_deref()),
                question: question_field(options.question.as_deref()),
            },
            &capabilities,
        )?;
        satisfaction_of(response, self.capabilities())
    }

    /// Check every assertion about an object of `part_id` and the objects it holds, as
    /// `%validate` does.
    pub fn validate_instance(
        &self,
        model_hash: &str,
        part_id: &str,
        engine: Option<&str>,
    ) -> Result<Validation, Error> {
        let capabilities = self.verification_capabilities(engine, None)?;
        let response = self.gated_rpc(
            "ValidateInstance",
            wire::ValidateInstanceRequest {
                model_hash: model_hash.to_owned(),
                symbol_id: part_id.to_owned(),
                engine: engine_field(engine),
            },
            &capabilities,
        )?;
        validation_of(response, self.capabilities())
    }

    /// Invoke a calculation with positional `arguments`, as `%calc` does.
    pub fn calc(
        &self,
        model_hash: &str,
        calc_id: &str,
        arguments: &[Value],
        engine: Option<&str>,
    ) -> Result<CalcResult, Error> {
        let options = CalcRunOptions {
            engine: engine.map(str::to_owned),
            unit_system: None,
        };
        self.calc_with(model_hash, calc_id, arguments, &options)
    }

    /// Invoke a calculation as [`Self::calc`] does, under `options`.
    pub fn calc_with(
        &self,
        model_hash: &str,
        calc_id: &str,
        arguments: &[Value],
        options: &CalcRunOptions,
    ) -> Result<CalcResult, Error> {
        let engine = options.engine.as_deref();
        let mut capabilities = self.verification_capabilities(engine, None)?;
        capabilities.extend(self.unit_system_capabilities(options.unit_system.as_deref())?);
        let arguments = self.values_to_wire(arguments)?;
        let response = self.gated_rpc(
            "EvaluateCalc",
            wire::EvaluateCalcRequest {
                model_hash: model_hash.to_owned(),
                symbol_id: calc_id.to_owned(),
                arguments,
                engine: engine_field(engine),
                unit_system: options.unit_system.clone().unwrap_or_default(),
            },
            &with_values(capabilities),
        )?;
        calc_of(response)
    }

    fn analysis_request(
        &self,
        model_hash: &str,
        case_id: &str,
        options: &AnalysisOptions,
        schedule: Option<&str>,
    ) -> Result<wire::RunAnalysisResponse, Error> {
        let mut capabilities = self.verification_capabilities(options.engine.as_deref(), None)?;
        let scheduled = schedule_capabilities(schedule);
        self.require_all(&scheduled)?;
        capabilities.extend(scheduled);
        capabilities.extend(self.unit_system_capabilities(options.unit_system.as_deref())?);
        let request = wire::RunAnalysisRequest {
            model_hash: model_hash.to_owned(),
            symbol_id: case_id.to_owned(),
            subject_symbol_id: options.subject.clone().unwrap_or_default(),
            arguments: self.values_to_wire(&options.arguments)?,
            named_arguments: self.named_to_wire(&options.named_arguments)?,
            schedule: schedule.unwrap_or_default().to_owned(),
            engine: engine_field(options.engine.as_deref()),
            tool_dry_run: options.tool_dry_run,
            unit_system: options.unit_system.clone().unwrap_or_default(),
        };
        self.gated_rpc("RunAnalysis", request, &with_values(capabilities))
    }

    /// Run an analysis case, as `%analysis` does.
    ///
    /// A run that failed but left something to inspect is [`Error::AnalysisRun`], carrying it.
    pub fn run_analysis(
        &self,
        model_hash: &str,
        case_id: &str,
        options: &AnalysisOptions,
    ) -> Result<AnalysisResult, Error> {
        refuse_exploring(options.schedule.as_deref(), "explore_analysis")?;
        if options.engine.as_deref() == Some(ENGINE_EXPLORE) {
            return Err(Error::InvalidRequest(
                "engine 'explore' answers with every outcome, not one run's result: use \
                 explore_analysis"
                    .to_owned(),
            ));
        }
        let response =
            self.analysis_request(model_hash, case_id, options, options.schedule.as_deref())?;
        analysis_of(response, self.capabilities())
    }

    /// Run an analysis case once per valid order of the choice points its actions meet;
    /// `options.schedule` is `explore` or `explore:runs=<n>,depth=<d>`, and `None` is `explore`.
    /// `options.engine` must be `None`.
    pub fn explore_analysis(
        &self,
        model_hash: &str,
        case_id: &str,
        options: &AnalysisOptions,
    ) -> Result<Exploration, Error> {
        let schedule = options.schedule.as_deref().unwrap_or(SCHEDULE_EXPLORE);
        require_exploring(schedule)?;
        if let Some(engine) = &options.engine {
            return Err(Error::InvalidRequest(format!(
                "an exploration runs every order itself; engine {engine:?} cannot be given"
            )));
        }
        let response = self.analysis_request(model_hash, case_id, options, Some(schedule))?;
        exploration_of(ExploredResponse::Analysis(Box::new(response)))
    }

    /// Run an analysis case or calc once per row of a parameter sweep over `ranges`.
    pub fn run_sweep(
        &self,
        model_hash: &str,
        target_id: &str,
        ranges: &[SweepRange],
        options: &SweepOptions,
    ) -> Result<SweepTable, Error> {
        let capabilities = self.verification_capabilities(options.engine.as_deref(), None)?;
        let ranges = ranges
            .iter()
            .map(|range| {
                Ok(wire::SweepRange {
                    parameter: range.parameter.clone(),
                    start: Some(value_to_wire(&range.start, self.capabilities())?),
                    end: Some(value_to_wire(&range.end, self.capabilities())?),
                    step: range
                        .step
                        .as_ref()
                        .map(|step| value_to_wire(step, self.capabilities()))
                        .transpose()?,
                })
            })
            .collect::<Result<_, Error>>()?;
        let request = wire::RunSweepRequest {
            model_hash: model_hash.to_owned(),
            symbol_id: target_id.to_owned(),
            subject_symbol_id: options.subject.clone().unwrap_or_default(),
            arguments: self.values_to_wire(&options.arguments)?,
            named_arguments: self.named_to_wire(&options.named_arguments)?,
            ranges,
            samples: options.samples,
            seed: options.seed,
            engine: engine_field(options.engine.as_deref()),
        };
        let response = self.gated_rpc("RunSweep", request, &with_values(capabilities))?;
        sweep_of(response, self.capabilities())
    }

    /// Runs an action, or a Simulation::MonteCarlo case, `options.runs` times,
    /// each in a context of its own, and tables what the runs observed.
    pub fn run_runs(&self, model_hash: &str, options: &RunsOptions) -> Result<RunsResult, Error> {
        let mut capabilities = vec![CAPABILITY_RUNS];
        if options.performer.is_some() {
            capabilities.push(CAPABILITY_PERFORMER);
        }
        capabilities.extend(engine_capabilities(options.engine.as_deref()));
        self.require_all(&capabilities)?;
        let request = wire::RunRunsRequest {
            model_hash: model_hash.to_owned(),
            action_symbol_id: options.action.clone().unwrap_or_default(),
            analysis_symbol_id: options.analysis.clone().unwrap_or_default(),
            inputs: self.named_to_wire(&options.inputs)?,
            performer_symbol_id: options.performer.clone().unwrap_or_default(),
            subject_symbol_id: options.subject.clone().unwrap_or_default(),
            arguments: self.values_to_wire(&options.arguments)?,
            named_arguments: self.named_to_wire(&options.named_arguments)?,
            runs: options.runs,
            seed: options.seed,
            draws: options.draws.clone().unwrap_or_default(),
            clock_step: options.clock_step,
            observe: options.observe.clone(),
            engine: engine_field(options.engine.as_deref()),
        };
        let response = self.gated_rpc("RunRuns", request, &with_values(capabilities))?;
        runs_of(response, self.capabilities())
    }

    /// Applies the SysMLValidation constraints, and those of the rule packages
    /// named, reflectively to every element of the model.
    pub fn self_check(
        &self,
        model_hash: &str,
        packages: &[String],
    ) -> Result<SelfCheckResult, Error> {
        let capabilities = vec![CAPABILITY_SELF_CHECK];
        self.require_all(&capabilities)?;
        let request = wire::SelfCheckRequest {
            model_hash: model_hash.to_owned(),
            self_check_package: packages.to_vec(),
        };
        let response = self.gated_rpc("SelfCheck", request, &capabilities)?;
        self_check_of(response)
    }

    /// Runs an analysis case once, over `options.ranges` or as a Monte Carlo
    /// sample of `options.runs`, and records the runs into the model.
    pub fn record_run(
        &self,
        model_hash: &str,
        case_id: &str,
        options: &RecordOptions,
    ) -> Result<Recording, Error> {
        let mut capabilities = vec![CAPABILITY_RECORD_RUN];
        capabilities.extend(engine_capabilities(options.engine.as_deref()));
        self.require_all(&capabilities)?;
        let ranges = options
            .ranges
            .iter()
            .map(|range| {
                Ok(wire::SweepRange {
                    parameter: range.parameter.clone(),
                    start: Some(value_to_wire(&range.start, self.capabilities())?),
                    end: Some(value_to_wire(&range.end, self.capabilities())?),
                    step: range
                        .step
                        .as_ref()
                        .map(|step| value_to_wire(step, self.capabilities()))
                        .transpose()?,
                })
            })
            .collect::<Result<_, Error>>()?;
        let request = wire::RecordRunRequest {
            model_hash: model_hash.to_owned(),
            analysis_symbol_id: case_id.to_owned(),
            subject_symbol_id: options.subject.clone().unwrap_or_default(),
            arguments: self.values_to_wire(&options.arguments)?,
            named_arguments: self.named_to_wire(&options.named_arguments)?,
            engine: engine_field(options.engine.as_deref()),
            record_into: options.into.clone().unwrap_or_default(),
            ranges,
            runs: options.runs,
            seed: options.seed,
            accept_documents: true,
        };
        let response = self.gated_rpc("RecordRun", request, &with_values(capabilities))?;
        recording_of(response, self.capabilities())
    }
}

/// One data file of [`Connection::import_data`].
#[derive(Clone, Debug, Default)]
pub struct DataImport {
    /// The file's name, which names its format by extension.
    pub name: String,
    /// The file's text, one row per element.
    pub content: String,
    /// Read the content as csv, tsv, json or jsonl rather than as the extension says.
    pub format: Option<String>,
    /// The JSON mapping onto elements and features the content is read by.
    pub map: Option<String>,
}

/// Options of [`Connection::import_data`].
#[derive(Clone, Debug, Default)]
pub struct DataImportOptions {
    /// What each row is made into, as `-import-as` reads it: `values`, the default, sets the
    /// features of the element the row names; nothing else is supported.
    pub import_as: Option<String>,
    /// Report the values the imports would set, changing nothing.
    pub dry_run: bool,
    /// Accept every edited document of a model of several.
    pub accept_documents: bool,
}

/// Options of [`Connection::import_diagram`].
#[derive(Clone, Debug, Default)]
pub struct DiagramImportOptions {
    /// The page imported, by the view's qualified name; the file's only page when unset.
    pub view: Option<String>,
    /// Write each annotation beside the element it is about rather than in the view's body.
    pub inline: bool,
    /// Report the edits and the notation they amount to, changing nothing.
    pub dry_run: bool,
    /// Accept every edited document of a model of several.
    pub accept_documents: bool,
    /// Let the file author the model as well, as `sysml -import-structure` does: a shape or line drawn
    /// is declared and an element whose cells were deleted is deleted. Needs `import_diagram_structure`.
    pub structure: bool,
}

/// Options of [`Connection::compare_results`]: which configurations, how many
/// runs, how seeded and what to observe.
#[derive(Clone, Debug, Default)]
pub struct CompareOptions {
    /// The configurations compared, by qualified or simple name; all when empty.
    pub actions: Vec<String>,
    /// Runs made of every configuration when positive; else its own numberOfRuns, or one.
    pub runs: i64,
    /// The seed the runs derive theirs from.
    pub seed: Option<u64>,
    /// The draw policy replacing every configuration's: random, min, max or average.
    pub draws: Option<String>,
    /// The clock step replacing every configuration's, in seconds; 0 is continuous.
    pub clock_step: Option<f64>,
    /// Stored observables compared, each with the feature of the run that answers it ("" for the default).
    pub observe: Vec<(String, String)>,
    /// The engine selection.
    pub engine: Option<String>,
}

impl Connection {
    /// Sets the feature values data files assign, one edit of the model per
    /// file, as `sysml -import` does.
    pub fn import_data(
        &self,
        model_hash: &str,
        imports: &[DataImport],
        options: &DataImportOptions,
    ) -> Result<ImportResult, Error> {
        let capabilities = vec![CAPABILITY_IMPORT_DATA];
        self.require_all(&capabilities)?;
        let request = wire::ImportDataRequest {
            model_hash: model_hash.to_owned(),
            imports: imports
                .iter()
                .map(|i| wire::DataImport {
                    name: i.name.clone(),
                    content: i.content.clone(),
                    import_format: i.format.clone().unwrap_or_default(),
                    import_map: i.map.clone().unwrap_or_default(),
                })
                .collect(),
            import_as: options.import_as.clone().unwrap_or_default(),
            import_dry_run: options.dry_run,
            accept_documents: options.accept_documents,
        };
        let response = self.gated_rpc("ImportData", request, &capabilities)?;
        import_result_of(response)
    }

    /// Imports an edited draw.io file of a view as layout annotations and
    /// renames, as `sysml -import-diagram` does; with `structure` the file authors the model too.
    pub fn import_diagram(
        &self,
        model_hash: &str,
        drawio: &str,
        options: &DiagramImportOptions,
    ) -> Result<DiagramImportResult, Error> {
        let mut capabilities = vec![CAPABILITY_IMPORT_DIAGRAM];
        if options.structure {
            capabilities.push(CAPABILITY_IMPORT_DIAGRAM_STRUCTURE);
        }
        self.require_all(&capabilities)?;
        let request = wire::ImportDiagramRequest {
            model_hash: model_hash.to_owned(),
            content: drawio.to_owned(),
            view: options.view.clone().unwrap_or_default(),
            inline: options.inline,
            dry_run: options.dry_run,
            accept_documents: options.accept_documents,
            structure: options.structure,
        };
        let response = self.gated_rpc("ImportDiagram", request, &capabilities)?;
        diagram_import_result_of(response)
    }

    /// Runs the configurations a SysML v1 tool's results sidecar indexes
    /// against the model and tables the tool's distributions beside the runs',
    /// as `sysml -compare-results` does.
    pub fn compare_results(
        &self,
        model_hash: &str,
        results: &str,
        options: &CompareOptions,
    ) -> Result<Comparison, Error> {
        let mut capabilities = vec![CAPABILITY_COMPARE_RESULTS];
        capabilities.extend(engine_capabilities(options.engine.as_deref()));
        self.require_all(&capabilities)?;
        let request = wire::CompareResultsRequest {
            model_hash: model_hash.to_owned(),
            results: results.to_owned(),
            actions: options.actions.clone(),
            runs: options.runs,
            seed: options.seed,
            draws: options.draws.clone().unwrap_or_default(),
            clock_step: options.clock_step,
            observe: options
                .observe
                .iter()
                .map(|(stored, feature)| wire::ObservablePair {
                    stored: stored.clone(),
                    feature: feature.clone(),
                })
                .collect(),
            engine: engine_field(options.engine.as_deref()),
        };
        let response = self.gated_rpc("CompareResults", request, &capabilities)?;
        comparison_of(response, self.capabilities())
    }
}

fn with_values(mut capabilities: Vec<&'static str>) -> Vec<&'static str> {
    capabilities.extend_from_slice(VALUE_CAPABILITIES);
    capabilities
}

fn state_failure(
    response: wire::ExecuteStateResponse,
    diagnostics: Vec<crate::domain::Diagnostic>,
) -> Result<Error, Error> {
    let trace = response
        .trace
        .into_iter()
        .map(document_event_from_wire)
        .collect::<Result<_, _>>()?;
    Ok(Error::Execution {
        message: response.error,
        reason: FailureReason::Unspecified,
        diagnostics,
        trace,
        trace_dropped: response.trace_dropped,
        final_time: response.final_time,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn schedules_and_engines_read_as_the_service_does() {
        assert!(explores(Some("explore")));
        assert!(explores(Some("explore:runs=3,depth=4")));
        assert!(!explores(Some("explorer")));
        assert!(!explores(None));
        assert!(refuse_exploring(Some("explore"), "explore_action").is_err());
        assert!(refuse_exploring(Some("random:seed=1"), "explore_action").is_ok());
        let posted = RunOptions {
            events: vec!["Go".to_owned()],
            ..Default::default()
        };
        assert!(refuse_option_events(&posted, "execute_state").is_err());
        assert!(refuse_option_events(&RunOptions::default(), "execute_state").is_ok());
        assert!(require_exploring("first").is_err());
        assert_eq!(engine_field(Some(ENGINE_AUTO)), "");
        assert_eq!(engine_field(Some("smt")), "smt");
        assert_eq!(question_field(Some(QUESTION_EVALUATE)), "");
        assert_eq!(engine_capabilities(None), Vec::<&str>::new());
        assert_eq!(
            engine_capabilities(Some(ENGINE_EXPLORE)),
            [CAPABILITY_ENGINES, CAPABILITY_SCHEDULE_EXPLORE]
        );
        assert_eq!(
            question_capabilities(Some("holds")),
            [CAPABILITY_VERIFICATION_QUESTIONS]
        );
        assert_eq!(
            schedule_capabilities(Some("explore")),
            [CAPABILITY_SCHEDULE, CAPABILITY_SCHEDULE_EXPLORE]
        );
    }

    #[test]
    fn failed_state_run_keeps_its_partial_trace() {
        let response = wire::ExecuteStateResponse {
            error: "state machine failed".to_owned(),
            trace: vec![wire::DocumentEvent {
                kind: "entry".to_owned(),
                time: Some(Box::new(wire::DocumentValue {
                    element_type: String::new(),
                    kind: Some(wire::document_value::Kind::RealValue(1.5)),
                })),
                state: "active".to_owned(),
                text: "enter: active".to_owned(),
                ..Default::default()
            }],
            trace_dropped: 2,
            ..Default::default()
        };

        let Error::Execution {
            message,
            trace,
            trace_dropped,
            ..
        } = state_failure(response, Vec::new()).unwrap()
        else {
            panic!("failed state run did not retain its execution error");
        };
        assert_eq!(message, "state machine failed");
        assert_eq!(trace.len(), 1);
        assert_eq!(trace[0].kind, "entry");
        assert_eq!(trace[0].state, "active");
        assert_eq!(trace_dropped, 2);
    }
}
