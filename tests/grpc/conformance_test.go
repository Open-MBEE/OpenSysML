package grpc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/tests/fixtures"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/gobuild"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/privatedir"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
	"google.golang.org/protobuf/encoding/protojson"
)

// expectedValue is the fixture encoding of a pb.Value: the oneof field name
// plus its JSON literal.
type expectedValue struct {
	Kind     string          `json:"kind"`
	Value    interface{}     `json:"value"`
	Elements []expectedValue `json:"elements"`
}

// expectedFeatureValue is the fixture encoding of a pb.FeatureValue.
type expectedFeatureValue struct {
	Materialized bool        `json:"materialized"`
	ValueKind    string      `json:"value_kind"`
	Value        interface{} `json:"value"`
	// Error, when set, is a substring the feature value's error must contain.
	Error string `json:"error"`
}

// expectedAttribute is the fixture encoding of a pb.AttributeInfo.
type expectedAttribute struct {
	Type      string      `json:"type"`
	ValueKind string      `json:"value_kind"`
	Value     interface{} `json:"value"`
	Unit      string      `json:"unit"`
}

// expectedTypeInfo is a GetSymbol case's expected_type_info: the typing as
// written and the derived Feature::type ids, in order.
type expectedTypeInfo struct {
	Declared   string   `json:"declared"`
	ResolvedID string   `json:"resolved_id"`
	Types      []string `json:"types"`
}

// expectedSpecialization is one entry of a GetSymbol case's
// expected_specializations.
type expectedSpecialization struct {
	Kind     string `json:"kind"`
	Declared string `json:"declared"`
	TargetID string `json:"target_id"`
}

// expectedMember is one entry of a GetSymbol case's expected_members.
type expectedMember struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Inherited     bool   `json:"inherited,omitempty"`
	InheritedFrom string `json:"inherited_from,omitempty"`
}

// expectedNote is the fixture encoding of a pb.VerdictNote.
type expectedNote struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// conformanceCase is the schema of a <name>.expected.json fixture. See
// testdata/conformance/README.md.
type conformanceCase struct {
	RPC string `json:"rpc"`

	// Convert: the standard-library names carried outside the element array.
	LibraryReferences []*pb.LibraryReference `json:"library_references,omitempty"`
	// Convert: the digested form of a table over the fixture size cap (see
	// libraryReferencesDigest); the case then states no library_references.
	LibraryReferencesDigest string `json:"library_references_digest,omitempty"`

	// ApplyEdits
	Operations      []conformanceEditOperation `json:"operations,omitempty"`
	ExpectedContent string                     `json:"expected_content,omitempty"`

	// Evaluate
	Expression      string `json:"expression,omitempty"`
	ContextSymbolID string `json:"context_symbol_id,omitempty"`
	SubjectSymbolID string `json:"subject_symbol_id,omitempty"`

	// EvaluateCalc: positional arguments bound to the calc's parameters.
	Arguments []expectedValue `json:"arguments,omitempty"`

	// GetSymbol, Instantiate, ExecuteAction, ExecuteState, EvaluateCalc
	SymbolID string `json:"symbol_id,omitempty"`

	// GetSymbol, GetElementProperties: the kind symbol_id (element_id) is stated to be,
	// "qualified_name" or "element_id"; empty sends the legacy single string.
	Lookup string `json:"lookup,omitempty"`
	// The id the symbol, or the element read, is answered under.
	ExpectedID string `json:"expected_id,omitempty"`

	// Tools names stand-ins under internal/exec/analysis/testdata registered
	// from a manifest written before the service is built.
	Tools []string `json:"tools,omitempty"`

	// ExecuteAction
	Inputs map[string]expectedValue `json:"inputs,omitempty"`

	// ExecuteAction run options, as `sysml -advance`, `-seed`, `-draws` and
	// `-clock-step` take them; absent sends none.
	Advance   *float64 `json:"advance,omitempty"`
	Seed      *uint64  `json:"seed,omitempty"`
	Draws     string   `json:"draws,omitempty"`
	ClockStep float64  `json:"clock_step,omitempty"`

	// RenderView: the view or pseudo-view, the compartment folding, and the
	// nodes the rendering must draw in order, the compartment each row is drawn
	// in by its name, and the labels of its edges in order.
	View                 string            `json:"view,omitempty"`
	Compartments         string            `json:"compartments,omitempty"`
	ExpectedNodeNames    []string          `json:"expected_node_names,omitempty"`
	ExpectedCompartments map[string]string `json:"expected_compartments,omitempty"`
	ExpectedEdgeLabels   []string          `json:"expected_edge_labels,omitempty"`
	// ExpectedParallel names the nodes drawn «parallel» (a state whose substates run in parallel).
	ExpectedParallel []string `json:"expected_parallel,omitempty"`
	// RenderView: the form to write and its writer options, the text it must
	// write whole or in part, and the status code a refusal must carry.
	Form                 string   `json:"form,omitempty"`
	Palette              string   `json:"palette,omitempty"`
	Style                string   `json:"style,omitempty"`
	Lines                string   `json:"lines,omitempty"`
	Direction            string   `json:"direction,omitempty"`
	Link                 string   `json:"link,omitempty"`
	Unplaced             string   `json:"unplaced,omitempty"`
	ExpectedText         string   `json:"expected_text,omitempty"`
	ExpectedTextContains []string `json:"expected_text_contains,omitempty"`
	ExpectedErrorCode    string   `json:"expected_error_code,omitempty"`

	// GetDiagnostics lint selection and the codes the answer must and must not carry.
	DisableLint   []string `json:"disable_lint,omitempty"`
	EnableLint    []string `json:"enable_lint,omitempty"`
	ExpectedCodes []string `json:"expected_codes,omitempty"`
	AbsentCodes   []string `json:"absent_codes,omitempty"`

	// ExecuteState and ExecuteAction: the events injected in order, whether to ask
	// for the run's trace, the usages the traced transitions' objects are held under,
	// in first-appearance order (one entry per object that took a transition), and
	// the text of every record of an action's trace, in order.
	Events               []string `json:"events,omitempty"`
	Trace                bool     `json:"trace,omitempty"`
	ExpectedTraceObjects []string `json:"expected_trace_objects,omitempty"`
	ExpectedTrace        []string `json:"expected_trace,omitempty"`

	// RunRuns, RecordRun
	Runs             int64    `json:"runs,omitempty"`
	ObserveFeatures  []string `json:"observe_features,omitempty"`
	RecordInto       string   `json:"record_into,omitempty"`
	SelfCheckPackage []string `json:"self_check_package,omitempty"`

	ExpectedRowCount    int      `json:"expected_row_count,omitempty"`
	ExpectedObservables []string `json:"expected_observables,omitempty"`
	ExpectedStatus      string   `json:"expected_status,omitempty"`
	MinChecks           int64    `json:"min_checks,omitempty"`
	ExpectedPackage     string   `json:"expected_package,omitempty"`
	ExpectedRecords     []string `json:"expected_records,omitempty"`

	PerformerSymbolID   string              `json:"performer_symbol_id,omitempty"`
	CheckProperty       []string            `json:"check_property,omitempty"`
	CheckDiverge        []string            `json:"check_diverge,omitempty"`
	ExpectedVerdict     string              `json:"expected_verdict,omitempty"`
	ExpectedViolations  []expectedViolation `json:"expected_violations"`
	ExpectedDivergences map[string][]string `json:"expected_divergences"`

	// VerifyConstraint: the question asked of the constraint and the notes its
	// verdict must carry, in order; ExpectedStatus is the status it must answer.
	Question      string         `json:"question,omitempty"`
	ExpectedNotes []expectedNote `json:"expected_notes"`

	// VerifyRequirement: the body verdicts the cases verifying the requirement
	// must answer, in order, each about the object it ran on.
	ExpectedVerificationVerdicts []expectedVerificationVerdict `json:"expected_verification_verdicts"`

	// RunDocumentQuery, VerifyRequirement: the symbols Instantiate creates objects
	// of first, in order, so the request is about the objects the model holds.
	Instantiate     []string          `json:"instantiate,omitempty"`
	QueryID         string            `json:"query_id,omitempty"`
	InlineQuery     string            `json:"inline_query,omitempty"`
	Bindings        []expectedBinding `json:"bindings,omitempty"`
	ExpectedColumns []string          `json:"expected_columns,omitempty"`
	ExpectedRows    []expectedRow     `json:"expected_rows,omitempty"`

	ExpectedResult        *expectedValue                  `json:"expected_result,omitempty"`
	ExpectedFeatureValues map[string]expectedFeatureValue `json:"expected_feature_values,omitempty"`
	ExpectedInstanceCount int                             `json:"expected_instance_count,omitempty"`
	ExpectedReachPaths    []string                        `json:"expected_reach_paths,omitempty"`
	ObjectPath            string                          `json:"object_path,omitempty"`
	ExpectedPaths         []string                        `json:"expected_paths,omitempty"`
	ExpectedOutputs       map[string]expectedValue        `json:"expected_outputs,omitempty"`
	ExpectedStatesVisited []string                        `json:"expected_states_visited,omitempty"`
	ExpectedFinalContext  map[string]expectedValue        `json:"expected_final_context,omitempty"`

	// GetSymbol
	ExpectedAttributeNames []string `json:"expected_attribute_names,omitempty"`
	// GetSymbol: the symbol's kind and the ids of its members, in order.
	ExpectedKind       string                       `json:"expected_kind,omitempty"`
	ExpectedChildIDs   []string                     `json:"expected_child_ids,omitempty"`
	ExpectedAttributes map[string]expectedAttribute `json:"expected_attributes,omitempty"`
	// ExpectedAnnotatingMetadataIDs is the full ordered list of the metadata
	// usages annotating the symbol; an empty list requires none.
	ExpectedAnnotatingMetadataIDs []string `json:"expected_annotating_metadata_ids,omitempty"`
	// MinWithheldLibraryAttributes requires the response to state at least this
	// many library-inherited attributes withheld from the list.
	MinWithheldLibraryAttributes int32 `json:"min_withheld_library_attributes,omitempty"`
	// ExpectedMembers is the full ordered member list, own then inherited, each
	// with its provenance; MinWithheldLibraryMembers requires the response to
	// state at least this many library-inherited members withheld from it.
	ExpectedMembers           []expectedMember `json:"expected_members,omitempty"`
	MinWithheldLibraryMembers int32            `json:"min_withheld_library_members,omitempty"`
	// ExpectedMetadata are metadata entries the symbol must carry with these
	// values; AbsentMetadata are keys it must not carry.
	ExpectedMetadata map[string]string `json:"expected_metadata,omitempty"`
	AbsentMetadata   []string          `json:"absent_metadata,omitempty"`
	// ExpectedTypeInfo pins the written typing and the derived types;
	// ExpectedSpecializations the full ordered list of generalization edges.
	ExpectedTypeInfo        *expectedTypeInfo        `json:"expected_type_info,omitempty"`
	ExpectedSpecializations []expectedSpecialization `json:"expected_specializations,omitempty"`

	// EditElements: the changes as protojson ElementChange and whether they are only checked;
	// the created qualified names in order, and the change a refusal names.
	Changes             []json.RawMessage `json:"changes,omitempty"`
	Check               bool              `json:"check,omitempty"`
	ExpectedCreated     []string          `json:"expected_created,omitempty"`
	ExpectedChangeIndex int32             `json:"expected_change_index,omitempty"`

	// ImportData: the imports, in order.
	Imports      []conformanceImport `json:"imports,omitempty"`
	ImportDryRun bool                `json:"import_dry_run,omitempty"`
	// ExpectedAssignments are the assignments' descriptions, in order, over
	// every import; ExpectedContent (shared with ApplyEdits) the edited model.
	ExpectedAssignments []string `json:"expected_assignments,omitempty"`

	// ImportDiagram: the element whose cell is moved in the view's draw.io export
	// before it is imported, and the edits answered as "Kind target", in order.
	DiagramMove   string   `json:"diagram_move,omitempty"`
	DiagramInline bool     `json:"diagram_inline,omitempty"`
	ExpectedEdits []string `json:"expected_edits,omitempty"`

	// CompareResults: the results index as JSON, the configurations selected,
	// and how the runs draw.
	Results         string            `json:"results,omitempty"`
	Actions         []string          `json:"actions,omitempty"`
	Observe         map[string]string `json:"observe,omitempty"`
	ExpectedConfigs []expectedConfig  `json:"expected_configurations,omitempty"`

	// Query is the standard's Query as protojson writes it; ExpectedElementIDs
	// are the ids the answer reports, in order, and ExpectedQueryError text the
	// refusal's status message must contain.
	Query              map[string]any `json:"query,omitempty"`
	ExpectedElementIDs []string       `json:"expected_element_ids,omitempty"`
	ExpectedQueryError string         `json:"expected_query_error,omitempty"`
	// OslcQuery is OSLC Query text asked in place of Query. AsView asks the query RPCs for the answer as a QVTSView::QueryResult
	// view too: ExpectedResultView is its text, a failed query's read off the QueryResultView detail, the model hash written <model>.
	OslcQuery          string `json:"oslc_query,omitempty"`
	AsView             bool   `json:"as_view,omitempty"`
	ExpectedResultView string `json:"expected_result_view,omitempty"`
	// RenderView: ExpectedHeader is a QVTSView::QueryResult view's header as "name: value" lines, ExpectedViewRows its rows joined by " | ".
	ExpectedHeader   []string `json:"expected_header,omitempty"`
	ExpectedViewRows []string `json:"expected_view_rows,omitempty"`

	// Model names the fixture parsed instead of <case>.sysml, so cases reading
	// different elements of one model share it.
	Model string `json:"model,omitempty"`

	// GetElementProperties: the element read, the properties asked for (empty reads every
	// property the element form carries) and the answer expected per property.
	ElementID          string                    `json:"element_id,omitempty"`
	Properties         []string                  `json:"properties,omitempty"`
	ExpectedProperties []expectedElementProperty `json:"expected_properties,omitempty"`

	// ExpectedError, when set, requires the RPC to report an in-band error
	// containing this substring (a status error, for RunDocumentQuery).
	ExpectedError string `json:"expected_error,omitempty"`

	// ExecuteAction: the simulation clock the run ended at, checked when set.
	ExpectedFinalTime *float64 `json:"expected_final_time,omitempty"`
}

