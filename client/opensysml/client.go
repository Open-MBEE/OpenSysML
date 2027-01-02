package opensysml

import (
	"context"
	"errors"
	"slices"
	"sync"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
)

// Client answers SysML v2 questions: parse, look up, evaluate, instantiate.
// New gives the default in-process implementation and Dial a remote one; both
// answer identically, which the conformance suite holds them to.
//
// A Client is safe for concurrent use: calls may be made from any number of
// goroutines, and each answer is the caller's own.
//
// The interface is sealed: implementations come from this package only, so a
// method can be added without breaking callers.
type Client interface {
	// ServerInfo reports the implementation's version and capabilities.
	ServerInfo(ctx context.Context) (*ServerInfo, error)

	// ListEngines lists the analysis engines the service answers with, in name
	// order, as `sysml -engines` does. Requires the engines capability.
	ListEngines(ctx context.Context, opts ...EngineOption) ([]EngineInfo, error)

	// ParseFile parses the model file at path. Diagnostics, including syntax
	// errors, arrive on the returned Model; only an unreadable path or an
	// invalid request fails the call.
	ParseFile(ctx context.Context, path string, opts ...ParseOption) (*Model, error)

	// ParseSource parses inline model source, SysML unless WithLanguage says
	// otherwise. Diagnostics arrive on the returned Model.
	ParseSource(ctx context.Context, content string, opts ...ParseOption) (*Model, error)

	// ParseFiles parses the model files at paths as one model, so a name one
	// file declares resolves in another and an import between them is
	// satisfied. Requires the parse_sources capability.
	ParseFiles(ctx context.Context, paths []string, opts ...ParseOption) (*Model, error)

	// ParseDocuments parses the documents named as one model, for files and
	// inline sources together. Requires the parse_sources capability.
	ParseDocuments(ctx context.Context, documents []Document, opts ...ParseOption) (*Model, error)

	// Diagnostics reports every diagnostic of the parsed model, parser and
	// semantic passes combined — the same list the Model already carries.
	Diagnostics(ctx context.Context, model *Model, opts ...DiagnosticsOption) ([]Diagnostic, error)

	// LookupSymbol finds a symbol by ByQualifiedName or ByElementID; with neither, one string read name
	// first, then as an id. An unknown name is a FailureError, an unknown model CodeNotFound.
	LookupSymbol(ctx context.Context, model *Model, symbolID string, opts ...SymbolOption) (*Symbol, error)

	// Evaluate evaluates a SysML expression against the parsed model. An
	// expression that does not parse or evaluate is a FailureError carrying
	// the diagnostics; an unknown model is CodeNotFound.
	Evaluate(ctx context.Context, model *Model, expression string, opts ...EvaluateOption) (Value, error)

	// Instantiate instantiates the named part or usage, answering the root
	// instance and everything reachable from it. An unknown symbol or a failed
	// instantiation is a FailureError; an unknown model is CodeNotFound.
	Instantiate(ctx context.Context, model *Model, symbolID string) (*Instantiation, error)

	// InstancePaths lists every root-relative path reaching the object ref
	// names among those the service holds for the model: from each object
	// Instantiate created, the features walked to reach it, aliases through
	// connector ends and reference usages included. An object no id or path
	// names is CodeNotFound, a malformed ref CodeInvalidArgument; requires the
	// instance_paths capability.
	InstancePaths(ctx context.Context, model *Model, ref ObjectRef) (*InstancePaths, error)

	// GetInstance fetches a held object by id or path with what it reaches, creating none;
	// CodeNotFound when nothing has the name. Requires the instance_fetch capability.
	GetInstance(ctx context.Context, model *Model, ref ObjectRef) (*Instantiation, error)

	// ExecuteAction executes the named action with the inputs given, bound by
	// parameter name, and reports the outputs it produced. A Complex input
	// requires the complex_values capability, an Array, Vector or
	// VectorQuantity input the structured_values one, a MeasurementRef input
	// the measurement_refs one, a Function input the function_values one, a Set
	// input the set_values one, a TensorQuantity input the tensor_values one and
	// a Metaobject input the metaobject_values one, checked before anything is
	// sent. WithSchedule selects the scheduling policy, which requires the
	// schedule capability, checked the same way.
	ExecuteAction(ctx context.Context, model *Model, actionSymbolID string, inputs map[string]Value, opts ...ExecuteOption) (*ActionRun, error)

	// ExecuteState runs the named state machine, feeding it the events in
	// order, and reports the states visited and the context left behind.
	// A FailureError from a traced run carries its partial trace and dropped count.
	// WithSchedule selects the scheduling policy, which requires the schedule
	// capability, checked before anything is sent.
	ExecuteState(ctx context.Context, model *Model, stateMachineSymbolID string, events []string, opts ...ExecuteOption) (*StateRun, error)

	// ExploreAction runs the action once per linearization of its choice points,
	// within the budget WithSchedule spells; needs schedule and schedule_explore.
	ExploreAction(ctx context.Context, model *Model, actionSymbolID string, inputs map[string]Value, opts ...ExecuteOption) (*Exploration, error)

	// ExploreState runs the state machine on the events once per linearization
	// of its choice points; an outcome is its final state, visits and values.
	ExploreState(ctx context.Context, model *Model, stateMachineSymbolID string, events []string, opts ...ExecuteOption) (*Exploration, error)

	// ExploreAnalysis runs the case once per linearization of its actions' choice
	// points, under the budget Schedule spells; an outcome is outputs plus verdicts.
	ExploreAnalysis(ctx context.Context, model *Model, symbolID string, opts ...AnalysisOption) (*Exploration, error)

	// VerifyConstraint evaluates the named constraint, optionally Against a
	// part to instantiate and check, WithEngine naming the engine that answers.
	// Requires the verification capability, and engines for a named engine,
	// checked before anything is sent.
	VerifyConstraint(ctx context.Context, model *Model, symbolID string, opts ...VerifyOption) (*Verification, error)

	// VerifyRequirement evaluates the named requirement, optionally Against a
	// part to instantiate and check, WithEngine naming the engine that answers.
	// Requires the verification capability, and engines for a named engine,
	// checked before anything is sent.
	VerifyRequirement(ctx context.Context, model *Model, symbolID string, opts ...VerifyOption) (*Verification, error)

	// VerifySatisfaction evaluates the satisfaction assertions the model
	// states — every one, or those of the symbol named — WithEngine naming the
	// engine that answers; the assertions name their own subjects, so Against
	// is an invalid argument. Requires the verification capability, and engines
	// for a named engine, checked before anything is sent.
	VerifySatisfaction(ctx context.Context, model *Model, symbolID string, opts ...VerifyOption) (*Satisfaction, error)

	// ValidateInstance instantiates the part or usage named and checks every
	// assertion about the object and the objects it holds — asserted constraints
	// and invariants, the requirements carried, and the satisfaction assertions
	// whose subjects are inside it — WithEngine naming the engine that answers;
	// the symbol named is the object validated, so Against is an invalid
	// argument. Requires the verification capability, and engines for a named
	// engine, checked before anything is sent.
	ValidateInstance(ctx context.Context, model *Model, symbolID string, opts ...VerifyOption) (*Validation, error)

	// EvaluateCalc invokes the named calculation with positional arguments, or,
	// given none, evaluates a calc usage from its own members. Requires the
	// verification capability, and the complex_values, structured_values,
	// measurement_refs, function_values, set_values, tensor_values or
	// metaobject_values capability for a Complex, a structured, a
	// MeasurementRef, a Function, a Set, a TensorQuantity or a Metaobject
	// argument, checked before anything is sent.
	EvaluateCalc(ctx context.Context, model *Model, symbolID string, arguments ...Value) (*Calculation, error)

	// Calculate is EvaluateCalc with options: CalcArguments bind the inputs and
	// CalcEngine names the engine that answers. Requires what EvaluateCalc
	// requires, and the engines capability for a named engine, checked before
	// anything is sent.
	Calculate(ctx context.Context, model *Model, symbolID string, opts ...CalcOption) (*Calculation, error)

	// RunAnalysis runs the named analysis case — a definition or a usage — and
	// reports its outputs with the verdict of its objective and of each
	// assertion in its body. Positional arguments bind its inputs in
	// declaration order; Against names its subject and Binding a parameter by
	// name; Schedule selects the scheduling policy and Engine the engine that
	// answers. Requires the verification capability, the complex_values or
	// structured_values capability for a Complex or a structured argument, the
	// schedule capability for a policy and engines for a named engine, checked
	// before anything is sent.
	RunAnalysis(ctx context.Context, model *Model, symbolID string, opts ...AnalysisOption) (*Analysis, error)
	// RunAction and RunMonteCarlo run an action or a Simulation::MonteCarlo case
	// repeatedly and table what the runs observed (runs capability).
	RunAction(ctx context.Context, model *Model, actionID string, count int64, opts ...RunsOption) (*Runs, error)
	RunMonteCarlo(ctx context.Context, model *Model, caseID string, count int64, opts ...RunsOption) (*Runs, error)
	// Sweep runs an analysis case or calc once per row of a parameter sweep; a
	// failed run is a row carrying its error. Requires the verification capability.
	Sweep(ctx context.Context, model *Model, symbolID string, ranges []SweepRange, opts ...SweepOption) (*Sweep, error)
	// SelfCheck applies the reflective SysMLValidation constraints to every
	// element of the model (self_check capability).
	SelfCheck(ctx context.Context, model *Model, rulePackages ...string) (*SelfCheck, error)
	// RecordRun runs an analysis case and records the runs into the model
	// (record_run capability).
	RecordRun(ctx context.Context, model *Model, caseID string, opts ...RecordOption) (*Recording, error)

	// Query selects the model's elements the query matches, in declaration
	// order. Requires the query capability.
	Query(ctx context.Context, model *Model, query Query) ([]QueryElement, error)

	// QueryOSLC selects elements with OSLC Query 3.0 parameter text. Requires
	// the oslc_query capability.
	QueryOSLC(ctx context.Context, model *Model, oslc string) ([]QueryElement, error)

	// QueryAsView is Query answering the selection with its QVTSView::QueryResult view; a path error
	// carries its view in the StatusError. Requires query_result_view.
	QueryAsView(ctx context.Context, model *Model, query Query) (*QueryAnswer, error)

	// QueryOSLCAsView is QueryOSLC answering as QueryAsView does.
	QueryOSLCAsView(ctx context.Context, model *Model, oslc string) (*QueryAnswer, error)

	// ElementProperties reads the named metamodel properties of one element, or all it carries, element being
	// the legacy one string: the form's own id first, then a name. Requires the element_properties capability.
	ElementProperties(ctx context.Context, model *Model, element string, properties ...string) (*ElementProperties, error)
	// ElementPropertiesByName is ElementProperties of the element a qualified name
	// resolves to, the name never read as an id.
	ElementPropertiesByName(ctx context.Context, model *Model, name string, properties ...string) (*ElementProperties, error)
	// ElementPropertiesByID is ElementProperties of the element carrying an element form
	// id or a symbol id, the id never read as a name.
	ElementPropertiesByID(ctx context.Context, model *Model, id string, properties ...string) (*ElementProperties, error)
	// InvokeOperation evaluates an operation the KerML or SysML metamodel declares on one element, by its
	// specification name ("specializes", "inheritedMemberships"), over the model with its implied relationships
	// included. element is named as ElementProperties names one. Needs CapabilityElementOperations.
	InvokeOperation(ctx context.Context, model *Model, element, operation string, arguments ...OperationArgument) (*OperationResult, error)
	// ElementPropertiesIncludingImplied is ElementProperties of the model with its implied relationships
	// included (KerML 8.3.2.1), as Convert's include-implied form writes it: every element states
	// isImpliedIncluded and owns the relationships the semantic constraints imply, so a succession's
	// unwritten source end has its ReferenceSubsetting. Needs CapabilityElementPropertiesImplied.
	ElementPropertiesIncludingImplied(ctx context.Context, model *Model, element string, properties ...string) (*ElementProperties, error)
	// ElementPropertiesByNameIncludingImplied is ElementPropertiesIncludingImplied of the element a
	// qualified name resolves to, the name never read as an id.
	ElementPropertiesByNameIncludingImplied(ctx context.Context, model *Model, name string, properties ...string) (*ElementProperties, error)
	// ElementPropertiesByIDIncludingImplied is ElementPropertiesIncludingImplied of the element carrying
	// an element form id or a symbol id, the id never read as a name.
	ElementPropertiesByIDIncludingImplied(ctx context.Context, model *Model, id string, properties ...string) (*ElementProperties, error)

	// RunDocumentQuery runs the named document query, binding its entry
	// parameters — to elements, scalars, or objects the service holds for the
	// model since Instantiate (Object) — and answers typed rows. Requires the
	// document_query capability.
	RunDocumentQuery(ctx context.Context, model *Model, queryID string, bindings ...Binding) (*Rows, error)

	// RunInlineDocumentQuery runs a query expression written in place of a named
	// query, as RunDocumentQuery runs one. Requires inline_document_query.
	RunInlineDocumentQuery(ctx context.Context, model *Model, expression string, bindings ...Binding) (*Rows, error)

	// RunDocumentQueryAsView is RunDocumentQuery whose Rows also carry the answer as a QVTSView::QueryResult
	// view; a path or model error carries its view in the StatusError. Requires query_result_view.
	RunDocumentQueryAsView(ctx context.Context, model *Model, queryID string, bindings ...Binding) (*Rows, error)

	// RunInlineDocumentQueryAsView is RunInlineDocumentQuery with the view, as
	// RunDocumentQueryAsView carries it.
	RunInlineDocumentQueryAsView(ctx context.Context, model *Model, expression string, bindings ...Binding) (*Rows, error)

	// RenderDocument renders the named document to Markdown, or to the form
	// WithDocumentForm names. Requires the render_document capability.
	RenderDocument(ctx context.Context, model *Model, documentID string, opts ...RenderDocumentOption) (string, error)

	// RenderView renders a declared view or targeted pseudo-view as diagram data, and with
	// WithForm as diagram source or a table too. Requires the render_view capability.
	RenderView(ctx context.Context, model *Model, viewName string, opts ...RenderViewOption) (*RenderedView, error)

	// ExportGraphs exports the lowered graph of an action or state machine,
	// and of every behavior it performs, as the canonical graphs:1 JSON an
	// external analysis engine is sent. Requires the export_graphs capability.
	ExportGraphs(ctx context.Context, model *Model, subject string) (*Graphs, error)
	// ImportData sets the feature values data files assign, one edit of the
	// model per file (import_data capability).
	ImportData(ctx context.Context, model *Model, imports []DataImport, opts ...ImportOption) (*ImportResult, error)
	// ImportDiagram imports an edited draw.io file of one of the model's views
	// as layout annotations and renames (import_diagram capability), and with
	// ImportDiagramStructure as declarations and deletions too (import_diagram_structure).
	ImportDiagram(ctx context.Context, model *Model, drawio string, opts ...ImportDiagramOption) (*DiagramImportResult, error)
	// CompareResults runs the configurations a tool's results sidecar indexes
	// and tables the tool's distributions beside the runs' (compare_results capability).
	CompareResults(ctx context.Context, model *Model, results string, opts ...CompareOption) (*Comparison, error)

	// CheckAction and CheckStateMachine search every schedule of a behavior for a
	// violated property, deadlock, failure or divergent final value (check capability).
	CheckAction(ctx context.Context, model *Model, actionID string, opts ...CheckOption) (*Check, error)
	CheckStateMachine(ctx context.Context, model *Model, stateMachineID string, opts ...CheckOption) (*Check, error)

	// Convert writes the model in another representation, from the source the
	// parse read, so WithFromFormat does not apply and is refused. Requires the
	// convert capability, and a model of one document. ConvertFile converts a
	// file the client never parsed.
	Convert(ctx context.Context, model *Model, to Format, opts ...ConvertOption) (*Conversion, error)

	// ConvertFile writes the model file at path in another representation,
	// inferring its notation from the extension unless WithFromFormat says
	// otherwise. A SysML v1 file (.xmi, .uml, .mdzip, or FormatXMI named) is
	// refused with CodeInvalidArgument: it is migrated by MigrateFile, not
	// converted. Requires the convert capability.
	ConvertFile(ctx context.Context, path string, to Format, opts ...ConvertOption) (*Conversion, error)

	// ConvertSource writes inline content in another representation. Name the
	// notation it is written in with WithFromFormat: there is no file extension
	// to read it from. A v1 format is refused as ConvertFile refuses it.
	// Requires the convert capability.
	ConvertSource(ctx context.Context, content string, to Format, opts ...ConvertOption) (*Conversion, error)

	// MigrateFile migrates the SysML v1 model at path — UML XMI, an Eclipse
	// UML2 .uml file or a .mdzip archive, inferred from the extension unless
	// WithV1Format says — to v2, written in the format to. Migration is not a
	// lossless conversion: every v1 element is mapped, approximated, left
	// unmapped or skipped, and the Migration's Report says which. Requires the
	// migrate capability.
	MigrateFile(ctx context.Context, path string, to Format, opts ...MigrateOption) (*Migration, error)

	// MigrateSource migrates a SysML v1 model carried inline, bytes since a
	// .mdzip archive is binary. Name its form with WithV1Format: there is no
	// file extension to read it from. Requires the migrate capability.
	MigrateSource(ctx context.Context, content []byte, to Format, opts ...MigrateOption) (*Migration, error)

	// ApplyEdits answers the model's source with every edit applied, or refuses
	// them all with an EditError. The edits target the model's first document —
	// its only one when parsed from a file or source — and a rename or cascade
	// delete follows references into every other document of the model, whose
	// rewritten notation the result lists. Requires the apply_edits and
	// edit_documents capabilities.
	ApplyEdits(ctx context.Context, model *Model, edits ...Edit) (*EditResult, error)

	// ApplyDocumentEdits is ApplyEdits with the edits targeting the document
	// named as the parse named it; empty names the first. A name the model has
	// no document under is CodeInvalidArgument. Requires the apply_edits and
	// edit_documents capabilities.
	ApplyDocumentEdits(ctx context.Context, model *Model, document string, edits ...Edit) (*EditResult, error)

	// Close waits for the calls in flight, then releases what the
	// implementation holds. The Client answers no further calls: each is
	// refused with CodeUnavailable. Closing twice is not an error.
	Close() error

	sealed()
}

