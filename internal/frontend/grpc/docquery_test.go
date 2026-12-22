package grpc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docset"
	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

// telescopeFixture is the document pipeline's own telescope-domain fixture, so
// the service answers exactly what the renderer's goldens lock in.
const telescopeFixture = "../../doc/docrender/testdata/telescope_report.sysml"

// telescopeGolden is the Markdown the fixture's MassReport renders to.
const telescopeGolden = "../../doc/docrender/testdata/telescope_report.golden.md"

// telescopeHTMLGolden is the standalone HTML page the same document renders to.
const telescopeHTMLGolden = "../../doc/docrender/testdata/telescope_report.golden.html"

// defaultedFixture declares queries whose parameters carry defaults.
const defaultedFixture = "../../doc/docrender/testdata/defaulted_queries.sysml"

// quantityFixture declares quantity-valued attributes and queries over them.
const quantityFixture = "../../doc/docrender/testdata/quantity_report.sysml"

// verdictFixture declares assertions on a car and queries over their verdicts.
const verdictFixture = "../../doc/docrender/testdata/verdict_report.sysml"

// parseTelescope loads the telescope fixture into a fresh service.
func parseTelescope(t *testing.T, srv *Service) string {
	t.Helper()
	return parseFixture(t, srv, telescopeFixture)
}

// parseFixture loads a fixture file into a fresh service.
func parseFixture(t *testing.T, srv *Service, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: string(content)},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	return parsed.ModelHash
}

// element binds a model element by qualified name.
func element(fqn string) *pb.DocumentValue {
	return &pb.DocumentValue{Kind: &pb.DocumentValue_ElementId{ElementId: fqn}}
}

// binding binds one parameter to values.
func binding(parameter string, values ...*pb.DocumentValue) *pb.DocumentQueryBinding {
	return &pb.DocumentQueryBinding{Parameter: parameter, Values: values}
}

// protoMagnitude reads a quantity's magnitude whichever arm carries it.
func protoMagnitude(q *pb.Quantity) float64 {
	if realMag, ok := q.GetMagnitude().(*pb.Quantity_RealMagnitude); ok {
		return realMag.RealMagnitude
	}
	return float64(q.GetIntMagnitude())
}

// stringCell reads a cell expected to hold one string value.
func stringCell(t *testing.T, cell *pb.DocumentQueryCell) string {
	t.Helper()
	if len(cell.Values) != 1 {
		t.Fatalf("cell holds %d values, want 1", len(cell.Values))
	}
	return cell.Values[0].GetStringValue()
}

func TestRunDocumentQueryAnswersTypedRows(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)

	resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash,
		QueryId:   "Observatory::SubsystemTable",
		Bindings:  []*pb.DocumentQueryBinding{binding("root", element("Observatory::telescope"))},
	})
	if err != nil {
		t.Fatalf("RunDocumentQuery failed: %v", err)
	}

	columns := make([]string, 0, len(resp.Columns))
	for _, column := range resp.Columns {
		columns = append(columns, column.Name)
	}
	if len(columns) != 2 || columns[0] != "name" || columns[1] != "mass" {
		t.Fatalf("columns = %v, want [name mass]", columns)
	}

	wantNames := []string{"baffle|shroud *tricky*", "mount", "optics", "segmentControl"}
	wantMasses := []float64{1.5, 15, 8.5, 20}
	wantElements := []string{
		"Observatory::telescope::baffle|shroud *tricky*",
		"Observatory::telescope::mount",
		"Observatory::telescope::optics",
		"Observatory::telescope::segmentControl",
	}
	if len(resp.Rows) != len(wantNames) {
		t.Fatalf("rows = %d, want %d", len(resp.Rows), len(wantNames))
	}
	for i, row := range resp.Rows {
		if got := row.Element.GetElementId(); got != wantElements[i] {
			t.Errorf("row %d element = %q, want %q", i, got, wantElements[i])
		}
		if got := row.Element.GetElementType(); got != "PartUsage" {
			t.Errorf("row %d element type = %q, want PartUsage", i, got)
		}
		if len(row.Cells) != 2 {
			t.Fatalf("row %d holds %d cells, want 2", i, len(row.Cells))
		}
		if got := stringCell(t, row.Cells[0]); got != wantNames[i] {
			t.Errorf("row %d name = %q, want %q", i, got, wantNames[i])
		}
		massValues := row.Cells[1].Values
		if len(massValues) != 1 || massValues[0].GetRealValue() != wantMasses[i] {
			t.Errorf("row %d mass = %v, want %v", i, massValues, wantMasses[i])
		}
	}
}