// expectedElementProperty is one answer of a GetElementProperties case: the property's
// facts, its values as conformanceValueText spells them, or the text of its unsupported reason.
type expectedElementProperty struct {
	Name                string   `json:"name"`
	DefiningClass       string   `json:"defining_class,omitempty"`
	Many                bool     `json:"many,omitempty"`
	Derived             bool     `json:"derived,omitempty"`
	Values              []string `json:"values"`
	UnsupportedContains string   `json:"unsupported_contains,omitempty"`
}

// conformanceImport is one ImportData import: a name whose extension selects
// the format unless import_format does, its content, and an optional mapping.
type conformanceImport struct {
	Name    string `json:"name"`
	Content string `json:"content"`
	Format  string `json:"import_format,omitempty"`
	Map     string `json:"import_map,omitempty"`
}

// expectedConfig is what one CompareResults configuration must answer.
type expectedConfig struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Runs       int64  `json:"runs,omitempty"`
	Completed  int64  `json:"completed,omitempty"`
	StoredRuns int64  `json:"stored_runs,omitempty"`
	// Observables maps each stored observable to whether it was compared.
	Observables map[string]bool `json:"observables,omitempty"`
	// Unresolved is a substring of why the configuration could not run.
	Unresolved string `json:"unresolved,omitempty"`
	// LinesContain are substrings the CLI-formatted lines must contain.
	LinesContain []string `json:"lines_contain,omitempty"`
}

type conformanceEditBody struct {
	text       string
	operations []conformanceEditOperation
}

func (body *conformanceEditBody) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	switch data[0] {
	case '"':
		return json.Unmarshal(data, &body.text)
	case '[':
		return json.Unmarshal(data, &body.operations)
	default:
		return fmt.Errorf("edit body must be a string or operation array")
	}
}

type conformanceEditOperation struct {
	Kind              string                     `json:"kind"`
	Target            string                     `json:"target,omitempty"`
	Value             string                     `json:"value,omitempty"`
	NewName           string                     `json:"new_name,omitempty"`
	Owner             string                     `json:"owner,omitempty"`
	MemberKind        string                     `json:"member_kind,omitempty"`
	MemberName        string                     `json:"member_name,omitempty"`
	Name              string                     `json:"name,omitempty"`
	FromEnd           string                     `json:"from_end,omitempty"`
	ToEnd             string                     `json:"to_end,omitempty"`
	Type              string                     `json:"type,omitempty"`
	Multiplicity      string                     `json:"multiplicity,omitempty"`
	Specializes       []string                   `json:"specializes,omitempty"`
	IsAbstract        bool                       `json:"is_abstract,omitempty"`
	Redefines         []string                   `json:"redefines,omitempty"`
	MetadataPrefixes  []string                   `json:"metadata_prefixes,omitempty"`
	IsDefault         bool                       `json:"is_default,omitempty"`
	Direction         string                     `json:"direction,omitempty"`
	BodyExpression    string                     `json:"body_expression,omitempty"`
	Doc               string                     `json:"doc,omitempty"`
	Body              conformanceEditBody        `json:"body,omitempty"`
	Locale            string                     `json:"locale,omitempty"`
	Replace           bool                       `json:"replace,omitempty"`
	About             []string                   `json:"about,omitempty"`
	Text              string                     `json:"text,omitempty"`
	Requirement       string                     `json:"requirement,omitempty"`
	SatisfyingFeature string                     `json:"satisfying_feature,omitempty"`
	TransitionSource  string                     `json:"source,omitempty"`
	Trigger           string                     `json:"trigger,omitempty"`
	Guard             string                     `json:"guard,omitempty"`
	Effect            string                     `json:"effect,omitempty"`
	Initial           bool                       `json:"initial,omitempty"`
	Keyword           string                     `json:"keyword,omitempty"`
	Ref               string                     `json:"ref,omitempty"`
	After             string                     `json:"after,omitempty"`
	Condition         string                     `json:"condition,omitempty"`
	Via               string                     `json:"via,omitempty"`
	Until             string                     `json:"until,omitempty"`
	Parameter         string                     `json:"parameter,omitempty"`
	ElseBody          []conformanceEditOperation `json:"else_body,omitempty"`
	Visibility        string                     `json:"visibility,omitempty"`
	Recursive         bool                       `json:"is_recursive,omitempty"`
	ImportAll         bool                       `json:"is_import_all,omitempty"`
	Filters           []string                   `json:"filters,omitempty"`
	Asserted          bool                       `json:"is_asserted,omitempty"`
	Negated           bool                       `json:"is_negated,omitempty"`
	Expression        string                     `json:"expression,omitempty"`
	MetadataType      string                     `json:"metadata_type,omitempty"`
	MetadataValues    []conformanceMetadataValue `json:"metadata_values,omitempty"`
	Shorthand         bool                       `json:"shorthand,omitempty"`
	Cascade           bool                       `json:"cascade,omitempty"`
}