// Document is one document of a multi-document parse: a file to read, or inline
// content under a name of the caller's choosing.
type Document struct {
	// Path is the file to read. Its extension says which notation it is, or that
	// it is a graph of the model (.json, or .ttl and .turtle, which require the
	// parse_graph_formats capability). Content, Name and Language are ignored when it is set.
	Path string
	// Content is inline model source, parsed when Path is empty.
	Content string
	// Name is what diagnostics call inline content, and the name it is indexed
	// under. Two documents of one model may not share a name. Empty names it by
	// its position in the parse.
	Name string
	// Language is what inline content is written in, SysML when empty. Requires the
	// inline_language capability when set, and parse_graph_formats for a graph.
	Language Language
}

// File is the document read from path.
func File(path string) Document { return Document{Path: path} }

// Source is inline content as a document reported by name.
func Source(name, content string) Document {
	return Document{Name: name, Content: content}
}

// ParseOption configures the parse calls.
type ParseOption func(*parseOptions)

type parseOptions struct {
	language string
	strict   bool
	base     string
	keep     *bool
}

// WithBaseModel relates ParseDocuments to a previous model of the same documents, so
// Model.Affected names the documents whose results may differ; requires parse_sources_affected.
func WithBaseModel(base *Model) ParseOption {
	hash := ""
	if base != nil {
		hash = base.Hash
	}
	return func(o *parseOptions) { o.base = hash }
}

