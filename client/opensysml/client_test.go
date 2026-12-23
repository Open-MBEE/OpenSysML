package opensysml_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/client/opensysml"
)

const vehicleSource = `package Demo {
	part def Vehicle {
		attribute mass default = 1500.0;
	}
	part sedan : Vehicle {
		attribute :>> mass = 1800.0;
	}
}`

func newClient(t *testing.T) opensysml.Client {
	t.Helper()
	client, err := opensysml.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func parseVehicle(t *testing.T, client opensysml.Client) *opensysml.Model {
	t.Helper()
	model, err := client.ParseSource(context.Background(), vehicleSource)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	return model
}

func TestServerInfoReportsCapabilities(t *testing.T) {
	client := newClient(t)
	info, err := client.ServerInfo(context.Background())
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if !info.Has(opensysml.CapabilityEvaluateSubject) {
		t.Errorf("capabilities %v do not include %s", info.Capabilities, opensysml.CapabilityEvaluateSubject)
	}
	if info.Has("no_such_capability") {
		t.Error("Has answered true for a capability the service does not report")
	}
}

func TestParseSourceAnswersAModel(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	if model.Hash == "" {
		t.Error("model has no hash")
	}
	if model.Root == nil {
		t.Fatal("model has no root")
	}
	if len(model.Diagnostics) != 0 {
		t.Errorf("clean source has diagnostics: %v", model.Diagnostics)
	}
}

func TestASyntaxErrorIsADiagnosticNotAnError(t *testing.T) {
	client := newClient(t)
	model, err := client.ParseSource(context.Background(), "part def {")
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	if len(model.Diagnostics) == 0 {
		t.Error("broken source parsed without diagnostics")
	}
	for _, diag := range model.Diagnostics {
		if diag.Code != "syntax" {
			t.Errorf("syntax error coded %q, want syntax: %s", diag.Code, diag.Message)
		}
	}
}

func TestADiagnosticCarriesItsCode(t *testing.T) {
	client := newClient(t)
	info, err := client.ServerInfo(context.Background())
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if !info.Has(opensysml.CapabilityDiagnosticCodes) {
		t.Errorf("capabilities %v do not include %s", info.Capabilities, opensysml.CapabilityDiagnosticCodes)
	}
	model, err := client.ParseSource(context.Background(), "package P { part def W { part hub : Missing; } }")
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	found := false
	for _, diag := range model.Diagnostics {
		if diag.Code == "" {
			t.Errorf("diagnostic without a code: %s", diag.Message)
		}
		found = found || diag.Code == "unresolved"
	}
	if !found {
		t.Errorf("no unresolved diagnostic among %v", model.Diagnostics)
	}
}

func TestADiagnosticCarriesItsQuickFix(t *testing.T) {
	ctx := t.Context()
	client := newClient(t)
	model, err := client.ParseSource(ctx, `package P {
  private import ScalarValues::*;
  private import ControlFunctions::*;
  part def Vehicle { attribute mass : Real; }
  part vs : Vehicle[*];
  attribute m = vs.{ in v; v.mass };
}`)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	diagnostics, err := client.Diagnostics(ctx, model)
	if err != nil {
		t.Fatalf("Diagnostics: %v", err)
	}
	want := opensysml.Span{File: "<content>", StartLine: 6, StartCol: 26, EndLine: 6, EndCol: 26}
	for _, diagnostic := range diagnostics {
		fixes := diagnostic.Fixes()
		if len(fixes) == 0 {
			continue
		}
		if len(fixes) != 1 || fixes[0].Title != "Declare `v : Vehicle`" || fixes[0].Preferred || len(fixes[0].Edits) != 1 {
			t.Fatalf("fixes = %+v", fixes)
		}
		edit := fixes[0].Edits[0]
		if edit.NewText != " : Vehicle" || edit.Span == nil || *edit.Span != want {
			t.Fatalf("edit = %+v, want insertion at %+v", edit, want)
		}
		fixes[0].Title = ""
		fixes[0].Edits[0].NewText = ""
		edit.Span.StartLine = 0
		again := diagnostic.Fixes()[0]
		if again.Title != "Declare `v : Vehicle`" || again.Edits[0].NewText != " : Vehicle" || *again.Edits[0].Span != want {
			t.Errorf("caller mutated the diagnostic's fix: %+v", again)
		}
		return
	}
	t.Fatalf("diagnostics lack a quick fix: %v", diagnostics)
}

func TestADiagnosticWithoutQuickFixesRemainsComparable(t *testing.T) {
	d := opensysml.Diagnostic{Severity: opensysml.SeverityWarning}
	if d != (opensysml.Diagnostic{Severity: opensysml.SeverityWarning}) || len(d.Fixes()) != 0 {
		t.Fatalf("diagnostic without fixes: %v, fixes = %v", d, d.Fixes())
	}
}

func TestAMissingFileIsNotFound(t *testing.T) {
	client := newClient(t)
	_, err := client.ParseFile(context.Background(), "/nonexistent/path/model.sysml")
	if !errors.Is(err, opensysml.CodeNotFound) {
		t.Errorf("err = %v, want CodeNotFound", err)
	}
}

func TestAnUnknownModelIsNotFound(t *testing.T) {
	client := newClient(t)
	_, err := client.Evaluate(context.Background(), &opensysml.Model{Hash: "no-such-model"}, "2 + 2")
	if !errors.Is(err, opensysml.CodeNotFound) {
		t.Errorf("err = %v, want CodeNotFound", err)
	}
	var statusErr *opensysml.StatusError
	if !errors.As(err, &statusErr) {
		t.Fatalf("err = %T, want *StatusError", err)
	}
	if statusErr.Code != opensysml.CodeNotFound {
		t.Errorf("code = %v, want CodeNotFound", statusErr.Code)
	}
}

func TestANilModelIsInvalid(t *testing.T) {
	client := newClient(t)
	_, err := client.Evaluate(context.Background(), nil, "2 + 2")
	if !errors.Is(err, opensysml.CodeInvalidArgument) {
		t.Errorf("err = %v, want CodeInvalidArgument", err)
	}
}

func TestEvaluateAnswersATypedValue(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	value, err := client.Evaluate(context.Background(), model, "2 + 2")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if got, ok := value.(opensysml.Int); !ok || got != 4 {
		t.Errorf("value = %#v, want Int(4)", value)
	}
}

func TestEvaluateAgainstASubjectReadsItsValue(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	value, err := client.Evaluate(context.Background(), model, "mass",
		opensysml.WithSubject("Demo::sedan"))
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if got, ok := value.(opensysml.Real); !ok || got != 1800.0 {
		t.Errorf("value = %#v, want Real(1800)", value)
	}
}

func TestAnUnparsableExpressionIsAFailureNotAStatus(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	_, err := client.Evaluate(context.Background(), model, "invalid syntax (((")
	if !errors.Is(err, opensysml.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure", err)
	}
	var failure *opensysml.FailureError
	if !errors.As(err, &failure) {
		t.Fatalf("err = %T, want *FailureError", err)
	}
	if failure.Op != "Evaluate" || failure.Message == "" {
		t.Errorf("failure = %+v, want Op Evaluate with a message", failure)
	}
}

func TestLookupSymbolFindsADefinition(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	symbol, err := client.LookupSymbol(context.Background(), model, "Demo::Vehicle")
	if err != nil {
		t.Fatalf("LookupSymbol: %v", err)
	}
	if symbol.Name != "Vehicle" || symbol.Kind == "" {
		t.Errorf("symbol = %+v, want name Vehicle with a kind", symbol)
	}
}

func TestAnUnknownSymbolIsAFailure(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	_, err := client.LookupSymbol(context.Background(), model, "Demo::Nope")
	if !errors.Is(err, opensysml.ErrFailure) {
		t.Errorf("err = %v, want ErrFailure", err)
	}
}

func TestInstantiateAnswersTheReachableInstances(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	instantiation, err := client.Instantiate(context.Background(), model, "Demo::Vehicle")
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if instantiation.Root == nil {
		t.Fatal("instantiation has no root")
	}
	if len(instantiation.Instances) == 0 {
		t.Error("instantiation names no reachable instances")
	}
}

func TestReturnedValuesAreCopiesTheCallerOwns(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	first, err := client.LookupSymbol(context.Background(), model, "Demo::Vehicle")
	if err != nil {
		t.Fatalf("LookupSymbol: %v", err)
	}
	first.Name = "Mutated"
	first.ChildIDs = append(first.ChildIDs[:0], "gone")
	for key := range first.Metadata {
		first.Metadata[key] = "gone"
	}
	second, err := client.LookupSymbol(context.Background(), model, "Demo::Vehicle")
	if err != nil {
		t.Fatalf("LookupSymbol: %v", err)
	}
	if second.Name != "Vehicle" {
		t.Errorf("a mutation of one answer changed the next: name = %q", second.Name)
	}
	for _, child := range second.ChildIDs {
		if child == "gone" {
			t.Error("a mutation of one answer's children changed the next")
		}
	}
}

func TestLookupSymbolListsLibraryMembersOnRequest(t *testing.T) {
	client := newClient(t)
	model := parseVehicle(t, client)
	withheld, err := client.LookupSymbol(context.Background(), model, "Demo::sedan")
	if err != nil {
		t.Fatalf("LookupSymbol: %v", err)
	}
	if withheld.WithheldLibraryMembers == 0 {
		t.Fatalf("symbol = %+v, want library members withheld by default", withheld)
	}
	for _, member := range withheld.Members {
		if member.Library {
			t.Errorf("member %+v listed without WithLibraryMembers", member)
		}
	}
	listed, err := client.LookupSymbol(context.Background(), model, "Demo::sedan", opensysml.WithLibraryMembers())
	if err != nil {
		t.Fatalf("LookupSymbol(WithLibraryMembers): %v", err)
	}
	if listed.WithheldLibraryMembers != 0 {
		t.Errorf("WithheldLibraryMembers = %d, want 0 once they are listed", listed.WithheldLibraryMembers)
	}
	library := 0
	for _, member := range listed.Members {
		if member.Library {
			library++
		}
	}
	if library != withheld.WithheldLibraryMembers {
		t.Errorf("listed %d library members, want the %d withheld before", library, withheld.WithheldLibraryMembers)
	}
}

const annotatedSource = `package D10 {
    metadata def FailureMode { attribute severity : ScalarValues::Integer; }
    #FailureMode part def PumpP;
    part def PumpB { @FailureMode { severity = 3; } }
    part def PumpA;
    metadata pumpA_fm : FailureMode about PumpA { severity = 2; }
}
`

func TestLookupSymbolNamesItsAnnotatingMetadata(t *testing.T) {
	client := newClient(t)
	model, err := client.ParseSource(context.Background(), annotatedSource)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	lookup := func(id string) *opensysml.Symbol {
		t.Helper()
		sym, err := client.LookupSymbol(context.Background(), model, id)
		if err != nil {
			t.Fatalf("LookupSymbol(%s): %v", id, err)
		}
		return sym
	}
	for id, want := range map[string][]string{
		"D10::PumpP":    {"D10::PumpP::@0"},
		"D10::PumpB":    {"D10::PumpB::@0"},
		"D10::PumpA":    {"D10::pumpA_fm"},
		"D10::pumpA_fm": nil,
	} {
		if got := lookup(id).AnnotatingMetadataIDs; !slices.Equal(got, want) {
			t.Errorf("%s: AnnotatingMetadataIDs = %v, want %v", id, got, want)
		}
	}
	// An `about` usage is a member of the namespace it is written in.
	pump := lookup("D10::PumpA")
	if len(pump.ChildIDs) != 0 {
		t.Errorf("D10::PumpA: ChildIDs = %v, want none", pump.ChildIDs)
	}
	usage := lookup(pump.AnnotatingMetadataIDs[0])
	if usage.Kind != "metadataUsage" || usage.Type == nil || usage.Type.ResolvedID != "D10::FailureMode" {
		t.Errorf("usage = %s typed %+v, want a metadataUsage typed D10::FailureMode", usage.Kind, usage.Type)
	}
	if len(usage.Attributes) != 1 || usage.Attributes[0].Name != "severity" || usage.Attributes[0].Value != opensysml.Int(2) {
		t.Errorf("usage attributes = %+v, want severity = 2", usage.Attributes)
	}
}

const conjugatedPortSource = `package Demo {
	port def CmdPort {
		out attribute cmd;
		in attribute ack;
	}
	part def Device {
		port pOut : CmdPort;
		port pIn : ~CmdPort;
	}
}`

func TestLookupSymbolAsMemberOfReportsTheRelativeDirection(t *testing.T) {
	client := newClient(t)
	ctx := context.Background()
	model, err := client.ParseSource(ctx, conjugatedPortSource)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	for _, tc := range []struct {
		feature, memberOf, want string
	}{
		{"Demo::CmdPort::cmd", "", "out"},
		{"Demo::CmdPort::ack", "", "in"},
		{"Demo::CmdPort::cmd", "Demo::Device::pOut", "out"},
		{"Demo::CmdPort::ack", "Demo::Device::pOut", "in"},
		{"Demo::CmdPort::cmd", "Demo::Device::pIn", "in"},
		{"Demo::CmdPort::ack", "Demo::Device::pIn", "out"},
	} {
		var opts []opensysml.SymbolOption
		if tc.memberOf != "" {
			opts = append(opts, opensysml.AsMemberOf(tc.memberOf))
		}
		symbol, err := client.LookupSymbol(ctx, model, tc.feature, opts...)
		if err != nil {
			t.Fatalf("LookupSymbol(%s as a member of %q): %v", tc.feature, tc.memberOf, err)
		}
		if got := symbol.Metadata["direction"]; got != tc.want {
			t.Errorf("%s as a member of %q: direction = %q, want %q", tc.feature, tc.memberOf, got, tc.want)
		}
	}
	// The port lists the features it is asked about as its members.
	port, err := client.LookupSymbol(ctx, model, "Demo::Device::pIn")
	if err != nil {
		t.Fatalf("LookupSymbol: %v", err)
	}
	listed := map[string]bool{}
	for _, member := range port.Members {
		listed[member.ID] = true
	}
	if !listed["Demo::CmdPort::cmd"] || !listed["Demo::CmdPort::ack"] {
		t.Errorf("pIn members = %+v, want cmd and ack", port.Members)
	}
	if _, err := client.LookupSymbol(ctx, model, "Demo::CmdPort::cmd", opensysml.AsMemberOf("Demo::Missing")); err == nil {
		t.Error("LookupSymbol as a member of an unknown type succeeded")
	}
}

const writtenFactsSource = `package P {
	part def <PD> D {
		doc /* what D is */
		attribute mass default 1;
	}
	part def Sub :> D;
	action def A { first start then done; }
}`

func TestLookupSymbolReportsWrittenFactsAndDerivesOnRequest(t *testing.T) {
	client := newClient(t)
	ctx := context.Background()
	model, err := client.ParseSource(ctx, writtenFactsSource)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	lookup := func(id string, opts ...opensysml.SymbolOption) *opensysml.Symbol {
		t.Helper()
		symbol, err := client.LookupSymbol(ctx, model, id, opts...)
		if err != nil {
			t.Fatalf("LookupSymbol(%s): %v", id, err)
		}
		return symbol
	}
	d := lookup("P::D")
	if d.ShortName != "PD" || d.OwnerID != "P" || d.Metaclass != "PartDefinition" || d.IsIndividual == nil || *d.IsIndividual {
		t.Errorf("P::D = short name %q, owner %q, metaclass %q, individual %v", d.ShortName, d.OwnerID, d.Metaclass, d.IsIndividual)
	}
	if len(d.Documentation) != 1 || d.Documentation[0].Body != "what D is " {
		t.Errorf("P::D documentation = %+v", d.Documentation)
	}
	if d.Properties != nil || d.AllSupertypes != nil {
		t.Errorf("P::D derives %+v and %+v unasked", d.Properties, d.AllSupertypes)
	}
	mass := lookup("P::D::mass")
	if mass.Value == nil || !mass.Value.IsDefault || mass.Value.ExpressionID == "" || mass.IsComposite == nil || mass.IsEnd == nil || *mass.IsEnd {
		t.Errorf("P::D::mass = value %+v, composite %v, end %v", mass.Value, mass.IsComposite, mass.IsEnd)
	}
	a := lookup("P::A", opensysml.WithProperties("ownedMember"))
	members := a.Property("ownedMember").Elements()
	if len(members) != 1 {
		t.Fatalf("P::A ownedMember = %+v", a.Properties)
	}
	succession := lookup(members[0].ID, opensysml.ByElementID(), opensysml.WithProperties("sourceFeature", "targetFeature"))
	if len(succession.Property("sourceFeature").Elements()) != 1 || len(succession.Property("targetFeature").Elements()) != 1 {
		t.Errorf("succession properties = %+v", succession.Properties)
	}
	// An id a derived read answered reopens on the default path, which states no lookup kind.
	reopened := 0
	for _, end := range lookup(members[0].ID, opensysml.ByElementID(), opensysml.WithProperties("connectorEnd")).Property("connectorEnd").Elements() {
		for _, relationship := range lookup(end.ID, opensysml.ByElementID(), opensysml.WithProperties("ownedRelationship")).Property("ownedRelationship").Elements() {
			if again := lookup(relationship.ID, opensysml.WithProperties("isImplied")); again.ID != relationship.ID {
				t.Errorf("%s reopened as %q", relationship.ID, again.ID)
			}
			reopened++
		}
	}
	if reopened == 0 {
		t.Error("no relationship id was reopened")
	}
	sub := lookup("P::Sub", opensysml.WithAllSupertypes())
	if len(sub.AllSupertypes) < 2 || sub.AllSupertypes[0].ID != "P::D" {
		t.Errorf("P::Sub all supertypes = %+v", sub.AllSupertypes)
	}
}