// TestRunDocumentQueryAnswersQuantities: a quantity-valued attribute is answered
// as a quantity value keeping its magnitude and the unit the model spelt.
func TestRunDocumentQueryAnswersQuantities(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseFixture(t, srv, quantityFixture)

	resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash,
		QueryId:   "Launcher::Masses",
		Bindings:  []*pb.DocumentQueryBinding{binding("root", element("Launcher::rocket"))},
	})
	if err != nil {
		t.Fatalf("RunDocumentQuery failed: %v", err)
	}
	want := []struct {
		name      string
		magnitude int64
		unit      string
		tonnes    float64
	}{
		{"s1", 2290000, "kg", 2290},
		{"s2", 119000, "kg", 119},
		{"probe", 500000, "g", 500},
	}
	if len(resp.Rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(resp.Rows), len(want))
	}
	for i, row := range resp.Rows {
		if got := stringCell(t, row.Cells[0]); got != want[i].name {
			t.Errorf("row %d name = %q, want %q", i, got, want[i].name)
		}
		mass := row.Cells[1].Values
		if len(mass) != 1 || mass[0].GetQuantity() == nil {
			t.Fatalf("row %d mass = %v, want one quantity", i, mass)
		}
		got := mass[0].GetQuantity()
		if got.GetIntMagnitude() != want[i].magnitude || got.GetUnit() != want[i].unit {
			t.Errorf("row %d mass = %v, want %d [%s]", i, got, want[i].magnitude, want[i].unit)
		}
		if len(got.GetUnitTerm().GetFactors()) == 0 {
			t.Errorf("row %d mass carries no unit term: %v", i, got)
		}
		tonnes := row.Cells[2].Values
		if len(tonnes) != 1 || tonnes[0].GetQuantity() == nil {
			t.Fatalf("row %d tonnes = %v, want one quantity", i, tonnes)
		}
		if got := tonnes[0].GetQuantity(); got.GetRealMagnitude() != want[i].tonnes || got.GetUnit() != want[i].unit {
			t.Errorf("row %d tonnes = %v, want %v [%s]", i, got, want[i].tonnes, want[i].unit)
		}
	}
}

// TestRunDocumentQueryAnswersVerdicts: a row Verdicts answered over the model
// alone is a verdict value: the assertion checked on the car as declared, its
// path, status and reason, while its projected cells read the same properties.
func TestRunDocumentQueryAnswersVerdicts(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseFixture(t, srv, verdictFixture)

	resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash,
		QueryId:   "Garage::Checks",
		Bindings:  []*pb.DocumentQueryBinding{binding("root", element("Garage::car"))},
	})
	if err != nil {
		t.Fatalf("RunDocumentQuery failed: %v", err)
	}
	if len(resp.Rows) < 4 {
		t.Fatalf("rows = %d, want the car's assertions and those of what it holds", len(resp.Rows))
	}
	byText := make(map[string]*pb.DocumentVerdict)
	for i, row := range resp.Rows {
		verdict := row.Element.GetVerdict()
		if verdict == nil {
			t.Fatalf("row %d element = %v, want a verdict", i, row.Element)
		}
		byText[verdict.Text+" on "+verdict.Path] = verdict
		if got := stringCell(t, row.Cells[0]); got != verdict.Path {
			t.Errorf("row %d path cell = %q, verdict path = %q", i, got, verdict.Path)
		}
		if got := stringCell(t, row.Cells[2]); got != verdict.Verdict {
			t.Errorf("row %d verdict cell = %q, verdict = %q", i, got, verdict.Verdict)
		}
	}
	massOk := byText["assert constraint massOk on Garage::car"]
	if massOk == nil || massOk.Verdict != "holds" || massOk.Kind != "constraint" || massOk.Reason != "" ||
		massOk.Assertion.GetElementId() != "Garage::Car::massOk" ||
		massOk.Assertion.GetElementType() != "AssertConstraintUsage" {
		t.Errorf("massOk = %v, want a holding constraint on Garage::Car::massOk", massOk)
	}
	fits := byText["assert constraint fits on Garage::car"]
	if fits == nil || fits.Verdict != "undecided" || !strings.Contains(fits.Reason, "capacity") {
		t.Errorf("fits = %v, want undecided over the unbound capacity", fits)
	}
	powerLow := byText["assert constraint powerLow on Garage::car.engine"]
	if powerLow == nil || powerLow.Verdict != "violated" || powerLow.Condition == "" || powerLow.Reason == "" {
		t.Errorf("powerLow = %v, want violated with its condition and reason", powerLow)
	}
	satisfied := byText["satisfy strongEngine by car.engine on Garage::car.engine"]
	if satisfied == nil || satisfied.Kind != "satisfaction" || satisfied.Verdict != "holds" ||
		satisfied.Assertion.GetElementId() != "" || satisfied.Assertion.GetElementType() != "SatisfyRequirementUsage" ||
		strings.Join(satisfied.Verification, ",") != "pass" {
		t.Errorf("satisfaction = %v, want a holding anonymous satisfy verified by a pass", satisfied)
	}
	verified := byText["verification Garage::checkEngine on Garage::car.engine"]
	if verified == nil || verified.Kind != "verification" || verified.Verdict != "holds" ||
		strings.Join(verified.Verification, ",") != "pass" {
		t.Errorf("verification = %v, want the passing case's row", verified)
	}
}