// WithKeep(false) answers a transient parse without evicting or promoting a cached
// model; omitting it keeps the model. Requires parse_sources_keep.
func WithKeep(keep bool) ParseOption {
	return func(o *parseOptions) { o.keep = &keep }
}

// WithLanguage names what inline content is written in: LanguageSysML (the
// default) or LanguageKerML notation, or a graph of the model as LanguageAPIJSON
// or LanguageTurtle. File parsing infers it from the file extension instead.
func WithLanguage(language Language) ParseOption {
	return func(o *parseOptions) { o.language = string(language) }
}

// WithStrictConformance asks for the source to be judged as conforming SysML
// v2: notation no pinned production admits is an error rather than a warning.
// Requires the strict_conformance capability.
func WithStrictConformance() ParseOption {
	return func(o *parseOptions) { o.strict = true }
}

// EvaluateOption configures Evaluate.
type EvaluateOption func(*evaluateOptions)

type evaluateOptions struct {
	contextSymbolID string
	subjectSymbolID string
	unitSystem      string
}

// WithUnitSystem reports every computed quantity in one unit system, "si" or
// "us-customary"; no value or verdict depends on it. Needs CapabilityUnitSystem.
func WithUnitSystem(system string) EvaluateOption {
	return func(o *evaluateOptions) { o.unitSystem = system }
}

