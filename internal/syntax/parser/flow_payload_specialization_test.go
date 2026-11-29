package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A flow's payload declaration states its specializations and its multiplicity in any order the
// grammar gives them, with or without a name (SysML.xtext Payload, PayloadFeatureSpecializationPart).
func TestFlowPayloadSpecialization(t *testing.T) {
	tests := []struct {
		name  string
		decl  string
		kinds []ast.RelationshipKind
		named string
	}{
		{"redefinition_typed", "of :>> payload : Fuel", []ast.RelationshipKind{ast.RelRedefines, ast.RelTyping}, ""},
		{"redefinition_keyword", "of redefines payload : Fuel", []ast.RelationshipKind{ast.RelRedefines, ast.RelTyping}, ""},
		{"redefinition_untyped", "of :>> payload", []ast.RelationshipKind{ast.RelRedefines}, ""},
		{"subsetting_typed", "of :> payload : Fuel", []ast.RelationshipKind{ast.RelSubsets, ast.RelTyping}, ""},
		{"named_redefinition", "of p :>> payload : Fuel", []ast.RelationshipKind{ast.RelRedefines, ast.RelTyping}, "p"},
		{"typed_only", "of p : Fuel", []ast.RelationshipKind{ast.RelTyping}, "p"},
		{"typing_then_redefinition", "of p : Fuel :>> payload", []ast.RelationshipKind{ast.RelTyping, ast.RelRedefines}, "p"},
		{"unnamed_typing_then_redefinition", "of : Fuel :>> payload", []ast.RelationshipKind{ast.RelTyping, ast.RelRedefines}, ""},
		{"short_name", "of <pl> p :>> payload : Fuel", []ast.RelationshipKind{ast.RelRedefines, ast.RelTyping}, "p"},
		{"short_name_typed", "of <pl> p : Fuel", []ast.RelationshipKind{ast.RelTyping}, "p"},
		{"multiplicity_first", "of [1] :>> payload", []ast.RelationshipKind{ast.RelRedefines}, ""},
		{"multiplicity_between", "of :>> payload [1] : Fuel", []ast.RelationshipKind{ast.RelRedefines, ast.RelTyping}, ""},
		{"multiplicity_last", "of :>> payload : Fuel [1]", []ast.RelationshipKind{ast.RelRedefines, ast.RelTyping}, ""},
		{"default_value", "of :>> payload default new Fuel()", []ast.RelationshipKind{ast.RelRedefines}, ""},
		{"initial_value", "of :>> payload := new Fuel()", []ast.RelationshipKind{ast.RelRedefines}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package Repro { item def Fuel; part def P { action a { out o : Fuel; } action b { in i : Fuel; } " +
				"flow f " + tt.decl + " from a.o to b.i; } }"
			root, diags := parseFeatureFix(t, tt.name+".sysml", src)
			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			pkg := root.Members[0].(*ast.Membership).Member.(*ast.Package)
			def := pkg.Members[1].(*ast.Membership).Member.(*ast.Definition)
			var flow *ast.Usage
			for _, m := range def.Members {
				if u, ok := m.(*ast.Membership).Member.(*ast.Usage); ok && u.Kind == ast.UsageFlow {
					flow = u
				}
			}
			if flow == nil || flow.FlowEnds == nil || flow.FlowEnds.PayloadDecl == nil {
				t.Fatalf("flow payload declaration = nil, want a declared payload")
			}
			decl := flow.FlowEnds.PayloadDecl
			if decl.Ident.Name != tt.named {
				t.Errorf("payload name = %q, want %q", decl.Ident.Name, tt.named)
			}
			if len(decl.Relationships) != len(tt.kinds) {
				t.Fatalf("payload relationships = %d, want %d", len(decl.Relationships), len(tt.kinds))
			}
			for i, want := range tt.kinds {
				if got := decl.Relationships[i].Kind; got != want {
					t.Errorf("relationship %d = %v, want %v", i, got, want)
				}
			}
			if wantMultiplicity := strings.Contains(tt.decl, "[1]"); (decl.Multiplicity != nil) != wantMultiplicity {
				t.Errorf("payload multiplicity present = %t, want %t", decl.Multiplicity != nil, wantMultiplicity)
			}
			if wantValue := strings.Contains(tt.decl, "new Fuel()"); (decl.Value != nil) != wantValue {
				t.Errorf("payload value present = %t, want %t", decl.Value != nil, wantValue)
			}
			if decl.ValueIsDefault != strings.Contains(tt.decl, "default") || decl.ValueIsInitial != strings.Contains(tt.decl, ":=") {
				t.Errorf("payload value operator: default %t, initial %t", decl.ValueIsDefault, decl.ValueIsInitial)
			}
			if flow.FlowEnds.From == nil || flow.FlowEnds.To == nil {
				t.Error("flow ends were not parsed after the payload")
			}
			// The flow refers to a payload by its declared name, so one declaring none has no reference.
			if named := flow.FlowEnds.Payload != nil; named != (tt.named != "") {
				t.Errorf("flow payload reference present = %t, want %t", named, tt.named != "")
			}
		})
	}
}