type conformanceMetadataValue struct {
	Feature string `json:"feature"`
	Value   string `json:"value"`
}

// TestGRPCConformance is the AGENTS.md §5.2 Layer 2 contract for the gRPC
// service: every runtime RPC is driven end-to-end from a real model file
// (<name>.sysml) through ParseFile and the RPC under test, and its response is
// compared against <name>.expected.json.
func TestGRPCConformance(t *testing.T) {
	// The draw.io export is the grid's on every host.
	t.Setenv("OPENSYSML_DOT", "no-such-dot")
	conformanceDir := filepath.Join("testdata", "conformance")

	entries, err := os.ReadDir(conformanceDir)
	if err != nil {
		t.Fatalf("read conformance dir: %v", err)
	}

	cases := 0
	for _, entry := range entries {
		caseName, ok := fixtures.CaseName(entry.Name())
		if entry.IsDir() || !ok {
			continue
		}
		cases++
		t.Run(caseName, func(t *testing.T) {
			runGRPCConformanceCase(t, conformanceDir, caseName)
		})
	}

	if cases == 0 {
		t.Fatalf("no conformance cases in %s", conformanceDir)
	}
}

func runGRPCConformanceCase(t *testing.T, dir, caseName string) {
	t.Helper()

	expectedData, err := os.ReadFile(filepath.Join(dir, caseName+".expected.json"))
	if err != nil {
		t.Fatalf("read expectation: %v", err)
	}
	var tc conformanceCase
	if err := json.Unmarshal(expectedData, &tc); err != nil {
		t.Fatalf("parse expectation: %v", err)
	}

	modelFile := caseName + ".sysml"
	if tc.Model != "" {
		modelFile = tc.Model
	}
	modelData, err := os.ReadFile(filepath.Join(dir, modelFile))
	if err != nil {
		t.Fatalf("read model: %v", err)
	}

	if len(tc.Tools) > 0 {
		t.Setenv(analysis.ToolsEnv, conformanceToolManifest(t, tc.Tools))
	}

	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	ctx := context.Background()

	parseResp, err := srv.ParseFile(ctx, &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: string(modelData)},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, diag := range parseResp.Diagnostics {
		if diag.Severity == "error" {
			t.Fatalf("model has a diagnostic error: %s", diag.Message)
		}
	}

	switch tc.RPC {
	case "Convert":
		runConvertLibraryReferencesCase(t, srv, ctx, parseResp.ModelHash, tc, filepath.Join(dir, caseName+".expected.json"))
	case "GetSymbol":
		runGetSymbolCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "Evaluate":
		runEvaluateCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "Instantiate":
		runInstantiateCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "ExecuteAction":
		runExecuteActionCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "GetDiagnostics":
		runGetDiagnosticsCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "RenderView":
		runRenderViewCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "ExecuteState":
		runExecuteStateCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "ApplyEdits":
		runApplyEditsCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "RunDocumentQuery":
		runRunDocumentQueryCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "EvaluateCalc":
		runEvaluateCalcCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "RunRuns":
		runRunRunsCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "SelfCheck":
		runSelfCheckCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "Query":
		runQueryCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "RecordRun":
		runRecordRunCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "EditElements":
		runEditElementsCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "ImportData":
		runImportDataCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "ImportDiagram":
		runImportDiagramCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "CompareResults":
		runCompareResultsCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "CheckBehavior":
		runCheckBehaviorCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "VerifyConstraint":
		runVerifyConstraintCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "VerifyRequirement":
		runVerifyRequirementCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "InstancePaths":
		runInstancePathsCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "GetInstance":
		runGetInstanceCase(t, srv, ctx, parseResp.ModelHash, tc)
	case "GetElementProperties":
		runGetElementPropertiesCase(t, srv, ctx, parseResp.ModelHash, tc)
	default:
		t.Fatalf("unknown rpc %q", tc.RPC)
	}
}

func runImportDataCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	req := &pb.ImportDataRequest{ModelHash: modelHash, ImportDryRun: tc.ImportDryRun}
	for _, item := range tc.Imports {
		req.Imports = append(req.Imports, &pb.DataImport{
			Name: item.Name, Content: item.Content, ImportFormat: item.Format, ImportMap: item.Map,
		})
	}
	resp, err := srv.ImportData(ctx, req)
	if err != nil {
		t.Fatalf("ImportData: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		if len(resp.Files) != 0 || resp.ModelHash != "" || resp.Content != "" {
			t.Errorf("a refused import answered files %v, model %q, content %q; want nothing changed", resp.Files, resp.ModelHash, resp.Content)
		}
		return
	}
	if len(resp.Files) != len(tc.Imports) {
		t.Fatalf("files = %d, want one per import (%d)", len(resp.Files), len(tc.Imports))
	}
	var descriptions []string
	for i, file := range resp.Files {
		if file.Name != tc.Imports[i].Name {
			t.Errorf("file %d is %q, want %q", i, file.Name, tc.Imports[i].Name)
		}
		if int(file.Values) != len(file.Assignments) {
			t.Errorf("%s counts %d values over %d assignments", file.Name, file.Values, len(file.Assignments))
		}
		for _, a := range file.Assignments {
			if a.Element == "" || a.Feature == "" || a.Value == "" || a.Where == "" {
				t.Errorf("assignment %v is incomplete", a)
			}
			descriptions = append(descriptions, a.Description)
		}
	}
	if !slices.Equal(descriptions, tc.ExpectedAssignments) {
		t.Errorf("assignments = %q, want %q", descriptions, tc.ExpectedAssignments)
	}
	if tc.ImportDryRun {
		if resp.ModelHash != "" || resp.Content != "" || len(resp.Documents) != 0 {
			t.Errorf("a dry run answered model %q, content %q, documents %d; want the model untouched", resp.ModelHash, resp.Content, len(resp.Documents))
		}
		return
	}
	if resp.ModelHash == "" || resp.ModelHash == modelHash {
		t.Fatalf("the imported model's hash %q is not a new model", resp.ModelHash)
	}
	if resp.Content != tc.ExpectedContent {
		t.Errorf("content:\n%s\nwant:\n%s", resp.Content, tc.ExpectedContent)
	}
	if len(resp.Documents) != 1 || resp.Documents[0].Content != resp.Content {
		t.Errorf("documents = %v; want the one edited document", resp.Documents)
	}
	if sym, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: resp.ModelHash, SymbolId: resp.Files[0].Assignments[0].Element}); err != nil || sym.Error != "" {
		t.Errorf("the imported model does not answer GetSymbol: %v %s", err, sym.GetError())
	}
}

func runCompareResultsCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	req := &pb.CompareResultsRequest{ModelHash: modelHash, Results: tc.Results, Actions: tc.Actions, Runs: tc.Runs, Seed: tc.Seed}
	for _, stored := range slices.Sorted(maps.Keys(tc.Observe)) {
		req.Observe = append(req.Observe, &pb.ObservablePair{Stored: stored, Feature: tc.Observe[stored]})
	}
	resp, err := srv.CompareResults(ctx, req)
	if err != nil {
		t.Fatalf("CompareResults: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if len(resp.Configurations) != len(tc.ExpectedConfigs) {
		t.Fatalf("configurations = %d, want %d", len(resp.Configurations), len(tc.ExpectedConfigs))
	}
	for i, want := range tc.ExpectedConfigs {
		got := resp.Configurations[i]
		if got.Name != want.Name || got.Status != want.Status {
			t.Errorf("configuration %d is %s (%s), want %s (%s)", i, got.Name, got.Status, want.Name, want.Status)
		}
		if got.Runs != want.Runs || got.Completed != want.Completed || got.StoredRuns != want.StoredRuns {
			t.Errorf("%s ran %d (%d completed) beside %d stored, want %d (%d) beside %d", want.Name, got.Runs, got.Completed, got.StoredRuns, want.Runs, want.Completed, want.StoredRuns)
		}
		if len(got.Rows) != int(got.Runs) {
			t.Errorf("%s tables %d rows for %d runs", want.Name, len(got.Rows), got.Runs)
		}
		if want.Unresolved != "" && !strings.Contains(got.Unresolved, want.Unresolved) {
			t.Errorf("%s unresolved = %q, want it to mention %q", want.Name, got.Unresolved, want.Unresolved)
		}
		if tc.Seed != nil && want.Status != "unresolved" && (got.Seed == nil || *got.Seed != *tc.Seed) {
			t.Errorf("%s seed = %v, want %d", want.Name, got.Seed, *tc.Seed)
		}
		if len(got.Observables) != len(want.Observables) {
			t.Errorf("%s observables = %d, want %d", want.Name, len(got.Observables), len(want.Observables))
		}
		for _, o := range got.Observables {
			compared, known := want.Observables[o.Stored]
			if !known {
				t.Errorf("%s compares %q, which the fixture does not expect", want.Name, o.Stored)
				continue
			}
			if o.Compared != compared {
				t.Errorf("%s %s compared = %v, want %v (notes %v)", want.Name, o.Stored, o.Compared, compared, o.Notes)
			}
			if compared && (o.Tool == nil || o.Run == nil || o.Difference == nil || o.Run.Count != got.Completed) {
				t.Errorf("%s %s is compared without both distributions and their difference: %v", want.Name, o.Stored, o)
			}
		}
		if len(got.Lines) == 0 {
			t.Errorf("%s answers no lines", want.Name)
		}
		joined := strings.Join(got.Lines, "\n")
		for _, text := range want.LinesContain {
			if !strings.Contains(joined, text) {
				t.Errorf("%s lines:\n%s\nwant them to contain %q", want.Name, joined, text)
			}
		}
	}
}

func runApplyEditsCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()

	operations := make([]*pb.EditOperation, 0, len(tc.Operations))
	for _, op := range tc.Operations {
		switch op.Kind {
		case "add_member":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddMember{AddMember: &pb.AddMemberEdit{
					Owner: op.Owner, Kind: op.MemberKind, Name: op.MemberName,
					Type: op.Type, Multiplicity: op.Multiplicity,
					Value: op.Value, Specializes: op.Specializes,
					IsAbstract: op.IsAbstract, Redefines: op.Redefines,
					IsDefault: op.IsDefault, Direction: op.Direction,
					MetadataPrefixes: op.MetadataPrefixes,
					BodyExpression:   op.BodyExpression,
					Doc:              op.Doc,
				}},
			})
		case "add_documentation":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddDocumentation{AddDocumentation: &pb.AddDocumentationEdit{
					Target: op.Target, Body: op.Body.text, Name: op.Name,
					Locale: op.Locale, Replace: op.Replace,
				}},
			})
		case "add_comment":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddComment{AddComment: &pb.AddCommentEdit{
					Owner: op.Owner, Body: op.Body.text, Name: op.Name, About: op.About, Locale: op.Locale,
				}},
			})
		case "add_note":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddNote{AddNote: &pb.AddNoteEdit{Target: op.Target, Text: op.Text}},
			})
		case "add_connection":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddConnection{AddConnection: &pb.AddConnectionEdit{
					Owner: op.Owner, Kind: op.MemberKind, FromEnd: op.FromEnd,
					ToEnd: op.ToEnd, Name: op.Name, Type: op.Type,
				}},
			})
		case "add_satisfy":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddSatisfy{AddSatisfy: &pb.AddSatisfyEdit{
					Owner: op.Owner, Requirement: op.Requirement,
					SatisfyingFeature: op.SatisfyingFeature,
					IsAsserted:        op.Asserted, IsNegated: op.Negated,
				}},
			})
		case "add_requirement_constraint":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddRequirementConstraint{
					AddRequirementConstraint: &pb.AddRequirementConstraintEdit{
						Owner: op.Owner, Kind: op.MemberKind, Expression: op.Expression,
						Name: op.Name,
					},
				},
			})
		case "add_transition":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddTransition{AddTransition: &pb.AddTransitionEdit{
					Owner: op.Owner, Name: op.Name, Source: op.TransitionSource,
					Target: op.Target, Trigger: op.Trigger, Guard: op.Guard,
					Effect: op.Effect, Initial: op.Initial,
				}},
			})
		case "add_verify":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddVerify{AddVerify: &pb.AddVerifyEdit{
					Owner: op.Owner, Requirement: op.Requirement,
				}},
			})
		case "add_metadata":
			values := make([]*pb.MetadataFeatureValue, 0, len(op.MetadataValues))
			for _, value := range op.MetadataValues {
				values = append(values, &pb.MetadataFeatureValue{
					Feature: value.Feature, Value: value.Value,
				})
			}
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddMetadata{AddMetadata: &pb.AddMetadataEdit{
					Owner: op.Owner, MetadataType: op.MetadataType, Name: op.Name,
					About: op.About, Values: values, Shorthand: op.Shorthand,
				}},
			})
		case "add_metadata_prefix":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddMetadataPrefix{
					AddMetadataPrefix: &pb.AddMetadataPrefixEdit{
						Target: op.Target, MetadataType: op.MetadataType,
					},
				},
			})
		case "add_sequence":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddSequence{
					AddSequence: conformanceSequenceEdit(op),
				},
			})
		case "add_import":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_AddImport{AddImport: &pb.AddImportEdit{
					Owner: op.Owner, Visibility: op.Visibility, Target: op.Target,
					IsRecursive: op.Recursive, IsImportAll: op.ImportAll,
					Filters: op.Filters,
				}},
			})
		case "delete":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_Delete{Delete: &pb.DeleteEdit{
					Target: op.Target, Cascade: op.Cascade,
				}},
			})
		case "set_value":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_SetValue{SetValue: &pb.SetValueEdit{
					Target: op.Target, Value: op.Value,
				}},
			})
		case "rename":
			operations = append(operations, &pb.EditOperation{
				Operation: &pb.EditOperation_Rename{Rename: &pb.RenameEdit{
					Target: op.Target, NewName: op.NewName,
				}},
			})
		default:
			t.Fatalf("unknown edit operation %q", op.Kind)
		}
	}

	resp, err := srv.ApplyEdits(ctx, &pb.ApplyEditsRequest{
		ModelHash: modelHash, Operations: operations,
	})
	if err != nil {
		t.Fatalf("ApplyEdits: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if resp.Content != tc.ExpectedContent {
		t.Errorf("content =\n%s\nwant\n%s", resp.Content, tc.ExpectedContent)
	}
}

func conformanceSequenceEdit(op conformanceEditOperation) *pb.AddSequenceEdit {
	sequence := &pb.AddSequenceEdit{
		Owner: op.Owner, Keyword: op.Keyword, Ref: op.Ref,
		MemberKind: op.MemberKind, MemberName: op.MemberName, Type: op.Type,
		After: op.After, Condition: op.Condition, Value: op.Value, Target: op.Target,
		Via: op.Via, Until: op.Until, Multiplicity: op.Multiplicity,
		Parameter: op.Parameter,
	}
	for _, child := range op.Body.operations {
		sequence.Body = append(sequence.Body, conformanceSequenceEdit(child))
	}
	for _, child := range op.ElseBody {
		sequence.ElseBody = append(sequence.ElseBody, conformanceSequenceEdit(child))
	}
	return sequence
}

func runEvaluateCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()

	resp, err := srv.Evaluate(ctx, &pb.EvaluateRequest{
		ModelHash:       modelHash,
		Expression:      tc.Expression,
		ContextSymbolId: tc.ContextSymbolID,
		SubjectSymbolId: tc.SubjectSymbolID,
	})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if tc.ExpectedResult != nil {
		checkValue(t, "result", *tc.ExpectedResult, resp.Result)
	}
}