// WithContextSymbol names the symbol whose scope the expression's names are
// resolved in.
func WithContextSymbol(symbolID string) EvaluateOption {
	return func(o *evaluateOptions) { o.contextSymbolID = symbolID }
}

// WithSubject names a symbol to instantiate and evaluate against, so a feature
// reads that object's value rather than the declared default. Requires the
// evaluate_subject capability.
func WithSubject(symbolID string) EvaluateOption {
	return func(o *evaluateOptions) { o.subjectSymbolID = symbolID }
}

// caller is the transport behind a client: the in-process service or a remote
// one, speaking the same protobuf request and response types so both run the
// one service implementation.
type caller interface {
	serverInfo(ctx context.Context) (*pb.ServerInfoResponse, error)
	listEngines(ctx context.Context, req *pb.ListEnginesRequest) (*pb.ListEnginesResponse, error)
	parseFile(ctx context.Context, req *pb.ParseFileRequest) (*pb.ParseFileResponse, error)
	parseSources(ctx context.Context, req *pb.ParseSourcesRequest) (*pb.ParseSourcesResponse, error)
	getSymbol(ctx context.Context, req *pb.GetSymbolRequest) (*pb.SymbolResponse, error)
	getDiagnostics(ctx context.Context, req *pb.DiagnosticsRequest) (*pb.DiagnosticsResponse, error)
	evaluate(ctx context.Context, req *pb.EvaluateRequest) (*pb.EvaluateResponse, error)
	instantiate(ctx context.Context, req *pb.InstantiateRequest) (*pb.InstantiateResponse, error)
	instancePaths(ctx context.Context, req *pb.InstancePathsRequest) (*pb.InstancePathsResponse, error)
	getInstance(ctx context.Context, req *pb.GetInstanceRequest) (*pb.GetInstanceResponse, error)
	executeAction(ctx context.Context, req *pb.ExecuteActionRequest) (*pb.ExecuteActionResponse, error)
	executeState(ctx context.Context, req *pb.ExecuteStateRequest) (*pb.ExecuteStateResponse, error)
	verifyConstraint(ctx context.Context, req *pb.VerifyConstraintRequest) (*pb.VerifyConstraintResponse, error)
	verifyRequirement(ctx context.Context, req *pb.VerifyRequirementRequest) (*pb.VerifyRequirementResponse, error)
	verifySatisfaction(ctx context.Context, req *pb.VerifySatisfactionRequest) (*pb.VerifySatisfactionResponse, error)
	validateInstance(ctx context.Context, req *pb.ValidateInstanceRequest) (*pb.ValidateInstanceResponse, error)
	evaluateCalc(ctx context.Context, req *pb.EvaluateCalcRequest) (*pb.EvaluateCalcResponse, error)
	runAnalysis(ctx context.Context, req *pb.RunAnalysisRequest) (*pb.RunAnalysisResponse, error)
	runSweep(ctx context.Context, req *pb.RunSweepRequest) (*pb.RunSweepResponse, error)
	runRuns(ctx context.Context, req *pb.RunRunsRequest) (*pb.RunRunsResponse, error)
	selfCheck(ctx context.Context, req *pb.SelfCheckRequest) (*pb.SelfCheckResponse, error)
	recordRun(ctx context.Context, req *pb.RecordRunRequest) (*pb.RecordRunResponse, error)
	query(ctx context.Context, req *pb.QueryRequest) (*pb.QueryResponse, error)
	getElementProperties(ctx context.Context, req *pb.GetElementPropertiesRequest) (*pb.GetElementPropertiesResponse, error)
	invokeElementOperation(ctx context.Context, req *pb.InvokeElementOperationRequest) (*pb.InvokeElementOperationResponse, error)
	runDocumentQuery(ctx context.Context, req *pb.RunDocumentQueryRequest) (*pb.RunDocumentQueryResponse, error)
	renderDocument(ctx context.Context, req *pb.RenderDocumentRequest) (*pb.RenderDocumentResponse, error)
	renderView(ctx context.Context, req *pb.RenderViewRequest) (*pb.RenderViewResponse, error)
	exportGraphs(ctx context.Context, req *pb.ExportGraphsRequest) (*pb.ExportGraphsResponse, error)
	importData(ctx context.Context, req *pb.ImportDataRequest) (*pb.ImportDataResponse, error)
	importDiagram(ctx context.Context, req *pb.ImportDiagramRequest) (*pb.ImportDiagramResponse, error)
	compareResults(ctx context.Context, req *pb.CompareResultsRequest) (*pb.CompareResultsResponse, error)
	checkBehavior(ctx context.Context, req *pb.CheckBehaviorRequest) (*pb.CheckBehaviorResponse, error)
	convert(ctx context.Context, req *pb.ConvertRequest) (*pb.ConvertResponse, error)
	migrate(ctx context.Context, req *pb.MigrateRequest) (*pb.MigrateResponse, error)
	applyEdits(ctx context.Context, req *pb.ApplyEditsRequest) (*pb.ApplyEditsResponse, error)
	close() error
}