// TestRunDocumentQueryBindsQuantities: a quantity a query answered binds back
// into a parameter of its dimension; bound to a String parameter it is refused.
func TestRunDocumentQueryBindsQuantities(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseFixture(t, srv, quantityFixture)
	root := binding("root", element("Launcher::rocket"))

	answered, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash, QueryId: "Launcher::Masses", Bindings: []*pb.DocumentQueryBinding{root},
	})
	if err != nil {
		t.Fatalf("RunDocumentQuery Masses failed: %v", err)
	}
	budget := answered.Rows[0].Cells[1].Values[0]
	if budget.GetQuantity() == nil {
		t.Fatalf("answered mass = %v, want a quantity", budget)
	}

	resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash, QueryId: "Launcher::Margin",
		Bindings: []*pb.DocumentQueryBinding{root, binding("budget", budget)},
	})
	if err != nil {
		t.Fatalf("RunDocumentQuery Margin failed: %v", err)
	}
	want := []struct {
		name   string
		margin float64
		unit   string
	}{{"s1", 0, "kg"}, {"s2", 2171000, "kg"}, {"probe", 2289500, "kg"}}
	if len(resp.Rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(resp.Rows), len(want))
	}
	for i, row := range resp.Rows {
		if got := stringCell(t, row.Cells[0]); got != want[i].name {
			t.Errorf("row %d name = %q, want %q", i, got, want[i].name)
		}
		margin := row.Cells[1].Values
		if len(margin) != 1 || margin[0].GetQuantity() == nil {
			t.Fatalf("row %d margin = %v, want one quantity", i, margin)
		}
		if got := margin[0].GetQuantity(); protoMagnitude(got) != want[i].margin || got.GetUnit() != want[i].unit {
			t.Errorf("row %d margin = %v, want %v [%s]", i, got, want[i].margin, want[i].unit)
		}
	}

	_, err = srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash, QueryId: "Launcher::Named",
		Bindings: []*pb.DocumentQueryBinding{root, binding("label", budget)},
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("quantity bound to a String parameter: err = %v, want %s", err, connect.CodeInvalidArgument)
	}
}

func TestRunDocumentQueryBindsScalars(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)

	resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash,
		QueryId:   "Observatory::HeavySubsystemNames",
		Bindings: []*pb.DocumentQueryBinding{
			binding("root", element("Observatory::telescope")),
			binding("threshold", &pb.DocumentValue{Kind: &pb.DocumentValue_StringValue{StringValue: "10"}}),
		},
	})
	if err != nil {
		t.Fatalf("RunDocumentQuery failed: %v", err)
	}
	names := make([]string, 0, len(resp.Rows))
	for _, row := range resp.Rows {
		names = append(names, stringCell(t, row.Cells[0]))
	}
	if len(names) != 2 || names[0] != "mount" || names[1] != "segmentControl" {
		t.Fatalf("names = %v, want [mount segmentControl]", names)
	}
}

