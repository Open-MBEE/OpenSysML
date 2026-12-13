package passes

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// filterOperandModel is two candidates behind a package whose filter states an operand.
func filterOperandModel(own, condition string) string {
	return `package Model { metadata def Safety; part p1 { @Safety; } part p2; }
package Own { ` + own + ` public import Model::*; filter ` + condition + `; }
package Use { private import Own::*; part u1 :> p1; part u2 :> p2; }
`
}

// analyzeSysMLFilterSource is analyzeFilterSource over SysML notation, whose declarations
// have the SysML metaclasses.
func analyzeSysMLFilterSource(t *testing.T, src string) []diag.Diagnostic {
	t.Helper()
	const name = "<t>.sysml"
	root := parser.New(source.New(name, []byte(src))).ParseFile()
	idx := newTestIndexFromDoc(name, root)
	idx.ExpandWildcardImports()
	return Analyze(name, root, nil, idx)
}

// filterOperandMessages is what the model's filter and the names behind it report, in order.
func filterOperandMessages(t *testing.T, own, condition string) []string {
	t.Helper()
	var got []string
	for _, d := range analyzeSysMLFilterSource(t, filterOperandModel(own, condition)) {
		switch {
		case d.Code == "unresolved":
			message, _, _ := strings.Cut(d.Message, " — ")
			got = append(got, message)
		case strings.HasPrefix(d.Code, "filter-"):
			got = append(got, d.Message)
		}
	}
	return got
}

var (
	noCandidate    = []string{"unresolved reference: p1", "unresolved reference: p2"}
	everyCandidate []string
)

// A package's own feature named `self` is that feature, not the candidate: the reference
// evaluates to its referent (KerML 8.4.4.9.8 rule 3), which no type classifies (7.4.9.2).
func TestFilterReadsASelfOperandByItsReferent(t *testing.T) {
	for _, tc := range []struct{ name, own, condition string }{
		{"an untagged part", "part self;", "self @ Model::Safety"},
		{"a tagged part", "part self { @Model::Safety; }", "self @ Model::Safety"},
		{"its metaclass", "part self;", "self @ SysML::PartUsage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := filterOperandMessages(t, tc.own, tc.condition); !slices.Equal(got, noCandidate) {
				t.Errorf("diagnostics %q, want %q", got, noCandidate)
			}
		})
	}
}

// A feature with no featuring type is model-level evaluable (KerML 8.3.4.8
// FeatureReferenceExpression::modelLevelEvaluable), so a package's own feature is a valid
// operand, and `@` over it is false for every candidate.
func TestFilterAcceptsAnOperandWithNoFeaturingType(t *testing.T) {
	for _, tc := range []struct{ name, own, condition string }{
		{"an untagged part", "part q;", "q @ Model::Safety"},
		{"a tagged part", "part q { @Model::Safety; }", "q @ Model::Safety"},
		{"its metaclass", "part q;", "q @ SysML::PartUsage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := filterOperandMessages(t, tc.own, tc.condition); !slices.Equal(got, noCandidate) {
				t.Errorf("diagnostics %q, want %q", got, noCandidate)
			}
		})
	}
}

// A feature a type features is not model-level evaluable, so the condition stays an error.
func TestFilterRefusesAnOperandFeaturedByAType(t *testing.T) {
	const src = `package Model { metadata def Safety; part p1 { @Safety; } }
part def Holder { part q; }
package Own { public import Model::*; filter Holder::q @ Model::Safety; }
`
	var got []string
	for _, d := range only(analyzeSysMLFilterSource(t, src), "filter-not-evaluable") {
		got = append(got, d.Message)
	}
	if want := []string{msgFilterNotEvaluable}; !slices.Equal(got, want) {
		t.Errorf("diagnostics %q, want %q", got, want)
	}
}

// `x @@ T` is `x.metadata @ T` (KerML 7.4.9.2), and the metadata of a named element is its own
// annotations and its metaclass (8.4.4.9.8 rule 4): one answer for every candidate.
func TestFilterMetaclassifiesTheNamedOperand(t *testing.T) {
	for _, tc := range []struct {
		name, own, condition string
		want                 []string
	}{
		{"an untagged part", "part q;", "q @@ Model::Safety", noCandidate},
		{"a tagged part", "part q { @Model::Safety; }", "q @@ Model::Safety", everyCandidate},
		{"its metaclass", "part q;", "q @@ SysML::PartUsage", everyCandidate},
		{"another metaclass", "part q;", "q @@ SysML::RequirementUsage", noCandidate},
		{"an untagged part named self", "part self;", "self @@ Model::Safety", noCandidate},
		{"a tagged part named self", "part self { @Model::Safety; }", "self @@ Model::Safety", everyCandidate},
		{"a qualified name", "part self { @Model::Safety; }", "Own::self @@ Model::Safety", everyCandidate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := filterOperandMessages(t, tc.own, tc.condition); !slices.Equal(got, tc.want) {
				t.Errorf("diagnostics %q, want %q", got, tc.want)
			}
		})
	}
}

// A feature with a model-level evaluable value is a valid operand whose value `@` classifies,
// which the filter does not compute: it says so and keeps every candidate.
func TestFilterReportsAnOperandWithAValue(t *testing.T) {
	want := []string{msgFilterNotEvaluated}
	if got := filterOperandMessages(t, "attribute q = 1;", "q @ Model::Safety"); !slices.Equal(got, want) {
		t.Errorf("diagnostics %q, want %q", got, want)
	}
}

// `self` is the candidate by its referent, however the name is written: the qualified name of
// Base::Anything::self, or of a feature restating it, is the operand the syntax leaves out.
func TestFilterTakesAQualifiedSelfForTheCandidate(t *testing.T) {
	for _, operand := range []string{"self", "Base::Anything::self", "Parts::Part::self"} {
		t.Run(operand, func(t *testing.T) {
			src := `package Model { metadata def Safety; part p1 { @Safety; } part p2; }
package Views { view v { expose Model::*; filter ` + operand + ` @ Model::Safety; } }
package Own { public import Model::*[` + operand + ` @@ Model::Safety]; }
package Use { private import Own::*; part u1 :> p1; part u2 :> p2; }
`
			var got []string
			for _, d := range analyzeSysMLFilterSource(t, src) {
				if d.Code == "unresolved" || strings.HasPrefix(d.Code, "filter-") {
					message, _, _ := strings.Cut(d.Message, " — ")
					got = append(got, message)
				}
			}
			want := []string{"unresolved reference: p2"}
			if operand == "self" {
				// A package gives the bare name no referent.
				want = []string{"unresolved reference: self", "unresolved reference: p2"}
			}
			if !slices.Equal(got, want) {
				t.Errorf("diagnostics %q, want %q", got, want)
			}
		})
	}
}

// A feature stating its featuring type (`featured by`) has a featuring type whatever
// namespace owns it, so it is no model-level evaluable operand (KerML 8.3.4.8).
func TestFilterRefusesAnOperandStatingItsFeaturingType(t *testing.T) {
	for _, condition := range []string{"q @ Tag", "q @@ Tag"} {
		t.Run(condition, func(t *testing.T) {
			src := `package Model { metaclass Tag; feature p1 { @Tag; } }
package Own { classifier T; feature q featured by T; public import Model::*; filter ` + condition + `; }
`
			var got []string
			for _, d := range filterDiags(t, src) {
				got = append(got, d.Message)
			}
			if want := []string{msgFilterNotEvaluable}; !slices.Equal(got, want) {
				t.Errorf("diagnostics %q, want %q", got, want)
			}
		})
	}
}
