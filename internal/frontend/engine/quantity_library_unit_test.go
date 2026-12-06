// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package engine

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

// A quantity the engine sends is read back beside a model package of the name of the library
// package its base units are declared in: a unit id names the element it was sent for.
func TestQuantityIsReadBackBesideAModelPackageOfTheUnitLibrarysName(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	content := "package SI { part def Mine; }\npackage P { attribute d = 2.0 [USCustomaryUnits::ft]; }\n"
	params, _ := json.Marshal(JParseSourcesRequest{Documents: []*JSourceDocument{{Name: "q.sysml", Content: &content}}})
	raw, err := e.Call(ctx, "ParseSources", params)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	var parsed JParseSourcesResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("ParseSources response: %v", err)
	}
	for _, expr := range []string{"2.0 [USCustomaryUnits::ft]", "2.0 [USCustomaryUnits::ft] / 4.0 [USCustomaryUnits::lb]"} {
		params, _ := json.Marshal(JEvaluateRequest{ModelHash: parsed.ModelHash, Expression: expr})
		raw, err := e.Call(ctx, "Evaluate", params)
		if err != nil {
			t.Fatalf("Evaluate(%s): %v", expr, err)
		}
		var evaluated JEvaluateResponse
		if err := json.Unmarshal(raw, &evaluated); err != nil || evaluated.Result == nil || evaluated.Result.Quantity == nil {
			t.Fatalf("Evaluate(%s) = %s, %v; want a quantity", expr, raw, err)
		}
		cached, ok := e.get(parsed.ModelHash)
		if !ok {
			t.Fatal("parsed model is not cached")
		}
		val, err := protoToQuantity(evaluated.Result.Quantity, cached.Index, cached.typedModel())
		if err != nil || val.Kind != runtime.ValQuantity {
			t.Errorf("%s read back = %v, %v; want the quantity sent", expr, val.Kind, err)
		}
	}
}

// A base unit id the engine reports is read back as the element it was reported for, where
// the model declares a unit of the library unit's qualified name: the model's as the model's
// and the library's as the library's.
func TestBaseUnitIDRoundTripsBesideAModelUnitOfTheLibraryUnitsName(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	content := "package SI { private import ISQ::*; attribute <m> metre : LengthUnit; }\n" +
		"package P { attribute d = 2.0 [USCustomaryUnits::ft]; attribute e = 3.0 [SI::metre]; }\n"
	params, _ := json.Marshal(JParseSourcesRequest{Documents: []*JSourceDocument{{Name: "q.sysml", Content: &content}}})
	raw, err := e.Call(ctx, "ParseSources", params)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	var parsed JParseSourcesResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("ParseSources response: %v", err)
	}
	cached, ok := e.get(parsed.ModelHash)
	if !ok {
		t.Fatal("parsed model is not cached")
	}
	for expr, library := range map[string]bool{"2.0 [USCustomaryUnits::ft]": true, "3.0 [SI::metre]": false} {
		params, _ := json.Marshal(JEvaluateRequest{ModelHash: parsed.ModelHash, Expression: expr})
		raw, err := e.Call(ctx, "Evaluate", params)
		if err != nil {
			t.Fatalf("Evaluate(%s): %v", expr, err)
		}
		var evaluated JEvaluateResponse
		if err := json.Unmarshal(raw, &evaluated); err != nil || evaluated.Result == nil || evaluated.Result.Quantity == nil {
			t.Fatalf("Evaluate(%s) = %s, %v; want a quantity", expr, raw, err)
		}
		val, err := protoToQuantity(evaluated.Result.Quantity, cached.Index, cached.typedModel())
		if err != nil || val.Kind != runtime.ValQuantity {
			t.Errorf("%s read back = %v, %v; want the quantity sent", expr, val.Kind, err)
			continue
		}
		factors := val.Quantity().Unit.Term.Factors
		if len(factors) != 1 || cached.Index.Library(factors[0].Unit) != library {
			t.Errorf("%s read back over %v, want one base unit, the library's: %t", expr, factors, library)
		}
	}
}

// A library enumeration literal is read back by its qualified name where the model declares
// an attribute of that name.
func TestLibraryLiteralIsReadBackBesideAModelAttributeOfItsName(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	content := "package VerificationCases { package VerdictKind { attribute pass = 1; } }\n"
	params, _ := json.Marshal(JParseSourcesRequest{Documents: []*JSourceDocument{{Name: "l.sysml", Content: &content}}})
	raw, err := e.Call(context.Background(), "ParseSources", params)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	var parsed JParseSourcesResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("ParseSources response: %v", err)
	}
	cached, ok := e.get(parsed.ModelHash)
	if !ok {
		t.Fatal("parsed model is not cached")
	}
	lit := &JEnumLiteral{LiteralId: "VerificationCases::VerdictKind::pass", EnumerationId: "VerificationCases::VerdictKind"}
	val, err := enumLiteralFromProto(nil, lit, cached.Index, cached.typedModel())
	if err != nil || !cached.Index.Library(val.EnumerationLiteral()) {
		t.Fatalf("read back = %v, %v; want the library's literal", val, err)
	}
}