func TestRunDocumentQueryUsesParameterDefaults(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseFixture(t, srv, defaultedFixture)

	namesOf := func(t *testing.T, query string, bindings ...*pb.DocumentQueryBinding) []string {
		t.Helper()
		resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: query, Bindings: bindings,
		})
		if err != nil {
			t.Fatalf("RunDocumentQuery %s failed: %v", query, err)
		}
		names := make([]string, 0, len(resp.Rows))
		for _, row := range resp.Rows {
			names = append(names, stringCell(t, row.Cells[0]))
		}
		return names
	}

	if got := namesOf(t, "Observatory::HeavySubsystems"); !slices.Equal(got, []string{"mount", "segmentControl"}) {
		t.Errorf("defaulted names = %v, want [mount segmentControl]", got)
	}
	if got := namesOf(t, "Observatory::LightSubsystems"); !slices.Equal(got, []string{"mount", "optics", "segmentControl"}) {
		t.Errorf("redefined default names = %v, want [mount optics segmentControl]", got)
	}
	got := namesOf(t, "Observatory::HeavySubsystems",
		binding("root", element("Observatory::instruments")),
		binding("threshold", &pb.DocumentValue{Kind: &pb.DocumentValue_StringValue{StringValue: "1"}}))
	if !slices.Equal(got, []string{"spectrograph"}) {
		t.Errorf("explicitly bound names = %v, want [spectrograph]", got)
	}
}

func TestRunDocumentQueryAnswersEmptyRows(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)

	resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash,
		QueryId:   "Observatory::MissingSubsystems",
		Bindings:  []*pb.DocumentQueryBinding{binding("root", element("Observatory::telescope"))},
	})
	if err != nil {
		t.Fatalf("RunDocumentQuery failed: %v", err)
	}
	if len(resp.Columns) != 2 {
		t.Errorf("columns = %d, want 2: an empty answer still says what it projects", len(resp.Columns))
	}
	if len(resp.Rows) != 0 {
		t.Errorf("rows = %d, want 0", len(resp.Rows))
	}
}

func TestRunDocumentQueryIsDeterministic(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)

	request := &pb.RunDocumentQueryRequest{
		ModelHash: hash,
		QueryId:   "Observatory::SubsystemTable",
		Bindings:  []*pb.DocumentQueryBinding{binding("root", element("Observatory::telescope"))},
	}
	first, err := srv.RunDocumentQuery(context.Background(), request)
	if err != nil {
		t.Fatalf("RunDocumentQuery failed: %v", err)
	}
	second, err := srv.RunDocumentQuery(context.Background(), request)
	if err != nil {
		t.Fatalf("RunDocumentQuery failed: %v", err)
	}
	if first.String() != second.String() {
		t.Errorf("two runs answered differently:\n%s\n%s", first, second)
	}
}

func TestRunDocumentQueryFailures(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)
	root := binding("root", element("Observatory::telescope"))

	cases := []struct {
		name    string
		request *pb.RunDocumentQueryRequest
		code    connect.Code
	}{
		{"unknown model", &pb.RunDocumentQueryRequest{
			ModelHash: "deadbeef", QueryId: "Observatory::SubsystemTable",
		}, connect.CodeNotFound},
		{"unnamed query", &pb.RunDocumentQueryRequest{
			ModelHash: hash,
		}, connect.CodeInvalidArgument},
		{"unknown query", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::NoSuchQuery",
		}, connect.CodeNotFound},
		{"not a query", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::Subsystem",
		}, connect.CodeInvalidArgument},
		{"unknown binding", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::SubsystemTable",
			Bindings: []*pb.DocumentQueryBinding{root, binding("depth",
				&pb.DocumentValue{Kind: &pb.DocumentValue_IntValue{IntValue: 3}})},
		}, connect.CodeInvalidArgument},
		{"missing binding", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::SubsystemTable",
		}, connect.CodeInvalidArgument},
		{"binding type", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::HeavySubsystemNames",
			Bindings: []*pb.DocumentQueryBinding{root, binding("threshold",
				&pb.DocumentValue{Kind: &pb.DocumentValue_IntValue{IntValue: 10}})},
		}, connect.CodeInvalidArgument},
		{"unknown bound element", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::SubsystemTable",
			Bindings: []*pb.DocumentQueryBinding{binding("root", element("Observatory::nothing"))},
		}, connect.CodeInvalidArgument},
		{"unnamed binding", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::SubsystemTable",
			Bindings: []*pb.DocumentQueryBinding{binding("",
				&pb.DocumentValue{Kind: &pb.DocumentValue_IntValue{IntValue: 1}})},
		}, connect.CodeInvalidArgument},
		{"bound infinity", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::SubsystemTable",
			Bindings: []*pb.DocumentQueryBinding{binding("root",
				&pb.DocumentValue{Kind: &pb.DocumentValue_Infinity{Infinity: true}})},
		}, connect.CodeInvalidArgument},
		{"bound verdict", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::SubsystemTable",
			Bindings: []*pb.DocumentQueryBinding{binding("root",
				&pb.DocumentValue{Kind: &pb.DocumentValue_Verdict{Verdict: &pb.DocumentVerdict{Kind: "constraint"}}})},
		}, connect.CodeInvalidArgument},
		{"valueless binding", &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Observatory::SubsystemTable",
			Bindings: []*pb.DocumentQueryBinding{binding("root", &pb.DocumentValue{})},
		}, connect.CodeInvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.RunDocumentQuery(context.Background(), tc.request)
			if connect.CodeOf(err) != tc.code {
				t.Errorf("code = %v (%v), want %v", connect.CodeOf(err), err, tc.code)
			}
		})
	}
}

