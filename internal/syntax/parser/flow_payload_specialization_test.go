package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A flow's payload is a PayloadFeature, whose declaration may state a subsetting,
// a redefinition or a reference subsetting, with or without a name and with or
// without a typing (SysML-textual-bnf FlowDeclaration, PayloadFeature).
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
			if flow.FlowEnds.From == nil || flow.FlowEnds.To == nil {
				t.Error("flow ends were not parsed after the payload")
			}
			// The reference names a payload by its declared name. One declaring none has
			// no reference: the feature it specializes is named by that relationship alone.
			if named := flow.FlowEnds.Payload != nil; named != (tt.named != "") {
				t.Errorf("flow payload reference present = %t, want %t", named, tt.named != "")
			}
		})
	}
}