// runEvaluateCalcCase invokes a calc through the service, as %calc does at the
// prompt: positional arguments bound, the result and the outputs a usage
// computes compared against the fixture.
func runEvaluateCalcCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()

	args := make([]*pb.Value, 0, len(tc.Arguments))
	for _, arg := range tc.Arguments {
		args = append(args, toProtoValue(t, arg))
	}

	resp, err := srv.EvaluateCalc(ctx, &pb.EvaluateCalcRequest{
		ModelHash: modelHash,
		SymbolId:  tc.SymbolID,
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("EvaluateCalc: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if tc.ExpectedResult != nil {
		checkValue(t, "result", *tc.ExpectedResult, resp.Result)
	}
	if tc.ExpectedOutputs != nil {
		got := make(map[string]*pb.Value, len(resp.Outputs))
		for _, out := range resp.Outputs {
			got[out.GetName()] = out.GetValue()
		}
		for name, want := range tc.ExpectedOutputs {
			value, ok := got[name]
			if !ok {
				t.Errorf("missing output %q", name)
				continue
			}
			checkValue(t, "output "+name, want, value)
		}
	}
}

// conformanceToolManifest builds each stand-in the fixture names and writes a
// manifest registering it under the tool name the models use.
func conformanceToolManifest(t *testing.T, tools []string) string {
	t.Helper()
	dir := privatedir.New(t)
	for _, tool := range tools {
		spec, ok := conformanceTools[tool]
		if !ok {
			t.Fatalf("unknown tool stand-in %q", tool)
		}
		entry := `{"kind":"tool","toolName":` + strconv.Quote(spec.toolName) + `,` +
			`"executable":` + strconv.Quote(conformanceToolBinary(t, tool)) + `,` +
			`"variables":[` + strings.Join(spec.variables, `,`) + `]}`
		if err := os.WriteFile(filepath.Join(dir, spec.toolName+".json"), []byte(entry), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// conformanceTools names the stand-ins a fixture can register: the toolName
// their ToolExecution names and the variables the manifest accepts.
var conformanceTools = map[string]struct {
	toolName  string
	variables []string
}{
	"toolcalc": {"Thermo", []string{`"mass"`, `"power"`, `"warn"`, `"Tmax"`}},
}

// testBuilds holds the commands this package's tests build and drive as processes.
var testBuilds = gobuild.Scratch{Pattern: "grpc-conformance-builds"}

// TestMain removes the directory the commands under test were built into.
func TestMain(m *testing.M) { testBuilds.Main(m) }

// conformanceToolBinary builds a stand-in once per test binary.
func conformanceToolBinary(t *testing.T, name string) string {
	t.Helper()
	path, err := testBuilds.Build(name, filepath.Join("..", "..", "internal", "exec", "analysis", "testdata", name))
	if err != nil {
		t.Fatalf("building the %s stand-in: %v", name, err)
	}
	return path
}

// lookupKind is the LookupKind a case's lookup names; none is the legacy single string.
func lookupKind(t *testing.T, lookup string) pb.LookupKind {
	t.Helper()
	switch lookup {
	case "":
		return pb.LookupKind_LOOKUP_KIND_UNSPECIFIED
	case "qualified_name":
		return pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME
	case "element_id":
		return pb.LookupKind_LOOKUP_KIND_ELEMENT_ID
	}
	t.Fatalf("unknown lookup %q", lookup)
	return pb.LookupKind_LOOKUP_KIND_UNSPECIFIED
}

// checkReportedIDsResolve asserts every id a symbol reports — its own, its children's, its
// members' — names, as an element id, the one element that carries it.
func checkReportedIDsResolve(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, symbol *pb.SymbolInfo) {
	t.Helper()
	ids := append([]string{symbol.GetId()}, symbol.GetChildIds()...)
	for _, member := range symbol.GetMembers() {
		ids = append(ids, member.GetId())
	}
	for _, id := range ids {
		resp, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{
			ModelHash: modelHash, SymbolId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
		})
		if err != nil {
			t.Fatalf("GetSymbol(element_id %q): %v", id, err)
		}
		if got := resp.GetSymbol().GetId(); got != id {
			t.Errorf("element_id %q, reported by %q, answers id %q (%s)", id, symbol.GetId(), got, resp.Error)
		}
	}
}

// runGetSymbolCase pins the static facts a symbol is reported with, and is how
// the attribute set is kept from regressing to empty.
func runGetSymbolCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()

	resp, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{
		ModelHash: modelHash, SymbolId: tc.SymbolID, Lookup: lookupKind(t, tc.Lookup),
	})
	if err != nil {
		t.Fatalf("GetSymbol: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if resp.Symbol == nil {
		t.Fatal("expected a symbol")
	}
	if tc.ExpectedID != "" && resp.Symbol.GetId() != tc.ExpectedID {
		t.Errorf("id = %q, want %q", resp.Symbol.GetId(), tc.ExpectedID)
	}
	checkReportedIDsResolve(t, srv, ctx, modelHash, resp.Symbol)

	if tc.ExpectedKind != "" && resp.Symbol.GetKind() != tc.ExpectedKind {
		t.Errorf("kind = %q, want %q", resp.Symbol.GetKind(), tc.ExpectedKind)
	}
	if tc.ExpectedChildIDs != nil && !slices.Equal(resp.Symbol.GetChildIds(), tc.ExpectedChildIDs) {
		t.Errorf("child_ids = %v, want %v", resp.Symbol.GetChildIds(), tc.ExpectedChildIDs)
	}
	if want := tc.ExpectedAnnotatingMetadataIDs; want != nil && !slices.Equal(resp.Symbol.GetAnnotatingMetadataIds(), want) {
		t.Errorf("annotating_metadata_ids = %v, want %v", resp.Symbol.GetAnnotatingMetadataIds(), want)
	}
	attrs := resp.Symbol.GetAttributes()
	if tc.ExpectedAttributeNames != nil {
		var got []string
		for _, attr := range attrs {
			got = append(got, attr.GetName())
		}
		if strings.Join(got, ",") != strings.Join(tc.ExpectedAttributeNames, ",") {
			t.Errorf("attributes = %v, want %v", got, tc.ExpectedAttributeNames)
		}
	}
	for key, want := range tc.ExpectedMetadata {
		if got, ok := resp.Symbol.GetMetadata()[key]; !ok || got != want {
			t.Errorf("metadata[%s] = %q (present %v), want %q", key, got, ok, want)
		}
	}
	for _, key := range tc.AbsentMetadata {
		if got, ok := resp.Symbol.GetMetadata()[key]; ok {
			t.Errorf("metadata[%s] = %q, want it absent", key, got)
		}
	}
	if want := tc.ExpectedTypeInfo; want != nil {
		info := resp.Symbol.GetTypeInfo()
		if info.GetDeclared() != want.Declared || info.GetResolvedId() != want.ResolvedID {
			t.Errorf("type_info written typing = %q/%q, want %q/%q", info.GetDeclared(), info.GetResolvedId(), want.Declared, want.ResolvedID)
		}
		var got []string
		for _, ref := range info.GetTypes() {
			got = append(got, ref.GetId())
		}
		if strings.Join(got, ",") != strings.Join(want.Types, ",") {
			t.Errorf("type_info.types = %v, want %v", got, want.Types)
		}
	}
	if tc.ExpectedSpecializations != nil {
		var got []expectedSpecialization
		for _, spec := range resp.Symbol.GetSpecializations() {
			got = append(got, expectedSpecialization{Kind: spec.GetKind(), Declared: spec.GetDeclared(), TargetID: spec.GetTargetId()})
		}
		if !slices.Equal(got, tc.ExpectedSpecializations) {
			t.Errorf("specializations = %v, want %v", got, tc.ExpectedSpecializations)
		}
	}
	if want := tc.MinWithheldLibraryAttributes; want > 0 {
		if got := resp.Symbol.GetWithheldLibraryAttributes(); got < want {
			t.Errorf("withheld library attributes = %d, want at least %d", got, want)
		}
	}
	if tc.ExpectedMembers != nil {
		var got []expectedMember
		for _, member := range resp.Symbol.GetMembers() {
			got = append(got, expectedMember{
				ID: member.GetId(), Kind: member.GetKind(),
				Inherited: member.GetInherited(), InheritedFrom: member.GetInheritedFrom(),
			})
		}
		if fmt.Sprint(got) != fmt.Sprint(tc.ExpectedMembers) {
			t.Errorf("members = %v, want %v", got, tc.ExpectedMembers)
		}
	}
	if want := tc.MinWithheldLibraryMembers; want > 0 {
		if got := resp.Symbol.GetWithheldLibraryMembers(); got < want {
			t.Errorf("withheld library members = %d, want at least %d", got, want)
		}
	}

	byName := make(map[string]*pb.AttributeInfo, len(attrs))
	for _, attr := range attrs {
		byName[attr.GetName()] = attr
	}
	for name, want := range tc.ExpectedAttributes {
		got, ok := byName[name]
		if !ok {
			t.Errorf("missing attribute %q", name)
			continue
		}
		if got.GetType() != want.Type {
			t.Errorf("attribute %q: type = %q, want %q", name, got.GetType(), want.Type)
		}
		if got.GetUnit() != want.Unit {
			t.Errorf("attribute %q: unit = %q, want %q", name, got.GetUnit(), want.Unit)
		}
		if want.ValueKind == "" {
			if got.GetValue() != nil {
				kind, value := describeValue(got.GetValue())
				t.Errorf("attribute %q: unexpected value %s %v", name, kind, value)
			}
			continue
		}
		checkValue(t, "attribute "+name, expectedValue{Kind: want.ValueKind, Value: want.Value}, got.GetValue())
	}
}

func runInstantiateCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()

	resp, err := srv.Instantiate(ctx, &pb.InstantiateRequest{
		ModelHash: modelHash,
		SymbolId:  tc.SymbolID,
	})
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if resp.Instance == nil {
		t.Fatal("expected an instance")
	}
	if resp.Instance.TypeSymbolId != tc.SymbolID {
		t.Errorf("type_symbol_id = %q, want %q", resp.Instance.TypeSymbolId, tc.SymbolID)
	}
	for name, want := range tc.ExpectedFeatureValues {
		fv, ok := resp.Instance.FeatureValues[name]
		if !ok {
			t.Errorf("missing feature value %q", name)
			continue
		}
		if fv.Materialized != want.Materialized {
			t.Errorf("feature value %q: materialized = %v, want %v", name, fv.Materialized, want.Materialized)
		}
		if want.Error == "" {
			if fv.Error != "" {
				t.Errorf("feature value %q: unexpected error %q", name, fv.Error)
			}
		} else if !strings.Contains(fv.Error, want.Error) {
			t.Errorf("feature value %q: error = %q, want it to contain %q", name, fv.Error, want.Error)
		}
		if want.ValueKind != "" {
			checkValue(t, "feature value "+name, expectedValue{Kind: want.ValueKind, Value: want.Value}, fv.Value)
		}
	}
	if tc.ExpectedInstanceCount != 0 && len(resp.Instances) != tc.ExpectedInstanceCount {
		t.Errorf("instances = %d, want %d", len(resp.Instances), tc.ExpectedInstanceCount)
	}
	if len(tc.ExpectedReachPaths) > 0 {
		checkReachPaths(t, resp, tc.ExpectedReachPaths)
	}
}

func runExecuteActionCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()

	var inputs map[string]*pb.Value
	if len(tc.Inputs) > 0 {
		inputs = make(map[string]*pb.Value, len(tc.Inputs))
		for name, val := range tc.Inputs {
			inputs[name] = toProtoValue(t, val)
		}
	}

	resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
		ModelHash:         modelHash,
		ActionSymbolId:    tc.SymbolID,
		PerformerSymbolId: tc.PerformerSymbolID,
		Inputs:            inputs,
		Advance:           tc.Advance,
		Seed:              tc.Seed,
		Draws:             tc.Draws,
		ClockStep:         tc.ClockStep,
		Trace:             tc.Trace,
		Events:            tc.Events,
	})
	if err != nil {
		t.Fatalf("ExecuteAction: %v", err)
	}
	if tc.ExpectedFinalTime != nil && resp.FinalTime != *tc.ExpectedFinalTime {
		t.Errorf("final_time = %g, want %g", resp.FinalTime, *tc.ExpectedFinalTime)
	}
	if tc.ExpectedTrace != nil {
		texts := make([]string, len(resp.Trace))
		for i, event := range resp.Trace {
			texts[i] = event.Text
		}
		if !slices.Equal(texts, tc.ExpectedTrace) {
			t.Errorf("trace = %q, want %q", texts, tc.ExpectedTrace)
		}
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	for name, want := range tc.ExpectedOutputs {
		got, ok := resp.Outputs[name]
		if !ok {
			t.Errorf("missing output %q", name)
			continue
		}
		checkValue(t, "output "+name, want, got)
	}
}