func TestRunDocumentQueryRequiresCapability(t *testing.T) {
	t.Parallel()
	srv := mustNewServiceWithout(t, CapabilityDocumentQuery)
	_, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: "any", QueryId: "Any",
	})
	if connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Errorf("code = %v, want Unimplemented", connect.CodeOf(err))
	}
}

// A query that names no element fails the call with the QVTS record as a
// QueryOutcome detail, so a client reads the frontier and not just the message.
func TestRunDocumentQueryAttachesTheOutcomeDetail(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, `package Observatory {
	private import DocumentQueries::*;
	part telescope;
	calc def Misspelled :> Query { Named(qualifiedName = "Observatory::telescop") }
}`)
	_, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{ModelHash: hash, QueryId: "Observatory::Misspelled"})
	var connErr *connect.Error
	if !errors.As(err, &connErr) || connErr.Code() != connect.CodeFailedPrecondition {
		t.Fatalf("error = %v, want FailedPrecondition", err)
	}
	var outcome *pb.QueryOutcome
	for _, detail := range connErr.Details() {
		msg, valueErr := detail.Value()
		if valueErr != nil {
			t.Fatal(valueErr)
		}
		if typed, ok := msg.(*pb.QueryOutcome); ok {
			outcome = typed
		}
	}
	if outcome == nil {
		t.Fatalf("no QueryOutcome detail on %v", err)
	}
	if outcome.Kind != "pathError" || outcome.Step != "Named(Observatory::telescop)" || len(outcome.Failures) != 1 {
		t.Fatalf("outcome = %v", outcome)
	}
	frontier := outcome.Failures[0].Frontier
	if frontier.At != "Observatory" || frontier.Nearest != "telescope" || len(frontier.Members) == 0 {
		t.Errorf("frontier = %v, want Observatory with its members and nearest telescope", frontier)
	}
}

func TestDocumentStatusMapsBudgetExhaustion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind queryexec.ErrorKind
		code connect.Code
	}{
		{queryexec.ErrorVisitBudget, connect.CodeResourceExhausted},
		{queryexec.ErrorInvocationBudget, connect.CodeResourceExhausted},
		{queryexec.ErrorInvocationDepth, connect.CodeResourceExhausted},
		{queryexec.ErrorUnsupportedOperation, connect.CodeFailedPrecondition},
		{queryexec.ErrorUnknownProperty, connect.CodeFailedPrecondition},
		{queryexec.ErrorUnknownBinding, connect.CodeInvalidArgument},
	}
	for _, tc := range cases {
		err := documentStatus(&queryexec.Error{Kind: tc.kind, Query: "Q"})
		if connect.CodeOf(err) != tc.code {
			t.Errorf("%s: code = %v, want %v", tc.kind, connect.CodeOf(err), tc.code)
		}
	}
}

