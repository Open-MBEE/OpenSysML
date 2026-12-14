package passes

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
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
		// A metadata access is always model-level evaluable (KerML 8.3.4.8.15), whatever
		// features the element and whatever kind of element it is.
		{"a tagged part a type features", "part def Holder { part q { @Model::Safety; } }", "Holder::q @@ Model::Safety", everyCandidate},
		{"an untagged part a type features", "part def Holder { part q; }", "Holder::q @@ Model::Safety", noCandidate},
		{"a tagged definition", "part def D { @Model::Safety; }", "D @@ Model::Safety", everyCandidate},
		{"an untagged definition", "part def D;", "D @@ Model::Safety", noCandidate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := filterOperandMessages(t, tc.own, tc.condition); !slices.Equal(got, tc.want) {
				t.Errorf("diagnostics %q, want %q", got, tc.want)
			}
		})
	}
}

// `x @ T` holds a feature reference, whose referent is a feature: a definition has no value
// for `@` to classify, so the condition stays an error.
func TestFilterRefusesAnOperandThatIsNoFeature(t *testing.T) {
	want := []string{msgFilterNotEvaluable}
	if got := filterOperandMessages(t, "part def D;", "D @ Model::Safety"); !slices.Equal(got, want) {
		t.Errorf("diagnostics %q, want %q", got, want)
	}
}

// A feature with a model-level evaluable value evaluates to that value, which `@` classifies
// (KerML 8.4.4.9.8 rule 3): a literal is classified by the supertypes of its library type.
// A value the filter does not compute is said so and keeps every candidate.
func TestFilterClassifiesTheValueOfAnOperand(t *testing.T) {
	notEvaluated := []string{msgFilterNotEvaluated}
	for _, tc := range []struct {
		name, own, condition string
		want                 []string
	}{
		{"an integer against metadata", "attribute q = 1;", "q @ Model::Safety", noCandidate},
		{"an integer against its type", "attribute q = 1;", "q @ ScalarValues::Integer", everyCandidate},
		{"an integer against a supertype", "attribute q = 1;", "q @ ScalarValues::Real", everyCandidate},
		{"a scalar type that is no supertype", "attribute q = 1;", "q @ ScalarValues::String", notEvaluated},
		{"a rational against its type", "attribute q = 1.5;", "q @ ScalarValues::Rational", everyCandidate},
		{"a rational against a supertype", "attribute q = 1.5;", "q @ ScalarValues::Real", everyCandidate},
		{"a rational against a subtype", "attribute q = 1.5;", "q @ ScalarValues::Integer", notEvaluated},
		{"a string against its type", `attribute q = "a";`, "q @ ScalarValues::String", everyCandidate},
		{"a folded constant", "attribute q = 1 + 1;", "q @ Model::Safety", noCandidate},
		{"no value", "attribute q = null;", "q @ Model::Safety", noCandidate},
		{"a type that classifies by magnitude", "attribute q = 1;", "q @ ScalarValues::Natural", notEvaluated},
		{"a value read from another feature", "attribute r = 1; attribute q = r;", "q @ Model::Safety", notEvaluated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := filterOperandMessages(t, tc.own, tc.condition); !slices.Equal(got, tc.want) {
				t.Errorf("diagnostics %q, want %q", got, tc.want)
			}
		})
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
	const src = `package Model { metaclass Tag; feature p1 { @Tag; } }
package Own { classifier T; feature q featured by T; public import Model::*; filter q @ Tag; }
`
	var got []string
	for _, d := range filterDiags(t, src) {
		got = append(got, d.Message)
	}
	if want := []string{msgFilterNotEvaluable}; !slices.Equal(got, want) {
		t.Errorf("diagnostics %q, want %q", got, want)
	}
}

// A metadata feature whose value reads the feature again has no value to classify: the
// condition is refused, and compiling it ends.
func TestFilterRefusesAnOperandWhoseValueReadsItself(t *testing.T) {
	for _, tc := range []struct{ name, features, condition string }{
		{"itself", "attribute q = q @ C;", "C::q @ Model::Safety"},
		{"through another", "attribute a = b @ C; attribute b = a @ C;", "C::a @ Model::Safety"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := filterOperandMessages(t, "metadata def C { "+tc.features+" }", tc.condition)
			if want := []string{msgFilterNotEvaluable}; !slices.Equal(got, want) {
				t.Errorf("diagnostics %q, want %q", got, want)
			}
		})
	}
}

// `q @@ C` reads the metadata of q and not its value, so a value that tests its own feature
// that way is no cycle: the condition stays an evaluable one the filter does not compute.
func TestFilterReadsTheMetadataOfTheFeatureAValueBelongsTo(t *testing.T) {
	got := filterOperandMessages(t, "metadata def C { attribute q = q @@ C; }", "C::q @ Model::Safety")
	if slices.Contains(got, msgFilterNotEvaluable) {
		t.Errorf("diagnostics %q, want no %q", got, msgFilterNotEvaluable)
	}
}

// A value classified through more features than a condition may nest is refused at a
// bounded call depth, however long the chain of declarations.
func TestFilterRefusesAnOperandClassifiedThroughTooManyFeatures(t *testing.T) {
	const links = 4 * semantics.MaxFilterDepth
	var features strings.Builder
	for i := range links {
		fmt.Fprintf(&features, "attribute f%d = f%d @ C; ", i, i+1)
	}
	fmt.Fprintf(&features, "attribute f%d = 1;", links)
	got := filterOperandMessages(t, "metadata def C { "+features.String()+" }", "C::f0 @ Model::Safety")
	if want := []string{msgFilterNotEvaluable}; !slices.Equal(got, want) {
		t.Errorf("diagnostics %q, want %q", got, want)
	}
}

// A value reached again keeps the depth it was followed to: one within the bound through a
// short path is still refused through a path that carries it past the bound.
func TestFilterBoundsASharedOperandValueOnEveryPath(t *testing.T) {
	const links = semantics.MaxFilterDepth - 2
	var features strings.Builder
	features.WriteString("attribute f0 = (s @ C) and (g1 @ C); attribute s = t @ C; attribute t = 1; ")
	for i := 1; i < links; i++ {
		fmt.Fprintf(&features, "attribute g%d = g%d @ C; ", i, i+1)
	}
	fmt.Fprintf(&features, "attribute g%d = s @ C;", links)
	got := filterOperandMessages(t, "metadata def C { "+features.String()+" }", "C::f0 @ Model::Safety")
	if want := []string{msgFilterNotEvaluable}; !slices.Equal(got, want) {
		t.Errorf("diagnostics %q, want %q", got, want)
	}
}

// The value of a feature is compiled once, however many classifications name the feature: a
// chain whose every feature classifies the next one twice compiles in time linear in its length.
// Each feature declares its type, so the type checker reads none of it from a value.
func TestFilterCompilesASharedOperandValueOnce(t *testing.T) {
	const links = 60
	var features strings.Builder
	for i := range links {
		fmt.Fprintf(&features, "attribute f%d : ScalarValues::Boolean = (f%d @ C) and (f%d @ C); ", i, i+1, i+1)
	}
	fmt.Fprintf(&features, "attribute f%d : ScalarValues::Integer = 1;", links)
	got := filterOperandMessages(t, "metadata def C { "+features.String()+" }", "C::f0 @ Model::Safety")
	if slices.Contains(got, msgFilterNotEvaluable) {
		t.Errorf("diagnostics %q, want no %q", got, msgFilterNotEvaluable)
	}
}