// runRenderViewCase renders the case's view under its compartment folding and
// checks the nodes drawn, the compartment each row is drawn in and the edges.
func runRenderViewCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	resp, err := srv.RenderView(ctx, &pb.RenderViewRequest{
		ModelHash: modelHash, View: tc.View, Compartments: tc.Compartments,
		Form: tc.Form, Palette: tc.Palette, Style: tc.Style, Lines: tc.Lines,
		Direction: tc.Direction, Link: tc.Link, Unplaced: tc.Unplaced,
	})
	if tc.ExpectedError != "" {
		if err == nil || !strings.Contains(err.Error(), tc.ExpectedError) {
			t.Fatalf("RenderView error = %v, want %q", err, tc.ExpectedError)
		}
		if code := connect.CodeOf(err).String(); tc.ExpectedErrorCode != "" && code != tc.ExpectedErrorCode {
			t.Errorf("RenderView error code = %s, want %s", code, tc.ExpectedErrorCode)
		}
		return
	}
	if err != nil {
		t.Fatalf("RenderView: %v", err)
	}
	checkRenderViewText(t, resp.GetText(), tc)
	names := make([]string, 0, len(resp.Nodes))
	compartments := map[string]string{}
	var parallel []string
	for _, node := range resp.Nodes {
		names = append(names, node.GetName())
		if node.GetCompartment() != "" {
			compartments[node.GetName()] = node.GetCompartment()
		}
		if node.GetParallel() {
			parallel = append(parallel, node.GetName())
		}
	}
	if !slices.Equal(names, tc.ExpectedNodeNames) {
		t.Errorf("nodes = %v, want %v", names, tc.ExpectedNodeNames)
	}
	if !slices.Equal(parallel, tc.ExpectedParallel) {
		t.Errorf("parallel nodes = %v, want %v", parallel, tc.ExpectedParallel)
	}
	if !maps.Equal(compartments, tc.ExpectedCompartments) {
		t.Errorf("compartment rows = %v, want %v", compartments, tc.ExpectedCompartments)
	}
	labels := make([]string, 0, len(resp.Edges))
	for _, edge := range resp.Edges {
		labels = append(labels, edge.GetLabel())
	}
	if !slices.Equal(labels, tc.ExpectedEdgeLabels) {
		t.Errorf("edge labels = %v, want %v", labels, tc.ExpectedEdgeLabels)
	}
	var header, rows []string
	for _, field := range resp.Header {
		header = append(header, field.GetName()+": "+field.GetValue())
	}
	if !slices.Equal(header, tc.ExpectedHeader) {
		t.Errorf("header = %q, want %q", header, tc.ExpectedHeader)
	}
	if tc.ExpectedViewRows != nil {
		for _, row := range resp.Rows {
			rows = append(rows, strings.Join(row.GetCells(), " | "))
		}
		if !slices.Equal(rows, tc.ExpectedViewRows) {
			t.Errorf("rows = %q, want %q", rows, tc.ExpectedViewRows)
		}
	}
}

// checkRenderViewText checks the text a RenderView case wrote: none without a
// form, and with one the whole text or the parts of it the case states.
func checkRenderViewText(t *testing.T, text string, tc conformanceCase) {
	t.Helper()
	if tc.Form == "" {
		if text != "" {
			t.Errorf("text without a form = %q, want none", text)
		}
		return
	}
	if tc.ExpectedText == "" && len(tc.ExpectedTextContains) == 0 {
		t.Fatalf("a case writing form %q states no expected_text or expected_text_contains", tc.Form)
	}
	if tc.ExpectedText != "" && text != tc.ExpectedText {
		t.Errorf("text = %q, want %q", text, tc.ExpectedText)
	}
	for _, want := range tc.ExpectedTextContains {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

// runGetDiagnosticsCase asks for the model's diagnostics under the case's lint
// selection and checks the codes present and absent.
func runGetDiagnosticsCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	resp, err := srv.GetDiagnostics(ctx, &pb.DiagnosticsRequest{
		ModelHash:   modelHash,
		DisableLint: tc.DisableLint,
		EnableLint:  tc.EnableLint,
	})
	if err != nil {
		t.Fatalf("GetDiagnostics: %v", err)
	}
	codes := map[string]bool{}
	for _, d := range resp.Diagnostics {
		codes[d.GetCode()] = true
	}
	for _, code := range tc.ExpectedCodes {
		if !codes[code] {
			t.Errorf("diagnostics lack %s: %v", code, codes)
		}
	}
	for _, code := range tc.AbsentCodes {
		if codes[code] {
			t.Errorf("diagnostics carry %s under the selection: %v", code, codes)
		}
	}
}

func runExecuteStateCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()

	resp, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
		ModelHash:            modelHash,
		StateMachineSymbolId: tc.SymbolID,
		Events:               tc.Events,
		PerformerSymbolId:    tc.PerformerSymbolID,
		Trace:                tc.Trace,
		Advance:              tc.Advance,
	})
	if err != nil {
		t.Fatalf("ExecuteState: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if tc.ExpectedFinalTime != nil && resp.FinalTime != *tc.ExpectedFinalTime {
		t.Errorf("final_time = %g, want %g", resp.FinalTime, *tc.ExpectedFinalTime)
	}
	if tc.ExpectedTraceObjects != nil {
		if got := transitionObjects(resp.Trace); !slices.Equal(got, tc.ExpectedTraceObjects) {
			t.Errorf("trace transition objects = %v, want %v", got, tc.ExpectedTraceObjects)
		}
	}
	if tc.ExpectedStatesVisited != nil {
		if len(resp.StatesVisited) != len(tc.ExpectedStatesVisited) {
			t.Fatalf("states_visited = %v, want %v", resp.StatesVisited, tc.ExpectedStatesVisited)
		}
		for i, want := range tc.ExpectedStatesVisited {
			if resp.StatesVisited[i] != want {
				t.Fatalf("states_visited = %v, want %v", resp.StatesVisited, tc.ExpectedStatesVisited)
			}
		}
	}
	for name, want := range tc.ExpectedFinalContext {
		got, ok := resp.FinalContext[name]
		if !ok {
			t.Errorf("missing final_context entry %q", name)
			continue
		}
		checkValue(t, "final_context "+name, want, got)
	}
}

// transitionObjects lists the usages the objects taking the traced transitions
// are held under, in first-appearance order, one entry per object.
func transitionObjects(trace []*pb.DocumentEvent) []string {
	var objects []string
	for _, event := range trace {
		if event.Kind != "transition" || event.Object == nil || event.Object.Element == nil {
			continue
		}
		if element := event.Object.Element.GetElementId(); !slices.Contains(objects, element) {
			objects = append(objects, element)
		}
	}
	return objects
}

// checkExpectedError validates the in-band error field and reports whether the
// case is a negative one, in which case no further assertions apply.
func runRunRunsCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	req := &pb.RunRunsRequest{
		ModelHash:       modelHash,
		SubjectSymbolId: tc.SubjectSymbolID,
		Runs:            tc.Runs,
		Seed:            tc.Seed,
		Observe:         tc.ObserveFeatures,
		Draws:           tc.Draws,
	}
	if tc.ContextSymbolID != "" {
		req.AnalysisSymbolId = tc.ContextSymbolID
	} else {
		req.ActionSymbolId = tc.SymbolID
	}
	resp, err := srv.RunRuns(ctx, req)
	if err != nil {
		if tc.ExpectedError != "" && strings.Contains(err.Error(), tc.ExpectedError) {
			return
		}
		t.Fatalf("RunRuns: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if len(resp.Rows) != tc.ExpectedRowCount {
		t.Errorf("rows = %d, want %d", len(resp.Rows), tc.ExpectedRowCount)
	}
	for i, row := range resp.Rows {
		if row.Error != "" {
			t.Errorf("run %d failed: %s", i+1, row.Error)
		}
	}
	if !slices.Equal(resp.Observables, tc.ExpectedObservables) {
		t.Errorf("observables = %v, want %v", resp.Observables, tc.ExpectedObservables)
	}
	if len(resp.Distributions) != len(tc.ExpectedObservables) {
		t.Errorf("distributions = %d, want one per observable", len(resp.Distributions))
	}
	for _, d := range resp.Distributions {
		if int(d.Count) != tc.ExpectedRowCount {
			t.Errorf("distribution %s counts %d runs, want %d", d.Name, d.Count, tc.ExpectedRowCount)
		}
	}
	for name, want := range tc.ExpectedOutputs {
		var got *pb.Value
		for _, entry := range resp.Outputs {
			if entry.Name == name {
				got = entry.Value
			}
		}
		if got == nil {
			t.Errorf("output %q is missing from %v", name, resp.Outputs)
			continue
		}
		checkValue(t, "output "+name, want, got)
	}
	if tc.Seed != nil && (resp.Seed == nil || *resp.Seed != *tc.Seed) {
		t.Errorf("seed = %v, want %d", resp.Seed, *tc.Seed)
	}
}

func runQueryCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	req := &pb.QueryRequest{ModelHash: modelHash, OslcQuery: tc.OslcQuery, AsView: tc.AsView}
	if tc.OslcQuery == "" {
		encoded, err := json.Marshal(tc.Query)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		req.Query = &pb.Query{}
		if err := protojson.Unmarshal(encoded, req.Query); err != nil {
			t.Fatalf("query is not a protojson Query: %v", err)
		}
	}
	resp, err := srv.Query(ctx, req)
	if tc.ExpectedQueryError != "" {
		if err == nil || !strings.Contains(err.Error(), tc.ExpectedQueryError) {
			t.Fatalf("Query err = %v, want one containing %q", err, tc.ExpectedQueryError)
		}
		checkResultView(t, modelHash, tc, failedResultView(err))
		return
	}
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	ids := make([]string, 0, len(resp.Elements))
	for _, element := range resp.Elements {
		ids = append(ids, element.Id)
	}
	if !slices.Equal(ids, tc.ExpectedElementIDs) {
		t.Errorf("elements = %v, want %v", ids, tc.ExpectedElementIDs)
	}
	checkResultView(t, modelHash, tc, resp.ResultView)
}

// failedResultView is the view a failed query carries as a QueryResultView detail.
func failedResultView(err error) string {
	var connErr *connect.Error
	if !errors.As(err, &connErr) {
		return ""
	}
	for _, detail := range connErr.Details() {
		if msg, derr := detail.Value(); derr == nil {
			if view, ok := msg.(*pb.QueryResultView); ok {
				return view.Text
			}
		}
	}
	return ""
}

// checkResultView compares a query's view with the case's, the model hash written <model>.
func checkResultView(t *testing.T, modelHash string, tc conformanceCase, got string) {
	t.Helper()
	got = strings.ReplaceAll(got, modelHash, "<model>")
	if got != tc.ExpectedResultView {
		t.Errorf("result view:\n%s\nwant:\n%s", got, tc.ExpectedResultView)
	}
}

func runGetElementPropertiesCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	resp, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{
		ModelHash: modelHash, ElementId: tc.ElementID, Lookup: lookupKind(t, tc.Lookup), Properties: tc.Properties,
	})
	if err != nil {
		t.Fatalf("GetElementProperties: %v", err)
	}
	if tc.ExpectedError != "" {
		if !strings.Contains(resp.Error, tc.ExpectedError) {
			t.Fatalf("error = %q, want one containing %q", resp.Error, tc.ExpectedError)
		}
		return
	}
	if resp.Error != "" {
		t.Fatalf("GetElementProperties: %s", resp.Error)
	}
	if resp.Element == nil || resp.Element.Id == "" {
		t.Fatalf("the answer names no element: %v", resp.Element)
	}
	if tc.ExpectedID != "" && resp.Element.Id != tc.ExpectedID {
		t.Errorf("element = %q, want %q", resp.Element.Id, tc.ExpectedID)
	}
	if len(resp.Properties) != len(tc.ExpectedProperties) {
		names := make([]string, 0, len(resp.Properties))
		for _, property := range resp.Properties {
			names = append(names, property.Name)
		}
		t.Fatalf("%d properties answered (%v), %d expected", len(resp.Properties), names, len(tc.ExpectedProperties))
	}
	for i, want := range tc.ExpectedProperties {
		got := resp.Properties[i]
		if got.Name != want.Name {
			t.Errorf("property %d = %s, want %s", i, got.Name, want.Name)
			continue
		}
		if got.DefiningClass != want.DefiningClass || got.Many != want.Many || got.Derived != want.Derived {
			t.Errorf("%s: defining_class %q many %t derived %t, want %q %t %t",
				want.Name, got.DefiningClass, got.Many, got.Derived, want.DefiningClass, want.Many, want.Derived)
		}
		values := make([]string, 0, len(got.Values))
		for _, value := range got.Values {
			values = append(values, conformanceValueText(value))
		}
		if !slices.Equal(values, want.Values) {
			t.Errorf("%s = %q, want %q", want.Name, values, want.Values)
		}
		switch {
		case want.UnsupportedContains == "" && got.Unsupported != "":
			t.Errorf("%s is unsupported: %s", want.Name, got.Unsupported)
		case want.UnsupportedContains != "" && !strings.Contains(got.Unsupported, want.UnsupportedContains):
			t.Errorf("%s unsupported = %q, want one containing %q", want.Name, got.Unsupported, want.UnsupportedContains)
		}
	}
}

// conformanceValueText spells one ElementPropertyValue: an element by its
// qualified name, or by its id when it has none; a literal as its text.
func conformanceValueText(value *pb.ElementPropertyValue) string {
	switch v := value.Value.(type) {
	case *pb.ElementPropertyValue_Element:
		if v.Element.QualifiedName != "" {
			return v.Element.QualifiedName
		}
		return v.Element.Id
	case *pb.ElementPropertyValue_StringValue:
		return v.StringValue
	case *pb.ElementPropertyValue_BoolValue:
		return strconv.FormatBool(v.BoolValue)
	case *pb.ElementPropertyValue_IntValue:
		return strconv.FormatInt(v.IntValue, 10)
	case *pb.ElementPropertyValue_RealValue:
		return strconv.FormatFloat(v.RealValue, 'g', -1, 64)
	case *pb.ElementPropertyValue_Number:
		return v.Number
	}
	return fmt.Sprintf("%v", value)
}

func runSelfCheckCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	resp, err := srv.SelfCheck(ctx, &pb.SelfCheckRequest{ModelHash: modelHash, SelfCheckPackage: tc.SelfCheckPackage})
	if err != nil {
		t.Fatalf("SelfCheck: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if resp.Status != tc.ExpectedStatus {
		t.Errorf("status = %q, want %q; findings %v", resp.Status, tc.ExpectedStatus, resp.Findings)
	}
	if resp.Checks < tc.MinChecks {
		t.Errorf("checks = %d, want at least %d", resp.Checks, tc.MinChecks)
	}
	if resp.Elements == 0 || len(resp.Applications) == 0 || !strings.HasPrefix(resp.Summary, "Self-model check: ") {
		t.Errorf("the answer is incomplete: elements %d, applications %d, summary %q", resp.Elements, len(resp.Applications), resp.Summary)
	}
}

func runRecordRunCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	resp, err := srv.RecordRun(ctx, &pb.RecordRunRequest{
		ModelHash:        modelHash,
		AnalysisSymbolId: tc.SymbolID,
		SubjectSymbolId:  tc.SubjectSymbolID,
		RecordInto:       tc.RecordInto,
		Runs:             tc.Runs,
		Seed:             tc.Seed,
		AcceptDocuments:  true,
	})
	if err != nil {
		t.Fatalf("RecordRun: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if resp.Package != tc.ExpectedPackage {
		t.Errorf("package = %q, want %q", resp.Package, tc.ExpectedPackage)
	}
	if !slices.Equal(resp.Records, tc.ExpectedRecords) {
		t.Errorf("records = %v, want %v", resp.Records, tc.ExpectedRecords)
	}
	if (tc.Runs > 0) != (resp.Sample != nil) || (tc.Runs == 0) != (resp.Run != nil) {
		t.Errorf("runs=%d answered run=%v sample=%v", tc.Runs, resp.Run != nil, resp.Sample != nil)
	}
	if resp.ModelHash == "" || resp.ModelHash == modelHash {
		t.Fatalf("the recorded model's hash %q is not a new model", resp.ModelHash)
	}
	if len(resp.Documents) == 0 || resp.Documents[0].Content == "" {
		t.Errorf("the answer carries no recorded document")
	}
	for _, record := range tc.ExpectedRecords {
		sym, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: resp.ModelHash, SymbolId: record})
		if err != nil || sym.Error != "" {
			t.Errorf("%s is not in the recorded model: %v %s", record, err, sym.GetError())
		}
	}
}

type expectedViolation struct {
	Kind     string `json:"kind"`
	Property string `json:"property"`
	Depth    int32  `json:"depth"`
}

func runCheckBehaviorCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()

	resp, err := srv.CheckBehavior(ctx, &pb.CheckBehaviorRequest{
		ModelHash:         modelHash,
		ActionSymbolId:    tc.SymbolID,
		PerformerSymbolId: tc.PerformerSymbolID,
		CheckProperty:     tc.CheckProperty,
		CheckDiverge:      tc.CheckDiverge,
	})
	if err != nil {
		t.Fatalf("CheckBehavior: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if resp.Verdict != tc.ExpectedVerdict {
		t.Errorf("verdict = %q, want %q; lines %v", resp.Verdict, tc.ExpectedVerdict, resp.Lines)
	}
	if len(resp.Lines) == 0 {
		t.Errorf("the answer carries no report lines")
	}
	if len(resp.Violations) != len(tc.ExpectedViolations) {
		t.Fatalf("violations = %v, want %d", resp.Violations, len(tc.ExpectedViolations))
	}
	for i, want := range tc.ExpectedViolations {
		got := resp.Violations[i]
		if got.Kind != want.Kind || got.Property != want.Property || got.Depth != want.Depth {
			t.Errorf("violation %d = %v, want %+v", i, got, want)
		}
		if got.Witness == nil || got.Witness.Schedule == "" {
			t.Errorf("violation %d carries no replay witness", i)
		}
	}
	if len(resp.Divergences) != len(tc.ExpectedDivergences) {
		t.Fatalf("divergences = %v, want %v", resp.Divergences, tc.ExpectedDivergences)
	}
	for _, got := range resp.Divergences {
		want, ok := tc.ExpectedDivergences[got.Feature]
		if !ok {
			t.Errorf("unexpected divergence of %q", got.Feature)
			continue
		}
		var values []string
		for _, v := range got.Values {
			values = append(values, v.Value)
		}
		if !slices.Equal(values, want) {
			t.Errorf("%s ends as %v, want %v", got.Feature, values, want)
		}
	}
}

func runVerifyConstraintCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	if tc.Question != "" && tc.Question != "evaluate" {
		requireSolver(t)
	}

	resp, err := srv.VerifyConstraint(ctx, &pb.VerifyConstraintRequest{
		ModelHash: modelHash,
		SymbolId:  tc.SymbolID,
		Question:  tc.Question,
	})
	if err != nil {
		t.Fatalf("VerifyConstraint: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		return
	}
	if resp.Verdict.Error != "" {
		t.Fatalf("verdict error = %q, want an answer", resp.Verdict.Error)
	}
	if resp.Verdict.Status != tc.ExpectedStatus {
		t.Errorf("status = %q, want %q", resp.Verdict.Status, tc.ExpectedStatus)
	}
	if len(resp.Verdict.Notes) != len(tc.ExpectedNotes) {
		t.Fatalf("notes = %v, want %d", resp.Verdict.Notes, len(tc.ExpectedNotes))
	}
	for i, want := range tc.ExpectedNotes {
		got := resp.Verdict.Notes[i]
		if got.Kind != want.Kind || got.Subject != want.Subject || got.Text != want.Text {
			t.Errorf("note %d = %v, want %+v", i, got, want)
		}
	}
}

// requireSolver skips a case that asks a solver question when no SMT solver is
// installed, unless OPENSYSML_REQUIRE_SMT insists on one.
func requireSolver(t *testing.T) {
	t.Helper()
	if _, err := solve.Discover(); err != nil {
		testgate.Missing(t, "OPENSYSML_REQUIRE_SMT", fmt.Sprintf("no SMT solver installed: %v", err))
	}
}

func checkExpectedError(t *testing.T, tc conformanceCase, actual string) bool {
	t.Helper()

	if tc.ExpectedError == "" {
		if actual != "" {
			t.Fatalf("unexpected error: %s", actual)
		}
		return false
	}
	if !strings.Contains(actual, tc.ExpectedError) {
		t.Fatalf("error = %q, want it to contain %q", actual, tc.ExpectedError)
	}
	return true
}

// toProtoValue converts a fixture value to its pb.Value oneof.
func toProtoValue(t *testing.T, ev expectedValue) *pb.Value {
	t.Helper()

	switch ev.Kind {
	case "int_value":
		return &pb.Value{Kind: &pb.Value_IntValue{IntValue: int64(mustFloat(t, ev))}}
	case "real_value":
		return &pb.Value{Kind: &pb.Value_RealValue{RealValue: mustFloat(t, ev)}}
	case "rational_value":
		text, _ := ev.Value.(string)
		num, den, ok := strings.Cut(text, "/")
		if !ok {
			t.Fatalf("rational_value: %v is not \"<numerator>/<denominator>\"", ev.Value)
		}
		return &pb.Value{Kind: &pb.Value_RationalValue{RationalValue: &pb.Rational{Numerator: num, Denominator: den}}}
	case "bool_value":
		b, ok := ev.Value.(bool)
		if !ok {
			t.Fatalf("bool_value: %v is not a boolean", ev.Value)
		}
		return &pb.Value{Kind: &pb.Value_BoolValue{BoolValue: b}}
	case "string_value":
		s, ok := ev.Value.(string)
		if !ok {
			t.Fatalf("string_value: %v is not a string", ev.Value)
		}
		return &pb.Value{Kind: &pb.Value_StringValue{StringValue: s}}
	case "null":
		return &pb.Value{Kind: &pb.Value_Null{Null: ""}}
	case "metaobject":
		text, _ := ev.Value.(string)
		element, metaclass, _ := strings.Cut(text, " : ")
		return &pb.Value{Kind: &pb.Value_Metaobject{Metaobject: &pb.Metaobject{ElementId: element, MetaclassId: metaclass}}}
	case "instance_id":
		return &pb.Value{Kind: &pb.Value_InstanceId{InstanceId: int64(mustFloat(t, ev))}}
	case "sequence":
		seq := &pb.ValueSequence{}
		for _, element := range ev.Elements {
			seq.Elements = append(seq.Elements, toProtoValue(t, element))
		}
		return &pb.Value{Kind: &pb.Value_Sequence{Sequence: seq}}
	default:
		t.Fatalf("unknown value kind %q", ev.Kind)
		return nil
	}
}

// checkValue compares a pb.Value against its fixture encoding, including which
// oneof arm is set.
func checkValue(t *testing.T, label string, want expectedValue, got *pb.Value) {
	t.Helper()

	if got == nil {
		t.Errorf("%s: value is nil, want %s %v", label, want.Kind, want.Value)
		return
	}

	gotKind, gotValue := describeValue(got)
	if gotKind != want.Kind {
		t.Errorf("%s: kind = %s, want %s", label, gotKind, want.Kind)
		return
	}

	switch want.Kind {
	case "int_value":
		if got.GetIntValue() != int64(mustFloat(t, want)) {
			t.Errorf("%s: value = %d, want %v", label, got.GetIntValue(), want.Value)
		}
	case "real_value":
		if got.GetRealValue() != mustFloat(t, want) {
			t.Errorf("%s: value = %v, want %v", label, got.GetRealValue(), want.Value)
		}
	case "null", "instance_id", "unset":
		// The oneof arm carries all the information; ids are runtime-assigned.
	case "sequence":
		elements := got.GetSequence().GetElements()
		if len(elements) != len(want.Elements) {
			t.Errorf("%s: %d element(s), want %d", label, len(elements), len(want.Elements))
			return
		}
		for i, element := range want.Elements {
			checkValue(t, fmt.Sprintf("%s element %d", label, i+1), element, elements[i])
		}
	default:
		if fmt.Sprint(gotValue) != fmt.Sprint(want.Value) {
			t.Errorf("%s: value = %v, want %v", label, gotValue, want.Value)
		}
	}
}

// describeValue reports the set oneof arm of a pb.Value and its payload.
func describeValue(v *pb.Value) (string, interface{}) {
	switch k := v.Kind.(type) {
	case *pb.Value_IntValue:
		return "int_value", k.IntValue
	case *pb.Value_RealValue:
		return "real_value", k.RealValue
	case *pb.Value_RationalValue:
		return "rational_value", k.RationalValue.GetNumerator() + "/" + k.RationalValue.GetDenominator()
	case *pb.Value_BoolValue:
		return "bool_value", k.BoolValue
	case *pb.Value_StringValue:
		return "string_value", k.StringValue
	case *pb.Value_InstanceId:
		return "instance_id", k.InstanceId
	case *pb.Value_Sequence:
		return "sequence", k.Sequence
	case *pb.Value_Quantity:
		return "quantity", describeQuantity(k.Quantity)
	case *pb.Value_Null:
		return "null", nil
	case *pb.Value_Unset:
		return "unset", nil
	case *pb.Value_Metaobject:
		return "metaobject", k.Metaobject.GetElementId() + " : " + k.Metaobject.GetMetaclassId()
	default:
		return "no arm", nil
	}
}

// describeQuantity renders a quantity as "<magnitude> [<unit as written>] =
// <reduction>", which is every part of it a fixture needs to pin.
func describeQuantity(q *pb.Quantity) string {
	if q == nil {
		return ""
	}
	magnitude := "unset"
	switch m := q.GetMagnitude().(type) {
	case *pb.Quantity_IntMagnitude:
		magnitude = strconv.FormatInt(m.IntMagnitude, 10)
	case *pb.Quantity_RealMagnitude:
		magnitude = strconv.FormatFloat(m.RealMagnitude, 'g', -1, 64)
	case *pb.Quantity_RationalMagnitude:
		if r, ok := semantics.CanonicalRational(m.RationalMagnitude.GetNumerator(), m.RationalMagnitude.GetDenominator()); ok {
			magnitude = r.FormatRational()
		}
	}
	return fmt.Sprintf("%s [%s] = %s", magnitude, q.GetUnit(), unitTermText(q.GetUnitTerm()))
}

// unitTermText renders a unit reduction the way fixtures spell it,
// "1000/3600·SI::m·SI::s^-1", with a scale of one and exponents of one implicit.
func unitTermText(term *pb.UnitTerm) string {
	if term == nil {
		return "absent"
	}
	var parts []string
	if term.GetScaleNum() != term.GetScaleDen() {
		parts = append(parts, fmt.Sprintf("%g/%g", term.GetScaleNum(), term.GetScaleDen()))
	}
	for _, factor := range term.GetFactors() {
		if factor.GetExponent() == 1 {
			parts = append(parts, factor.GetUnitId())
			continue
		}
		parts = append(parts, fmt.Sprintf("%s^%g", factor.GetUnitId(), factor.GetExponent()))
	}
	if len(parts) == 0 {
		return "1"
	}
	return strings.Join(parts, "·")
}

func mustFloat(t *testing.T, ev expectedValue) float64 {
	t.Helper()

	f, ok := ev.Value.(float64)
	if !ok {
		t.Fatalf("%s: %v is not a number", ev.Kind, ev.Value)
	}
	return f
}