// A query that spent a runtime budget collecting evidence is reported as
// RESOURCE_EXHAUSTED over RunDocumentQuery, not as a model fault or an argument.
func TestDocumentStatusMapsEvidenceBudgetToResourceExhausted(t *testing.T) {
	t.Parallel()
	for name, budget := range map[string]error{
		"steps":    runtime.ErrStepLimitExceeded,
		"elements": runtime.ErrElementLimitExceeded,
	} {
		read := &queryexec.Error{Kind: queryexec.ErrorUnevaluableFeature,
			Cause: fmt.Errorf("evidence probe: %w", budget)}
		if code := connect.CodeOf(documentStatus(read)); code != connect.CodeResourceExhausted {
			t.Errorf("%s: code = %v, want %v: %v", name, code, connect.CodeResourceExhausted, read)
		}
	}
	read := &queryexec.Error{Kind: queryexec.ErrorUnevaluableFeature, Cause: errors.New("bad value")}
	if code := connect.CodeOf(documentStatus(read)); code != connect.CodeFailedPrecondition {
		t.Errorf("a model's feature read: code = %v, want %v", code, connect.CodeFailedPrecondition)
	}
	argument := &queryexec.Error{Kind: queryexec.ErrorUnknownBinding}
	if code := connect.CodeOf(documentStatus(argument)); code != connect.CodeInvalidArgument {
		t.Errorf("an argument: code = %v, want %v", code, connect.CodeInvalidArgument)
	}
}

func TestRenderDocumentMatchesTheRendererGolden(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)

	resp, err := srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
		ModelHash: hash, DocumentId: "Observatory::MassReport",
	})
	if err != nil {
		t.Fatalf("RenderDocument failed: %v", err)
	}
	golden, err := os.ReadFile(telescopeGolden)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if resp.Markdown != string(golden) {
		t.Errorf("markdown differs from the renderer's golden:\n%s", resp.Markdown)
	}
	if resp.FileName != "Observatory-MassReport.md" {
		t.Errorf("file name = %q, want the one a rendered set writes", resp.FileName)
	}
}

// TestRenderDocumentAsciiDocMatchesTheRendererGolden: form "asciidoc" answers
// the AsciiDoc backend's document in asciidoc, the other forms left empty,
// under the .adoc file name a rendered set writes.
func TestRenderDocumentAsciiDocMatchesTheRendererGolden(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)

	resp, err := srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
		ModelHash: hash, DocumentId: "Observatory::MassReport", Form: "asciidoc",
	})
	if err != nil {
		t.Fatalf("RenderDocument(asciidoc) failed: %v", err)
	}
	golden, err := os.ReadFile(strings.TrimSuffix(telescopeHTMLGolden, ".html") + ".adoc")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if resp.Asciidoc != string(golden) {
		t.Errorf("asciidoc differs from the renderer's golden:\n%s", resp.Asciidoc)
	}
	if resp.Markdown != "" || resp.Html != "" {
		t.Errorf("asciidoc form also answered markdown or html:\n%s%s", resp.Markdown, resp.Html)
	}
	if resp.FileName != "Observatory-MassReport.adoc" {
		t.Errorf("file name = %q, want the one a rendered set writes", resp.FileName)
	}
	_, err = srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
		ModelHash: hash, DocumentId: "Observatory::MassReport", Form: "pdf",
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("RenderDocument(pdf) error = %v, want INVALID_ARGUMENT naming the forms", err)
	}
}

// TestRenderDocumentHTMLMatchesTheRendererGolden: form "html" answers the HTML
// backend's standalone page in html and leaves markdown empty; the explicit
// "markdown" form answers what the empty form does.
func TestRenderDocumentHTMLMatchesTheRendererGolden(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)

	resp, err := srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
		ModelHash: hash, DocumentId: "Observatory::MassReport", Form: "html",
	})
	if err != nil {
		t.Fatalf("RenderDocument(html) failed: %v", err)
	}
	golden, err := os.ReadFile(telescopeHTMLGolden)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if resp.Html != string(golden) {
		t.Errorf("html differs from the renderer's golden:\n%s", resp.Html)
	}
	if resp.Markdown != "" {
		t.Errorf("html form also answered markdown:\n%s", resp.Markdown)
	}
	if resp.FileName != "Observatory-MassReport.html" {
		t.Errorf("file name = %q, want the one a rendered set writes", resp.FileName)
	}

	resp, err = srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
		ModelHash: hash, DocumentId: "Observatory::MassReport", Form: "markdown",
	})
	if err != nil {
		t.Fatalf("RenderDocument(markdown) failed: %v", err)
	}
	markdown, err := os.ReadFile(telescopeGolden)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if resp.Markdown != string(markdown) || resp.Html != "" {
		t.Errorf("markdown form: markdown matches golden = %v, html = %q", resp.Markdown == string(markdown), resp.Html)
	}
}