// client is the one Client implementation, over either caller.
type client struct {
	caller caller

	mu     sync.Mutex
	closed bool
	// calls counts the calls admitted that are not over yet, and idle closes
	// once a closed client has none left.
	calls int
	idle  chan struct{}
	// released closes once Close has released the implementation.
	released chan struct{}
	// info is the service's answer to ServerInfo, kept once a preflight asks
	// for it: a service does not change build while a client is open to it.
	info *ServerInfo
}

func (c *client) sealed() { /* marker: Client is closed to outside implementations */ }

// begin admits a call on an open Client and refuses one on a closed Client,
// the way a closed connection refuses one. The caller runs the returned func
// when the call is over: Close waits for every call it admitted.
func (c *client) begin() (done func(), err error) {
	return c.admit(false)
}

// within admits a step of a call already admitted, such as its preflight's
// ServerInfo: a closing Client refuses it only once no call is left in flight.
func (c *client) within() (done func(), err error) {
	return c.admit(true)
}

func (c *client) admit(inCall bool) (done func(), err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed && (!inCall || c.calls == 0) {
		return nil, &StatusError{Code: CodeUnavailable, Message: "the client is closed"}
	}
	c.calls++
	return c.end, nil
}

func (c *client) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls--
	if c.closed && c.calls == 0 {
		close(c.idle)
	}
}

func (c *client) ServerInfo(ctx context.Context) (*ServerInfo, error) {
	return c.askServerInfo(ctx, c.begin)
}

// askServerInfo asks the service for its ServerInfo as a call admit lets in.
func (c *client) askServerInfo(ctx context.Context, admit func() (func(), error)) (*ServerInfo, error) {
	done, err := admit()
	if err != nil {
		return nil, err
	}
	defer done()
	resp, err := c.caller.serverInfo(ctx)
	if err != nil {
		return nil, err
	}
	return &ServerInfo{
		Version:      resp.Version,
		Capabilities: append([]string(nil), resp.Capabilities...),
	}, nil
}

func (c *client) ParseFile(ctx context.Context, path string, opts ...ParseOption) (*Model, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	req, err := parseRequest(opts)
	if err != nil {
		return nil, err
	}
	req.Source = &pb.ParseFileRequest_FilePath{FilePath: path}
	return c.parse(ctx, req)
}

func (c *client) ParseSource(ctx context.Context, content string, opts ...ParseOption) (*Model, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	req, err := parseRequest(opts)
	if err != nil {
		return nil, err
	}
	req.Source = &pb.ParseFileRequest_Content{Content: content}
	return c.parse(ctx, req)
}

func (c *client) ParseFiles(ctx context.Context, paths []string, opts ...ParseOption) (*Model, error) {
	documents := make([]Document, 0, len(paths))
	for _, path := range paths {
		documents = append(documents, File(path))
	}
	return c.ParseDocuments(ctx, documents, opts...)
}

func (c *client) ParseDocuments(ctx context.Context, documents []Document, opts ...ParseOption) (*Model, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	if len(documents) == 0 {
		return nil, &StatusError{Code: CodeInvalidArgument, Message: "parse needs at least one document"}
	}
	var options parseOptions
	for _, opt := range opts {
		opt(&options)
	}
	if options.base != "" {
		if err := c.requireCapabilities(ctx, CapabilityParseSourcesAffected); err != nil {
			return nil, err
		}
	}
	if options.keep != nil {
		if err := c.requireCapabilities(ctx, CapabilityParseSourcesKeep); err != nil {
			return nil, err
		}
	}
	req := &pb.ParseSourcesRequest{
		Documents:         make([]*pb.SourceDocument, 0, len(documents)),
		StrictConformance: options.strict,
		BaseModelHash:     options.base,
		Keep:              options.keep,
	}
	for _, doc := range documents {
		pbDoc := &pb.SourceDocument{}
		if doc.Path != "" {
			pbDoc.Source = &pb.SourceDocument_FilePath{FilePath: doc.Path}
		} else {
			language := string(doc.Language)
			if language == "" {
				language = options.language
			}
			pbDoc.Source = &pb.SourceDocument_Content{Content: doc.Content}
			pbDoc.Name = doc.Name
			pbDoc.Language = language
		}
		req.Documents = append(req.Documents, pbDoc)
	}
	needed := []string{CapabilityParseSources}
	if req.StrictConformance {
		needed = append(needed, CapabilityStrictConformance)
	}
	if slices.ContainsFunc(req.Documents, func(doc *pb.SourceDocument) bool { return doc.Language != "" }) {
		needed = append(needed, CapabilityInlineLanguage)
	}
	if slices.ContainsFunc(req.Documents, func(doc *pb.SourceDocument) bool {
		return isGraphPath(doc.GetFilePath()) || Language(doc.Language).isGraph()
	}) {
		needed = append(needed, CapabilityParseGraphFormats)
	}
	if err := c.requireCapabilities(ctx, needed...); err != nil {
		return nil, err
	}
	resp, err := c.caller.parseSources(ctx, req)
	if err != nil {
		return nil, err
	}
	diagnostics := diagnosticsFromProto(resp.Diagnostics)
	if resp.Error != "" {
		return nil, &FailureError{Op: "ParseDocuments", Message: resp.Error, Diagnostics: diagnostics}
	}
	roots := make([]*Symbol, 0, len(resp.Roots))
	for _, root := range resp.Roots {
		roots = append(roots, symbolFromProto(root))
	}
	model := &Model{Hash: resp.ModelHash, Roots: roots, Diagnostics: diagnostics, Affected: resp.Affected}
	if len(roots) > 0 {
		model.Root = roots[0]
	}
	return model, nil
}

