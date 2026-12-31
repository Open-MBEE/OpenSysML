package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A return parameter keeps the prefix keywords written on it, as the same feature written with
// `out` does; its direction is `out` whichever was written.
func TestReturnParameterKeepsItsPrefix(t *testing.T) {
	declared := func(t *testing.T, member string) *ast.Usage {
		t.Helper()
		p := New(source.New("m.sysml", []byte("calc def C { "+member+" }")))
		root := p.ParseFile()
		if len(p.Diagnostics) > 0 {
			t.Fatalf("%s: %v", member, p.Diagnostics)
		}
		def := root.Members[0]
		if m, ok := def.(*ast.Membership); ok {
			def = m.Member
		}
		for _, node := range ast.DeclMembers(def) {
			if m, ok := node.(*ast.Membership); ok {
				node = m.Member
			}
			if u, ok := node.(*ast.Usage); ok {
				return u
			}
		}
		t.Fatalf("%s: no usage", member)
		return nil
	}
	type prefix struct {
		variation, individual, constant, reference, abstract, derived bool
		portion                                                       ast.PortionKind
	}
	of := func(u *ast.Usage) prefix {
		return prefix{u.IsVariation, u.IsIndividual, u.IsConstant, u.IsReference, u.IsAbstract, u.IsDerived, u.Portion}
	}
	for _, words := range []string{"", "individual ", "snapshot ", "timeslice ", "variation ", "constant ", "ref ", "abstract ", "derived "} {
		returned, output := declared(t, "return "+words+"r : T;"), declared(t, "out "+words+"r : T;")
		if of(returned) != of(output) || (words != "" && of(returned) == prefix{}) {
			t.Errorf("return %sr: prefix %+v, `out` has %+v", words, of(returned), of(output))
		}
		if !returned.IsResult || returned.Direction != ast.DirOut || returned.ReturnDirection != ast.DirNone {
			t.Errorf("return %sr: result %v, direction %v, written %v", words, returned.IsResult, returned.Direction, returned.ReturnDirection)
		}
		if returned.IsIndividual && returned.IndividualKeyword.Len != len("individual") {
			t.Errorf("return %sr: keyword span %v", words, returned.IndividualKeyword)
		}
	}
	for written, want := range map[string]ast.Visibility{
		"": ast.VisibilityDefault, "public ": ast.VisibilityPublic, "protected ": ast.VisibilityProtected, "private ": ast.VisibilityPrivate,
	} {
		p := New(source.New("m.kerml", []byte("function F { "+written+"return r; }")))
		root := p.ParseFile()
		if len(p.Diagnostics) > 0 {
			t.Fatalf("%sreturn r: %v", written, p.Diagnostics)
		}
		def := root.Members[0]
		if m, ok := def.(*ast.Membership); ok {
			def = m.Member
		}
		got, node := ast.VisibilityDefault, ast.DeclMembers(def)[0]
		if m, ok := node.(*ast.Membership); ok {
			got, node = m.Visibility, m.Member
		}
		if u, ok := node.(*ast.Usage); !ok || !u.IsResult || got != want {
			t.Errorf("%sreturn r: %T with visibility %v, want a result with %v", written, node, got, want)
		}
	}
	for written, want := range map[string]ast.FeatureDirection{"in": ast.DirIn, "out": ast.DirOut, "inout": ast.DirInOut} {
		if u := declared(t, "return "+written+" r;"); u.ReturnDirection != want || u.Direction != ast.DirOut {
			t.Errorf("return %s r: written %v, direction %v", written, u.ReturnDirection, u.Direction)
		}
	}
}

// `return` owns a usage element, so the usage prefix stands before the kind keyword and nowhere
// after it (SysML v2 8.2.2.19 ReturnParameterMember, 8.2.2.6 RefPrefix; KerML 8.2.5.7.1).
func TestReturnParameterPrefixPrecedesItsKind(t *testing.T) {
	parse := func(name, text string) (*ast.Usage, int) {
		p := New(source.New(name, []byte(text)))
		root := p.ParseFile()
		var found *ast.Usage
		ast.Inspect(root, func(n ast.Node) bool {
			if u, ok := n.(*ast.Usage); ok && u.IsResult && found == nil {
				found = u
			}
			return true
		})
		return found, len(p.Diagnostics)
	}
	for _, tc := range []struct {
		member string
		check  func(*ast.Usage) bool
	}{
		{"return ref attribute s : T;", func(u *ast.Usage) bool { return u.IsReference && u.Kind == ast.UsageAttribute }},
		{"return out attribute s : T;", func(u *ast.Usage) bool { return u.ReturnDirection == ast.DirOut }},
		{"return in item s : T;", func(u *ast.Usage) bool { return u.ReturnDirection == ast.DirIn && u.Kind == ast.UsageItem }},
		{"return event occurrence c : T;", func(u *ast.Usage) bool { return u.IsEvent && u.Kind == ast.UsageOccurrence }},
		{"return out derived abstract constant ref item s : T;", func(u *ast.Usage) bool {
			return u.IsDerived && u.IsAbstract && u.IsConstant && u.IsReference && u.ReturnDirection == ast.DirOut
		}},
		{"return attribute s : T;", func(u *ast.Usage) bool { return u.ReturnDirection == ast.DirNone }},
	} {
		u, diags := parse("m.sysml", "calc def C { "+tc.member+" }")
		if diags != 0 || u == nil || u.Direction != ast.DirOut || !tc.check(u) {
			t.Errorf("%s: %d diagnostics, usage %+v", tc.member, diags, u)
		}
	}
	for _, member := range []string{"return abstract feature x;", "return in feature x;", "return composite feature x;"} {
		if u, diags := parse("m.kerml", "function F { "+member+" }"); diags != 0 || u == nil || u.Direction != ast.DirOut {
			t.Errorf("%s: %d diagnostics, usage %+v", member, diags, u)
		}
	}
	for _, member := range []string{
		"return attribute out s;", "return attribute in s;", "return item ref s;", "return attribute abstract s;",
		"return private s;",
	} {
		if _, diags := parse("m.sysml", "calc def C { "+member+" }"); diags == 0 {
			t.Errorf("%s: parsed without a diagnostic", member)
		}
	}
	for _, member := range []string{"return feature in x;", "return private feature x;"} {
		if _, diags := parse("m.kerml", "function F { "+member+" }"); diags == 0 {
			t.Errorf("%s: parsed without a diagnostic", member)
		}
	}
}