func TestRenderDocumentUsesParameterDefaults(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseFixture(t, srv, defaultedFixture)

	resp, err := srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
		ModelHash: hash, DocumentId: "Observatory::DefaultedReport",
	})
	if err != nil {
		t.Fatalf("RenderDocument failed: %v", err)
	}
	for _, want := range []string{
		"| mount | 15 |\n| segmentControl | 20 |",
		"- mount 15\n- optics 8.5\n- segmentControl 20",
		"- spectrograph 4",
	} {
		if !strings.Contains(resp.Markdown, want) {
			t.Errorf("markdown lacks %q:\n%s", want, resp.Markdown)
		}
	}
}

// A document rendered on its own links a sibling by the file a set of the same
// form writes it to, tag included, in Markdown and in HTML alike.
func TestRenderDocumentLinksSiblingsByPlannedFiles(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: `package Reports {
	private import DocumentQueries::*;

	ref shouting : WEEKLY;

	part def Weekly :> Document {
		attribute redefines title = "Weekly";
		part intro : Paragraph {
			part see : Ref {
				ref redefines target = shouting;
			}
		}
	}
	part def WEEKLY :> Document {
		attribute redefines title = "WEEKLY";
	}
}
`},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	names := []string{"Reports::Weekly", "Reports::WEEKLY"}
	for _, form := range []struct {
		form, extension, link string
		rendered              func(*pb.RenderDocumentResponse) string
	}{
		{"markdown", ".md", "](%s)", func(r *pb.RenderDocumentResponse) string { return r.Markdown }},
		{"html", ".html", `href="%s"`, func(r *pb.RenderDocumentResponse) string { return r.Html }},
	} {
		files, err := docset.Files(names, form.extension)
		if err != nil {
			t.Fatalf("DocumentFiles: %v", err)
		}
		if !regexp.MustCompile(`^Reports-WEEKLY~[0-9a-f]+\` + form.extension + `$`).MatchString(files["Reports::WEEKLY"]) {
			t.Fatalf("planned file %q is not tagged", files["Reports::WEEKLY"])
		}
		resp, err := srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
			ModelHash: parsed.ModelHash, DocumentId: "Reports::Weekly", Form: form.form,
		})
		if err != nil {
			t.Fatalf("RenderDocument(%s) failed: %v", form.form, err)
		}
		want := fmt.Sprintf(form.link, files["Reports::WEEKLY"])
		if !strings.Contains(form.rendered(resp), want) {
			t.Errorf("%s lacks %q:\n%s", form.form, want, form.rendered(resp))
		}
	}
}

func TestRenderDocumentFailures(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseTelescope(t, srv)

	cases := []struct {
		name    string
		request *pb.RenderDocumentRequest
		code    connect.Code
	}{
		{"unknown model", &pb.RenderDocumentRequest{
			ModelHash: "deadbeef", DocumentId: "Observatory::MassReport",
		}, connect.CodeNotFound},
		{"unnamed document", &pb.RenderDocumentRequest{
			ModelHash: hash,
		}, connect.CodeInvalidArgument},
		{"unknown document", &pb.RenderDocumentRequest{
			ModelHash: hash, DocumentId: "Observatory::NoSuchReport",
		}, connect.CodeNotFound},
		{"not a document", &pb.RenderDocumentRequest{
			ModelHash: hash, DocumentId: "Observatory::SubsystemTable",
		}, connect.CodeInvalidArgument},
		{"unknown form", &pb.RenderDocumentRequest{
			ModelHash: hash, DocumentId: "Observatory::MassReport", Form: "pdf",
		}, connect.CodeInvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.RenderDocument(context.Background(), tc.request)
			if connect.CodeOf(err) != tc.code {
				t.Errorf("code = %v (%v), want %v", connect.CodeOf(err), err, tc.code)
			}
		})
	}
}

func TestRenderDocumentRequiresCapability(t *testing.T) {
	t.Parallel()
	srv := mustNewServiceWithout(t, CapabilityRenderDocument)
	_, err := srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
		ModelHash: "any", DocumentId: "Any",
	})
	if connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Errorf("code = %v, want Unimplemented", connect.CodeOf(err))
	}
}