func parseRequest(opts []ParseOption) (*pb.ParseFileRequest, error) {
	var options parseOptions
	for _, opt := range opts {
		opt(&options)
	}
	if options.base != "" {
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "WithBaseModel applies to ParseDocuments: a model of one document has no documents to relate",
		}
	}
	if options.keep != nil {
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "WithKeep applies to ParseDocuments: a model of one document is always kept",
		}
	}
	return &pb.ParseFileRequest{
		Language:          options.language,
		StrictConformance: options.strict,
	}, nil
}

func (c *client) parse(ctx context.Context, req *pb.ParseFileRequest) (*Model, error) {
	var needed []string
	if req.StrictConformance {
		needed = append(needed, CapabilityStrictConformance)
	}
	if _, inline := req.Source.(*pb.ParseFileRequest_Content); inline && req.Language != "" {
		needed = append(needed, CapabilityInlineLanguage)
		if Language(req.Language).isGraph() {
			needed = append(needed, CapabilityParseGraphFormats)
		}
	}
	if isGraphPath(req.GetFilePath()) {
		needed = append(needed, CapabilityParseGraphFormats)
	}
	if len(needed) > 0 {
		if err := c.requireCapabilities(ctx, needed...); err != nil {
			return nil, err
		}
	}
	resp, err := c.caller.parseFile(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "ParseFile", Message: resp.Error, Diagnostics: diagnosticsFromProto(resp.Diagnostics)}
	}
	root := symbolFromProto(resp.Root)
	return &Model{
		Hash:        resp.ModelHash,
		Root:        root,
		Roots:       []*Symbol{root},
		Diagnostics: diagnosticsFromProto(resp.Diagnostics),
	}, nil
}

// DiagnosticsOption selects the lints Diagnostics reports. Options run in order over the request sent, after
// ModelHash is set, so one written outside this package can overwrite it and ask about another model.
type DiagnosticsOption func(*pb.DiagnosticsRequest)

// DisableLint leaves the named lint codes out, as sysml -disable-lint does.
func DisableLint(codes ...string) DiagnosticsOption {
	return func(req *pb.DiagnosticsRequest) { req.DisableLint = append(req.DisableLint, codes...) }
}

// EnableLint keeps the named opt-in lint codes in, as sysml -enable-lint does.
func EnableLint(codes ...string) DiagnosticsOption {
	return func(req *pb.DiagnosticsRequest) { req.EnableLint = append(req.EnableLint, codes...) }
}

func (c *client) Diagnostics(ctx context.Context, model *Model, opts ...DiagnosticsOption) ([]Diagnostic, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	hash, err := modelHash(model)
	if err != nil {
		return nil, err
	}
	req := &pb.DiagnosticsRequest{ModelHash: hash}
	for _, opt := range opts {
		opt(req)
	}
	resp, err := c.caller.getDiagnostics(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "Diagnostics", Message: resp.Error}
	}
	return diagnosticsFromProto(resp.Diagnostics), nil
}

// SymbolOption widens what LookupSymbol asks the service to report. Options run in order over the request sent, after
// ModelHash, SymbolId and ResolveName are set, so one written outside this package can overwrite them (README, Stability).
type SymbolOption func(*pb.GetSymbolRequest)

// WithLibraryMembers lists the members inherited from standard-library content
// too, which are otherwise only counted in Symbol.WithheldLibraryMembers.
func WithLibraryMembers() SymbolOption {
	return func(req *pb.GetSymbolRequest) { req.IncludeLibraryMembers = true }
}

// ByReportedID is the legacy form of ByElementID: the string is read as a declared name
// first, then as an id, so a declaration spelled like a generated id shadows its element.
func ByReportedID() SymbolOption {
	return func(req *pb.GetSymbolRequest) { req.ResolveName = false }
}

// ByQualifiedName has LookupSymbol read the string as a qualified name and nothing else,
// resolved from the root namespace; a service without the capability reads it name first.
func ByQualifiedName() SymbolOption {
	return func(req *pb.GetSymbolRequest) { req.Lookup = pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME }
}

// ByElementID has LookupSymbol read the string as an id the service reported (a child's, a
// member's) and nothing else; a service without the capability reads it as ByReportedID does.
func ByElementID() SymbolOption {
	return func(req *pb.GetSymbolRequest) { req.Lookup = pb.LookupKind_LOOKUP_KIND_ELEMENT_ID }
}

// AsMemberOf reports the symbol's direction relative to the type with the given id, which a
// conjugated port typing reverses; it needs the "symbol_member_direction" capability.
func AsMemberOf(typeID string) SymbolOption {
	return func(req *pb.GetSymbolRequest) { req.MemberOf = typeID }
}

// WithProperties derives the named metamodel properties ("sourceFeature", "ownedMember") for the
// symbol into Symbol.Properties, as ElementProperties answers them; it needs "symbol_derived_reads".
func WithProperties(names ...string) SymbolOption {
	return func(req *pb.GetSymbolRequest) { req.Properties = append(req.Properties, names...) }
}

// WithImpliedProperties derives WithProperties' answers over the model with its implied
// relationships included; it needs the "element_properties_implied" capability.
func WithImpliedProperties() SymbolOption {
	return func(req *pb.GetSymbolRequest) { req.IncludeImplied = true }
}

// WithAllSupertypes lists every direct and indirect supertype in Symbol.AllSupertypes; it needs
// the "symbol_derived_reads" capability.
func WithAllSupertypes() SymbolOption {
	return func(req *pb.GetSymbolRequest) { req.AllSupertypes = true }
}

