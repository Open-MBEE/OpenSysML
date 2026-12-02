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
		{"typing_list_first", "of p : Fuel, Cargo :>> payload", []ast.RelationshipKind{ast.RelTyping, ast.RelTyping, ast.RelRedefines}, "p"},
		{"typing_keyword_first", "of p defined by Fuel :>> payload", []ast.RelationshipKind{ast.RelTyping, ast.RelRedefines}, "p"},
		{"unnamed_typing_keyword", "of defined by Fuel :>> payload", []ast.RelationshipKind{ast.RelTyping, ast.RelRedefines}, ""},
		{"short_name_ordered", "of <pl> ordered : Fuel", []ast.RelationshipKind{ast.RelTyping}, ""},
		{"ordered_alone", "of ordered : Fuel", []ast.RelationshipKind{ast.RelTyping}, ""},
		{"named_ordered", "of p [1] ordered : Fuel", []ast.RelationshipKind{ast.RelTyping}, "p"},
		{"value_only", "of p = new Fuel()", nil, "p"},
		{"unnamed_value_only", "of = new Fuel()", nil, ""},
		{"default_value_only", "of p default new Fuel()", nil, "p"},
		{"typing_by_chain", "of p : a.o :>> payload", []ast.RelationshipKind{ast.RelTyping, ast.RelRedefines}, "p"},
		{"typing_keyword_by_chain", "of p [1] defined by a.o", []ast.RelationshipKind{ast.RelTyping}, "p"},
		{"typing_list_with_chain", "of : Fuel, a.o", []ast.RelationshipKind{ast.RelTyping, ast.RelTyping}, ""},
		{"cross_subsetting", "of p => a.o : Fuel", []ast.RelationshipKind{ast.RelCrosses, ast.RelTyping}, "p"},
		{"cross_subsetting_keyword", "of : Fuel crosses a.o", []ast.RelationshipKind{ast.RelTyping, ast.RelCrosses}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package Repro { item def Fuel; item def Cargo; part def P { action a { out o : Fuel; } action b { in i : Fuel; } " +
				"flow f " + tt.decl + " from a.o to b.i; } }"
			root, diags := parseFeatureFix(t, tt.name+".sysml", src)
			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			pkg := root.Members[0].(*ast.Membership).Member.(*ast.Package)
			def := pkg.Members[2].(*ast.Membership).Member.(*ast.Definition)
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
			if strings.HasSuffix(tt.name, "by_chain") {
				if _, chain := decl.Relationships[0].Target.(*ast.FeatureChainExpr); !chain {
					t.Errorf("typing target = %T, want a feature chain", decl.Relationships[0].Target)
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
			if decl.IsOrdered != strings.Contains(tt.decl, "ordered") {
				t.Errorf("payload ordered = %t, want %t", decl.IsOrdered, !decl.IsOrdered)
			}
			if wantShort := strings.Contains(tt.decl, "<pl>"); (decl.Ident.ShortName == "pl") != wantShort {
				t.Errorf("payload short name = %q", decl.Ident.ShortName)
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

// A payload declaration that the grammar does not admit is reported at the payload, not at the ends.
func TestFlowPayloadRejection(t *testing.T) {
	for _, tt := range []struct{ name, decl, want string }{
		{"multiplicity_with_value_only", "of p [1] = a", "a payload states a multiplicity"},
		{"flag_with_value_only", "of <s> ordered default a", "a payload states a multiplicity"},
		{"short_name_alone", "of <s>", "expected what the payload is"},
		{"reserved_from_as_typing", "of p : from", "before `from`"},
		{"reserved_from_in_a_typing_list", "of p : Fuel, from", "before `from`"},
		{"reserved_to_as_typing", "of p : to", "before `to`"},
		{"reserved_to_as_redefinition", "of p :>> to", "before `to`"},
		{"reserved_word_as_typing", "of p : part", "`part` is a reserved word"},
		{"reserved_word_as_keyword_typing", "of p defined by part", "`part` is a reserved word"},
		{"reserved_word_as_subsetting", "of p :> item", "`item` is a reserved word"},
		{"reserved_word_as_redefinition", "of :>> part", "`part` is a reserved word"},
		{"reserved_word_in_a_typing_list", "of p : Fuel, part", "`part` is a reserved word"},
		{"reserved_word_in_a_qualified_typing", "of p : Repro::part", "`part` is a reserved word"},
		{"reserved_word_in_a_chain", "of p :> a.part", "`part` is a reserved word"},
		{"featuring_after_keyword_typing", "of p defined by Fuel featured by P", "after declaration"},
		{"featuring_after_typing", "of p : Fuel featured by P", "after declaration"},
		{"chaining_after_subsetting", "of p :> payload chains a.o", "after declaration"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := "package Repro { item def Fuel; part def P { action a { out o : Fuel; } action b { in i : Fuel; } " +
				"flow f " + tt.decl + " from a.o to b.i; } }"
			_, diags := parseFeatureFix(t, tt.name+".sysml", src)
			if len(diags) == 0 || !strings.Contains(diags[0].Message, tt.want) {
				t.Fatalf("diagnostics = %v, want the first to say %q", diags, tt.want)
			}
		})
	}
}

// A payload clause whose target is missing leaves `from` to open the ends, so both stay in the tree.
func TestFlowPayloadMissingTargetKeepsTheEnds(t *testing.T) {
	for _, decl := range []string{"of p :", "of p :>>", "of p defined by", "of : Fuel :>", "of p : Fuel,", "of", "of [1]"} {
		t.Run(decl, func(t *testing.T) {
			src := "package Repro { item def Fuel; part def P { action a { out o : Fuel; } action b { in i : Fuel; } " +
				"flow f " + decl + " from a.o to b.i; } }"
			root, diags := parseFeatureFix(t, "missing_target.sysml", src)
			if len(diags) != 1 || !strings.Contains(diags[0].Message, "before `from`") {
				t.Fatalf("diagnostics = %v, want one naming the missing target", diags)
			}
			pkg := root.Members[0].(*ast.Membership).Member.(*ast.Package)
			def := pkg.Members[1].(*ast.Membership).Member.(*ast.Definition)
			var flow *ast.Usage
			for _, m := range def.Members {
				if u, ok := m.(*ast.Membership).Member.(*ast.Usage); ok && u.Kind == ast.UsageFlow {
					flow = u
				}
			}
			if flow == nil || flow.FlowEnds == nil || flow.FlowEnds.From == nil || flow.FlowEnds.To == nil {
				t.Fatal("flow ends were not parsed after the payload")
			}
		})
	}
}

// A payload's type may be spelled with a word that elsewhere opens a specialization or a value:
// where no target or value follows it, it names the type, and the payload only states that type.
func TestFlowPayloadTypeLedByAClauseKeyword(t *testing.T) {
	for _, word := range []string{"subsets", "redefines", "references", "crosses", "default"} {
		for _, typ := range []string{word, word + "::Fuel"} {
			for _, decl := range []string{
				"flow f of " + typ + " from a.o to b.i;",
				"flow f of [1] " + typ + " from a.o to b.i;",
				"flow f of " + typ + "[1] from a.o to b.i;",
				"message f of " + typ + " from a to b;",
				"message f of [1] " + typ + " from a to b;",
				"message f of " + typ + "[1] from a to b;",
			} {
				t.Run(decl, func(t *testing.T) {
					src := "package Repro { package '" + word + "' { item def Fuel; } part def P { action a { out o; } action b { in i; } " + decl + " } }"
					root, diags := parseFeatureFix(t, "keyword_led.sysml", src)
					if len(diags) != 0 {
						t.Fatalf("unexpected diagnostics: %v", diags)
					}
					pkg := root.Members[0].(*ast.Membership).Member.(*ast.Package)
					def := pkg.Members[1].(*ast.Membership).Member.(*ast.Definition)
					flow := def.Members[2].(*ast.Membership).Member.(*ast.Usage)
					if flow.FlowEnds == nil || flow.FlowEnds.Payload == nil || flow.FlowEnds.PayloadDecl != nil {
						t.Fatalf("flow ends = %+v, want a payload stating only its type", flow.FlowEnds)
					}
					if flow.FlowEnds.From == nil || flow.FlowEnds.To == nil {
						t.Error("flow ends were not parsed after the payload")
					}
					if wantMultiplicity := strings.Contains(decl, "[1]"); (flow.FlowEnds.PayloadMultiplicity != nil) != wantMultiplicity {
						t.Errorf("payload multiplicity present = %t, want %t", flow.FlowEnds.PayloadMultiplicity != nil, wantMultiplicity)
					}
				})
			}
		}
	}
}

// A braced value after `default` is the payload's value where the ends follow it, named or not;
// a flow's body after a type spelled `default` is not one.
func TestFlowPayloadBracedDefaultValue(t *testing.T) {
	for decl, declared := range map[string]bool{
		"flow f of p default {true} from a.o to b.i;": true,
		"flow f of default {true} from a.o to b.i;":   true,
		"flow f of default { }":                       false,
		"flow f of default;":                          false,
	} {
		t.Run(decl, func(t *testing.T) {
			src := "package Repro { item def 'default'; part def P { action a { out o; } action b { in i; } " + decl + " } }"
			root, diags := parseFeatureFix(t, "braced_default.sysml", src)
			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			pkg := root.Members[0].(*ast.Membership).Member.(*ast.Package)
			def := pkg.Members[1].(*ast.Membership).Member.(*ast.Definition)
			flow := def.Members[2].(*ast.Membership).Member.(*ast.Usage)
			if flow.FlowEnds == nil {
				t.Fatal("flow ends = nil, want a payload")
			}
			if decl := flow.FlowEnds.PayloadDecl; (decl != nil) != declared || declared && (decl.Value == nil || !decl.ValueIsDefault) {
				t.Errorf("payload declaration = %+v, want declared with a default value: %t", decl, declared)
			}
		})
	}
}

// A reserved word written as an unrestricted name is a payload's target like any other name.
func TestFlowPayloadTargetTakesAQuotedReservedWord(t *testing.T) {
	for _, decl := range []string{"of p : 'part'", "of p : Repro::'part'", "of p :> a.'part'"} {
		src := "package Repro { item def 'part'; part def P { action a { out o; } action b { in i; } " +
			"flow f " + decl + " from a.o to b.i; } }"
		if _, diags := parseFeatureFix(t, "quoted.sysml", src); len(diags) != 0 {
			t.Errorf("%s: diagnostics = %v", decl, diags)
		}
	}
}
