package parser

import (
	"strings"
	"testing"
)

// A reserved word names an element only as an unrestricted name (KerML 8.2.2.3), so an unquoted one
// is refused as a typing or specialization target, whether or not an element of that name is in scope.
func TestRelationshipClauseTargetRefusesAReservedWord(t *testing.T) {
	for _, tt := range []struct{ name, file, decl, word string }{
		{"usage_typing", "m.sysml", "item p : part;", "part"},
		{"usage_keyword_typing", "m.sysml", "item p defined by part;", "part"},
		{"usage_typing_list", "m.sysml", "item p : Fuel, part;", "part"},
		{"usage_qualified_typing", "m.sysml", "item p : Repro::part;", "part"},
		{"usage_typing_qualifier", "m.sysml", "item p : part::Fuel;", "part"},
		{"usage_conjugated_typing", "m.sysml", "port p : ~port;", "port"},
		{"usage_subsetting", "m.sysml", "item p :> item;", "item"},
		{"usage_keyword_subsetting", "m.sysml", "item p subsets item;", "item"},
		{"usage_redefinition", "m.sysml", "item p :>> part;", "part"},
		{"usage_reference_subsetting", "m.sysml", "item p ::> part;", "part"},
		{"usage_chain", "m.sysml", "item p :> a.part;", "part"},
		{"usage_global_typing", "m.sysml", "item p : $::Repro::part;", "part"},
		{"usage_typing_after_a_foreign_word", "m.sysml", "item p : class::part;", "part"},
		{"definition_specialization", "m.sysml", "item def D :> part;", "part"},
		{"definition_keyword_specialization", "m.sysml", "item def D specializes part;", "part"},
		{"kerml_feature_typing", "m.kerml", "feature p : class;", "class"},
		{"kerml_classifier_specialization", "m.kerml", "class D :> struct;", "struct"},
		{"kerml_typing_after_a_foreign_word", "m.kerml", "feature p : part::class;", "class"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := "package Repro { " + tt.decl + " }"
			_, diags := parseFeatureFix(t, tt.file, src)
			want := "`" + tt.word + "` is a reserved word"
			if len(diags) != 1 || !strings.Contains(diags[0].Message, want) {
				t.Fatalf("diagnostics = %v, want only %q", diags, want)
			}
			if got := src[diags[0].Span.Offset:diags[0].Span.End()]; got != tt.word {
				t.Errorf("diagnostic spans %q, want %q", got, tt.word)
			}
		})
	}
}

// The same word quoted, and a word reserved only by the other language, are names like any other.
func TestRelationshipClauseTargetTakesAQuotedOrForeignReservedWord(t *testing.T) {
	for _, tt := range []struct{ file, decl string }{
		{"m.sysml", "item p : 'part';"},
		{"m.sysml", "item p : Repro::'part';"},
		{"m.sysml", "item p :> a.'part';"},
		{"m.sysml", "item def D :> 'part';"},
		{"m.sysml", "item p : class;"},
		{"m.sysml", "item p : $::Repro::'part';"},
		{"m.sysml", "item p : class::struct;"},
		{"m.kerml", "feature p : part;"},
	} {
		if _, diags := parseFeatureFix(t, tt.file, "package Repro { "+tt.decl+" }"); len(diags) != 0 {
			t.Errorf("%s: diagnostics = %v", tt.decl, diags)
		}
	}
}