func (c *client) LookupSymbol(ctx context.Context, model *Model, symbolID string, opts ...SymbolOption) (*Symbol, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	hash, err := modelHash(model)
	if err != nil {
		return nil, err
	}
	req := &pb.GetSymbolRequest{ModelHash: hash, SymbolId: symbolID, ResolveName: true}
	for _, opt := range opts {
		opt(req)
	}
	if req.IncludeLibraryMembers {
		if err := c.requireCapabilities(ctx, CapabilitySymbolMembers); err != nil {
			return nil, err
		}
	}
	info, err := c.serverInfo(ctx)
	if err != nil {
		return nil, err
	}
	if req.Lookup != pb.LookupKind_LOOKUP_KIND_UNSPECIFIED {
		// The legacy form of a stated kind, for a service that ignores it.
		req.ResolveName = req.Lookup == pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME
		if !info.Has(CapabilitySymbolLookupKind) {
			req.Lookup = pb.LookupKind_LOOKUP_KIND_UNSPECIFIED
		}
	}
	// A service without the capability reads every id as one it reported.
	req.ResolveName = req.ResolveName && info.Has(CapabilitySymbolNameResolution)
	if req.MemberOf != "" {
		if err := c.requireCapabilities(ctx, CapabilitySymbolMemberDirection); err != nil {
			return nil, err
		}
	}
	if len(req.Properties) > 0 || req.AllSupertypes {
		needed := []string{CapabilitySymbolDerivedReads}
		if req.IncludeImplied && len(req.Properties) > 0 {
			needed = append(needed, CapabilityElementPropertiesImplied)
		}
		if err := c.requireCapabilities(ctx, needed...); err != nil {
			return nil, err
		}
	}
	resp, err := c.caller.getSymbol(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "LookupSymbol", Message: resp.Error}
	}
	symbol := symbolFromProto(resp.Symbol)
	for _, excluded := range resp.ExcludedDocuments {
		symbol.ExcludedDocuments = append(symbol.ExcludedDocuments, ExcludedDocument{Document: excluded.Document, Error: excluded.Error})
	}
	return symbol, nil
}

// requireUnitSystem refuses to send a unit system to a service without the unit_system
// capability, which would answer in the default units as if they were the system asked for.
func (c *client) requireUnitSystem(ctx context.Context, system string) error {
	if system == "" {
		return nil
	}
	return c.requireCapabilities(ctx, CapabilityUnitSystem)
}

func (c *client) Evaluate(ctx context.Context, model *Model, expression string, opts ...EvaluateOption) (Value, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	hash, err := modelHash(model)
	if err != nil {
		return nil, err
	}
	var options evaluateOptions
	for _, opt := range opts {
		opt(&options)
	}
	if options.subjectSymbolID != "" {
		if err := c.requireCapabilities(ctx, CapabilityEvaluateSubject); err != nil {
			return nil, err
		}
	}
	if err := c.requireUnitSystem(ctx, options.unitSystem); err != nil {
		return nil, err
	}
	resp, err := c.caller.evaluate(ctx, &pb.EvaluateRequest{
		ModelHash:       hash,
		Expression:      expression,
		ContextSymbolId: options.contextSymbolID,
		SubjectSymbolId: options.subjectSymbolID,
		UnitSystem:      options.unitSystem,
	})
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "Evaluate", Message: resp.Error, Diagnostics: diagnosticsFromProto(resp.Diagnostics)}
	}
	return valueFromProto(resp.Result), nil
}

func (c *client) Instantiate(ctx context.Context, model *Model, symbolID string) (*Instantiation, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	hash, err := modelHash(model)
	if err != nil {
		return nil, err
	}
	resp, err := c.caller.instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: symbolID})
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "Instantiate", Message: resp.Error, Diagnostics: diagnosticsFromProto(resp.Diagnostics)}
	}
	return instantiationFromProto(resp.Instance, resp.Instances, resp.Diagnostics), nil
}

func (c *client) GetInstance(ctx context.Context, model *Model, ref ObjectRef) (*Instantiation, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	hash, err := modelHash(model)
	if err != nil {
		return nil, err
	}
	if err := c.requireCapabilities(ctx, CapabilityInstanceFetch); err != nil {
		return nil, err
	}
	resp, err := c.caller.getInstance(ctx, &pb.GetInstanceRequest{
		ModelHash: hash,
		Object:    &pb.DocumentObject{InstanceId: ref.InstanceID, Path: ref.Path, Generation: ref.Generation},
	})
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "GetInstance", Message: resp.Error, Diagnostics: diagnosticsFromProto(resp.Diagnostics)}
	}
	return instantiationFromProto(resp.Instance, resp.Instances, resp.Diagnostics), nil
}

func (c *client) InstancePaths(ctx context.Context, model *Model, ref ObjectRef) (*InstancePaths, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	hash, err := modelHash(model)
	if err != nil {
		return nil, err
	}
	if err := c.requireCapabilities(ctx, CapabilityInstancePaths); err != nil {
		return nil, err
	}
	resp, err := c.caller.instancePaths(ctx, &pb.InstancePathsRequest{
		ModelHash: hash,
		Object:    &pb.DocumentObject{InstanceId: ref.InstanceID, Path: ref.Path, Generation: ref.Generation},
	})
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "InstancePaths", Message: resp.Error, Diagnostics: diagnosticsFromProto(resp.Diagnostics)}
	}
	return instancePathsFromProto(resp), nil
}

// Close releases the implementation once: a second call is a no-op, so a
// deferred Close beside an explicit one is safe. A call that began before Close
// runs to its end first; one that begins after it is refused.
func (c *client) Close() error {
	c.mu.Lock()
	if c.closed {
		released := c.released
		c.mu.Unlock()
		<-released
		return nil
	}
	c.closed = true
	c.idle, c.released = make(chan struct{}), make(chan struct{})
	if c.calls == 0 {
		close(c.idle)
	}
	c.mu.Unlock()
	<-c.idle
	defer close(c.released)
	return c.caller.close()
}

// modelHash is the hash a call sends for a model, refusing a model that names
// none here rather than sending a hash the service cannot know.
func modelHash(model *Model) (string, error) {
	if model == nil {
		return "", &StatusError{Code: CodeInvalidArgument, Message: "model is nil"}
	}
	if model.Hash == "" {
		return "", &StatusError{Code: CodeInvalidArgument, Message: "model carries no hash: it did not come from a parse call"}
	}
	return model.Hash, nil
}