// What follows `return` is a UsageElement and nothing wider: one kind keyword with the occurrence prefix
// before it, and no member of a requirement (SysML v2 8.2.2.19, 8.2.2.9 OccurrenceUsagePrefix, 8.2.2.21).
func TestReturnParameterIsAUsageElement(t *testing.T) {
	parse := func(member string) (*ast.Usage, []Diagnostic) {
		p := New(source.New("m.sysml", []byte("calc def C { in a : T; "+member+" }")))
		root := p.ParseFile()
		var found *ast.Usage
		ast.Inspect(root, func(n ast.Node) bool {
			if u, ok := n.(*ast.Usage); ok && u.IsResult && found == nil {
				found = u
			}
			return true
		})
		return found, p.Diagnostics
	}
	for member, want := range map[string]string{
		"return part individual x;":    "write 'individual' before 'part'",
		"return item snapshot x;":      "write 'snapshot' before 'item'",
		"return part timeslice x;":     "write 'timeslice' before 'part'",
		"return item event x;":         "write 'event' before 'item'",
		"return item part x;":          "'part' cannot follow 'item'",
		"return assume constraint k;":  "'assume' declares a constraint of a requirement",
		"return require constraint k;": "'require' declares a constraint of a requirement",
		"return out;":                  "expected the result's name, specialization or multiplicity",
		"return derived abstract;":     "expected the result's name, specialization or multiplicity",
	} {
		_, diags := parse(member)
		if len(diags) != 1 || !strings.Contains(diags[0].Message, want) {
			t.Errorf("%s: got %v, want one diagnostic saying %q", member, diags, want)
		}
	}
	for _, tc := range []struct {
		member string
		check  func(*ast.Usage) bool
	}{
		{"return individual part x;", func(u *ast.Usage) bool { return u.IsIndividual && u.Kind == ast.UsagePart }},
		{"return snapshot item x;", func(u *ast.Usage) bool { return u.Portion == ast.PortionSnapshot && u.Kind == ast.UsageItem }},
		{"return ref;", func(u *ast.Usage) bool { return u.IsReference }},
		{"return out attribute;", func(u *ast.Usage) bool { return u.ReturnDirection == ast.DirOut }},
		{"return use case u;", func(u *ast.Usage) bool { return u.Kind == ast.UsageUseCase }},
		// A word SysML does not reserve names the result.
		{"return classifier default 5;", func(u *ast.Usage) bool { return u.Ident.Name == "classifier" && u.Value != nil }},
		{"return classifier defined by T;", func(u *ast.Usage) bool { return u.Ident.Name == "classifier" }},
		{"return classifier subsets a;", func(u *ast.Usage) bool { return u.Ident.Name == "classifier" }},
		{"return classifier references a;", func(u *ast.Usage) bool { return u.Ident.Name == "classifier" }},
		{"return metaclass default 5;", func(u *ast.Usage) bool { return u.Ident.Name == "metaclass" }},
		{"return classifier : T;", func(u *ast.Usage) bool { return u.Ident.Name == "classifier" }},
	} {
		u, diags := parse(tc.member)
		if len(diags) != 0 || u == nil || u.Direction != ast.DirOut || !tc.check(u) {
			t.Errorf("%s: diagnostics %v, usage %+v", tc.member, diags, u)
		}
	}
}

// A returned calculation nests as deep as any other member and no deeper.
func TestReturnedCalculationNestingIsBounded(t *testing.T) {
	for _, open := range []string{"return calc r { ", "return ref calc r { ", "return #M calc r { "} {
		depth := MaxNestingDepth + 100
		text := "calc def C { " + strings.Repeat(open, depth) + strings.Repeat("}", depth) + " }"
		p := New(source.New("m.sysml", []byte(text)))
		p.ParseFile()
		bounded := false
		for _, d := range p.Diagnostics {
			bounded = bounded || d.Code == CodeNestingTooDeep
		}
		if !bounded {
			t.Errorf("%q nested %d deep: no %s among %d diagnostics", open, depth, CodeNestingTooDeep, len(p.Diagnostics))
		}
	}
}
