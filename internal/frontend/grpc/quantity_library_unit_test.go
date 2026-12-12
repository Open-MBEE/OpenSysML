package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
)

// A quantity the service sends is read back beside a model package of the name of the
// library package its base units are declared in: a unit id names the element it was sent for.
func TestQuantityRoundTripBesideAModelPackageOfTheUnitLibrarysName(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	resp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: "package SI { part def Mine; }\npackage P { attribute d = 2.0 [USCustomaryUnits::ft]; }\n"},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	cached, ok := srv.cache.Get(resp.ModelHash)
	if !ok {
		t.Fatal("parsed model is not cached")
	}
	idx, sem := cached.Index, NewSymbolContext(cached.Index).Semantics

	for _, expr := range []string{"2.0 [USCustomaryUnits::ft]", "2.0 [USCustomaryUnits::ft] / 4.0 [USCustomaryUnits::lb]"} {
		t.Run(expr, func(t *testing.T) {
			sent := mustEvaluateQuantity(t, srv, resp.ModelHash, expr)
			val, err := protoconv.ProtoToValueIn(&pb.Value{Kind: &pb.Value_Quantity{Quantity: sent}}, idx, sem)
			if err != nil {
				t.Fatalf("ProtoToValueIn(%s over %s): %v", sent.GetUnit(), describeUnitTerm(sent.GetUnitTerm()), err)
			}
			if val.Kind != runtime.ValQuantity || val.Quantity() == nil {
				t.Fatalf("kind = %v, want a quantity", val.Kind)
			}
			back := protoconv.QuantityToProto(val.Quantity(), idx)
			if back.GetUnit() != sent.GetUnit() || describeUnitTerm(back.GetUnitTerm()) != describeUnitTerm(sent.GetUnitTerm()) {
				t.Errorf("read back as %q over %q, want %q over %q", back.GetUnit(), describeUnitTerm(back.GetUnitTerm()),
					sent.GetUnit(), describeUnitTerm(sent.GetUnitTerm()))
			}
		})
	}
}

// A base unit id the service reports is read back as the element it was reported for, where the
// model declares a unit of the library unit's qualified name: each as its own.
func TestBaseUnitIDRoundTripsBesideAModelUnitOfTheLibraryUnitsName(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	resp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: "package SI { private import ISQ::*; attribute <m> metre : LengthUnit; }\n" +
			"package P { attribute d = 2.0 [USCustomaryUnits::ft]; attribute e = 3.0 [SI::metre]; }\n"},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	cached, ok := srv.cache.Get(resp.ModelHash)
	if !ok {
		t.Fatal("parsed model is not cached")
	}
	idx, sem := cached.Index, NewSymbolContext(cached.Index).Semantics

	for expr, library := range map[string]bool{"2.0 [USCustomaryUnits::ft]": true, "3.0 [SI::metre]": false} {
		t.Run(expr, func(t *testing.T) {
			sent := mustEvaluateQuantity(t, srv, resp.ModelHash, expr)
			val, err := protoconv.ProtoToValueIn(&pb.Value{Kind: &pb.Value_Quantity{Quantity: sent}}, idx, sem)
			if err != nil {
				t.Fatalf("ProtoToValueIn(%s over %s): %v", sent.GetUnit(), describeUnitTerm(sent.GetUnitTerm()), err)
			}
			factors := val.Quantity().Unit.Term.Factors
			if len(factors) != 1 || idx.Library(factors[0].Unit) != library {
				t.Fatalf("%s read back over %v, want one base unit, the library's: %t", describeUnitTerm(sent.GetUnitTerm()), factors, library)
			}
			back := protoconv.QuantityToProto(val.Quantity(), idx)
			if describeUnitTerm(back.GetUnitTerm()) != describeUnitTerm(sent.GetUnitTerm()) {
				t.Errorf("read back over %q, want %q", describeUnitTerm(back.GetUnitTerm()), describeUnitTerm(sent.GetUnitTerm()))
			}
		})
	}
}

// A library enumeration literal a calc is given by its reported id evaluates where the model
// declares an attribute of that literal's qualified name.
func TestCalcTakesALibraryLiteralBesideAModelAttributeOfItsName(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	hash := mustParsedModel(t, srv, "package VerificationCases { package VerdictKind { attribute pass = 1; } }\n"+
		"package Q { calc def same { in v; v } }\n")
	const literal = "VerificationCases::VerdictKind::pass"
	resp, err := srv.EvaluateCalc(context.Background(), &pb.EvaluateCalcRequest{
		ModelHash: hash,
		SymbolId:  "Q::same",
		Arguments: []*pb.Value{{Kind: &pb.Value_EnumLiteral{EnumLiteral: &pb.EnumLiteral{LiteralId: literal, EnumerationId: "VerificationCases::VerdictKind"}}}},
	})
	if err != nil {
		t.Fatalf("EvaluateCalc: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("EvaluateCalc reported %q", resp.Error)
	}
	if got := soleElement(t, "same", resp.Result).GetEnumLiteral().GetLiteralId(); got != literal {
		t.Errorf("same(%s) = %v, want the literal", literal, resp.Result)
	}
}

// The library's base unit and the model's unit of its qualified name are two base units to the
// service: it reports them under different ids and refuses to add a quantity over one to the other.
func TestLibraryUnitAndModelUnitOfItsNameAreTwoBaseUnits(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	hash := mustParsedModel(t, srv, "package SI { private import ISQ::*; attribute <m> metre : LengthUnit; }\n"+
		"package P { attribute d = 2.0 [USCustomaryUnits::ft]; attribute e = 3.0 [SI::metre]; }\n")
	library := mustEvaluateQuantity(t, srv, hash, "P::d").GetUnitTerm().GetFactors()
	model := mustEvaluateQuantity(t, srv, hash, "P::e").GetUnitTerm().GetFactors()
	if len(library) != 1 || len(model) != 1 || model[0].GetUnitId() != "SI::metre" || library[0].GetUnitId() == model[0].GetUnitId() {
		t.Fatalf("base units = %v and %v, want the model's SI::metre and another id for the library's", library, model)
	}
	resp, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: "P::d + P::e"})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !strings.Contains(resp.Error, "incommensurable units") {
		t.Errorf("P::d + P::e = %v, %q; want incommensurable units", resp.Result, resp.Error)
	}
}