// call is the shared preamble of every model operation: a live client, whose
// done the caller runs when the call is over, and the hash the model is named by.
func (c *client) call(model *Model) (hash string, done func(), err error) {
	done, err = c.begin()
	if err != nil {
		return "", nil, err
	}
	hash, err = modelHash(model)
	if err != nil {
		done()
		return "", nil, err
	}
	return hash, done, nil
}

// requireValueCapabilities refuses to send a value of a kind whose capability
// the service lacks — a Complex without complex_values, an Array, Vector or
// VectorQuantity without structured_values, a MeasurementRef without
// measurement_refs, a Function without function_values, a Set without
// set_values, a TensorQuantity without tensor_values, a Metaobject without
// metaobject_values — which would read it as null rather than refuse it.
func (c *client) requireValueCapabilities(ctx context.Context, values ...Value) error {
	var needed []string
	if slices.ContainsFunc(values, carriesComplex) {
		needed = append(needed, CapabilityComplexValues)
	}
	if slices.ContainsFunc(values, carriesStructured) {
		needed = append(needed, CapabilityStructuredValues)
	}
	if slices.ContainsFunc(values, carriesMeasurementRef) {
		needed = append(needed, CapabilityMeasurementRefs)
	}
	if slices.ContainsFunc(values, carriesFunction) {
		needed = append(needed, CapabilityFunctionValues)
	}
	if slices.ContainsFunc(values, carriesSet) {
		needed = append(needed, CapabilitySetValues)
	}
	if slices.ContainsFunc(values, carriesTensor) {
		needed = append(needed, CapabilityTensorValues)
	}
	if slices.ContainsFunc(values, carriesMetaobject) {
		needed = append(needed, CapabilityMetaobjectValues)
	}
	if slices.ContainsFunc(values, carriesBigInt) {
		needed = append(needed, CapabilityBigIntValues)
	}
	if len(needed) == 0 {
		return nil
	}
	return c.requireCapabilities(ctx, needed...)
}

// serverInfo is ServerInfo asked at most once per client. A service that
// predates the RPC answers UNIMPLEMENTED, which is an empty capability list.
func (c *client) serverInfo(ctx context.Context) (*ServerInfo, error) {
	c.mu.Lock()
	info := c.info
	c.mu.Unlock()
	if info != nil {
		return info, nil
	}
	info, err := c.askServerInfo(ctx, c.within)
	var status *StatusError
	if errors.As(err, &status) && status.Code == CodeUnimplemented {
		info, err = &ServerInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.info = info
	c.mu.Unlock()
	return info, nil
}

// carriesComplex reports whether a value, or any value nested in it, is a
// Complex.
func carriesComplex(value Value) bool {
	if _, ok := value.(Complex); ok {
		return true
	}
	return slices.ContainsFunc(nestedValues(value), carriesComplex)
}

// carriesStructured reports whether a value, or any value nested in it, is an
// Array, a Vector or a VectorQuantity.
func carriesStructured(value Value) bool {
	switch value.(type) {
	case Array, Vector, VectorQuantity:
		return true
	}
	return slices.ContainsFunc(nestedValues(value), carriesStructured)
}

// carriesMeasurementRef reports whether a value, or any value nested in it, is
// a MeasurementRef.
func carriesMeasurementRef(value Value) bool {
	if _, ok := value.(MeasurementRef); ok {
		return true
	}
	return slices.ContainsFunc(nestedValues(value), carriesMeasurementRef)
}

// carriesFunction reports whether a value, or any value nested in it, is a
// Function.
func carriesFunction(value Value) bool {
	if _, ok := value.(Function); ok {
		return true
	}
	return slices.ContainsFunc(nestedValues(value), carriesFunction)
}

// carriesSet reports whether a value, or any value nested in it, is a Set.
func carriesSet(value Value) bool {
	if _, ok := value.(Set); ok {
		return true
	}
	return slices.ContainsFunc(nestedValues(value), carriesSet)
}

// carriesTensor reports whether a value, or any value nested in it, is a
// TensorQuantity.
func carriesTensor(value Value) bool {
	if _, ok := value.(TensorQuantity); ok {
		return true
	}
	return slices.ContainsFunc(nestedValues(value), carriesTensor)
}

// carriesMetaobject reports whether a value, or any value nested in it, is a
// Metaobject.
func carriesMetaobject(value Value) bool {
	if _, ok := value.(Metaobject); ok {
		return true
	}
	return slices.ContainsFunc(nestedValues(value), carriesMetaobject)
}

// carriesBigInt reports whether a value, or any value nested in it, holds an
// integer beyond int64, as itself or as a quantity's magnitude.
func carriesBigInt(value Value) bool {
	switch v := value.(type) {
	case BigInt:
		return true
	case Quantity:
		return isBigInt(v.Magnitude)
	case Vector:
		return slices.ContainsFunc(v, isBigInt)
	case VectorQuantity:
		return slices.ContainsFunc(v, quantityIsBigInt)
	case TensorQuantity:
		return slices.ContainsFunc(v.Components, quantityIsBigInt)
	case EnumLiteral:
		return v.Value != nil && carriesBigInt(v.Value)
	}
	return slices.ContainsFunc(nestedValues(value), carriesBigInt)
}

func isBigInt(n Number) bool {
	_, ok := n.(BigInt)
	return ok
}

func quantityIsBigInt(q Quantity) bool { return isBigInt(q.Magnitude) }

// fitRationals sends each exact Rational as rational_value to a service reading
// rational_values; to one without, a Rational a double holds crosses as that Real,
// and any other is refused rather than read as null.
func (c *client) fitRationals(ctx context.Context, values ...*pb.Value) error {
	if !slices.ContainsFunc(values, protoconv.ValueCarriesRational) {
		return nil
	}
	info, err := c.serverInfo(ctx)
	if err != nil {
		return err
	}
	if info.Has(CapabilityRationalValues) {
		return nil
	}
	for _, value := range values {
		protoconv.RationalsAsReals(value)
	}
	if slices.ContainsFunc(values, protoconv.ValueCarriesRational) {
		return c.requireCapabilities(ctx, CapabilityRationalValues)
	}
	return nil
}

// nestedValues are the values a value holds: a sequence's or a set's elements,
// an array's.
func nestedValues(value Value) []Value {
	switch v := value.(type) {
	case Sequence:
		return v
	case Set:
		return v
	case Array:
		return v.Elements
	}
	return nil
}
