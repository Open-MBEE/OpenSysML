package parser

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// leadingMultiplicityCase is a nameless declaration that is its MultiplicityPart alone.
type leadingMultiplicityCase struct {
	member             string
	ordered, nonunique bool
}

// parseLeadingMultiplicity parses member under each owner and returns the nameless usages read.
func parseLeadingMultiplicity(t *testing.T, tt leadingMultiplicityCase) []*ast.Usage {
	t.Helper()
	var usages []*ast.Usage
	for _, owner := range extendedUsageOwners {
		p := New(source.New("leading_multiplicity.sysml", []byte(fmt.Sprintf(owner.format, tt.member))))
		root := p.ParseFile()
		if len(p.Diagnostics) > 0 {
			t.Errorf("%s: unexpected diagnostics for %q: %v", owner.name, tt.member, p.Diagnostics)
			continue
		}
		u := lastUsage(root.Members)
		if u == nil || u.Ident.Name != "" {
			t.Errorf("%s: %q was not read as a nameless usage: %+v", owner.name, tt.member, u)
			continue
		}
		if u.IsOrdered != tt.ordered || u.IsNonunique != tt.nonunique {
			t.Errorf("%s: %q ordered=%v nonunique=%v", owner.name, tt.member, u.IsOrdered, u.IsNonunique)
		}
		usages = append(usages, u)
	}
	return usages
}

// expectLeadingMultiplicityRefused parses member under each owner and expects a diagnostic.
func expectLeadingMultiplicityRefused(t *testing.T, member string) {
	t.Helper()
	for _, owner := range extendedUsageOwners {
		p := New(source.New("leading_multiplicity.sysml", []byte(fmt.Sprintf(owner.format, member))))
		p.ParseFile()
		if len(p.Diagnostics) == 0 {
			t.Errorf("%s: expected diagnostics for %q, got none", owner.name, member)
		}
	}
}

// UsagePrefix ends in UsageExtensionKeyword* (SysML.xtext), so the MultiplicityPart that
// is the whole declaration may follow user keywords written after a modifier.
func TestLeadingMultiplicityPartAfterModifierAndUserKeyword(t *testing.T) {
	tests := []leadingMultiplicityCase{
		{member: "abstract #M ordered;", ordered: true},
		{member: "abstract #M nonunique;", nonunique: true},
		{member: "abstract #M ordered nonunique;", ordered: true, nonunique: true},
		{member: "private abstract #M ordered;", ordered: true},
	}
	for _, tt := range tests {
		t.Run(tt.member, func(t *testing.T) {
			for _, u := range parseLeadingMultiplicity(t, tt) {
				if !u.IsAbstract || len(u.Prefixes) != 1 {
					t.Errorf("%q abstract=%v prefixes=%d", tt.member, u.IsAbstract, len(u.Prefixes))
				}
			}
		})
	}
}

func TestNegativeNameAfterModifierUserKeywordMultiplicityPart(t *testing.T) {
	expectLeadingMultiplicityRefused(t, "abstract #M ordered n;")
}

// A visibility may precede a declaration that is its MultiplicityPart alone (SysML.xtext
// MemberPrefix, FeatureSpecializationPart).
func TestLeadingMultiplicityPartAfterVisibility(t *testing.T) {
	tests := []leadingMultiplicityCase{
		{member: "private ordered;", ordered: true},
		{member: "private nonunique;", nonunique: true},
		{member: "private ordered nonunique;", ordered: true, nonunique: true},
		{member: "protected ordered;", ordered: true},
		{member: "private ordered : T;", ordered: true},
		{member: "private [2] ordered : T;", ordered: true},
	}
	for _, tt := range tests {
		t.Run(tt.member, func(t *testing.T) {
			parseLeadingMultiplicity(t, tt)
		})
	}
}

func TestNegativeNameAfterVisibilityMultiplicityPart(t *testing.T) {
	expectLeadingMultiplicityRefused(t, "private ordered n;")
}

// An EnumeratedValue is an EnumerationUsage whose declaration is optional (SysML.xtext), so
// one that is its MultiplicityPart alone is an enumerated value, not an attribute.
func TestLeadingMultiplicityPartEnumeratedValue(t *testing.T) {
	tests := []leadingMultiplicityCase{
		{member: "ordered;", ordered: true},
		{member: "nonunique;", nonunique: true},
		{member: "ordered nonunique;", ordered: true, nonunique: true},
		{member: "private ordered;", ordered: true},
		{member: "#M ordered;", ordered: true},
		{member: "enum ordered;", ordered: true},
	}
	for _, tt := range tests {
		t.Run(tt.member, func(t *testing.T) {
			p := New(source.New("enumerated_value.sysml", []byte("metadata def M; enum def E { a; "+tt.member+" }")))
			root := p.ParseFile()
			if len(p.Diagnostics) > 0 {
				t.Fatalf("unexpected diagnostics for %q: %v", tt.member, p.Diagnostics)
			}
			u := lastUsage(root.Members)
			if u == nil || u.Ident.Name != "" || u.Kind != ast.UsageEnumeration {
				t.Fatalf("%q was not read as a nameless enumerated value: %+v", tt.member, u)
			}
			if u.IsOrdered != tt.ordered || u.IsNonunique != tt.nonunique {
				t.Errorf("%q ordered=%v nonunique=%v", tt.member, u.IsOrdered, u.IsNonunique)
			}
		})
	}
}

func TestNegativeNameAfterEnumeratedValueMultiplicityPart(t *testing.T) {
	p := New(source.New("enumerated_value.sysml", []byte("enum def E { ordered n; }")))
	p.ParseFile()
	if len(p.Diagnostics) == 0 {
		t.Error("expected diagnostics for `ordered n;` in an enumeration body, got none")
	}
}

// User keywords may precede an action node (SysML.xtext ActionNode, `ActionNodePrefix`) and a
// package (`Package`: `PrefixMetadataMember* PackageDeclaration`) written in a body.
func TestUserKeywordBeforeBodyMemberReadNext(t *testing.T) {
	tests := []struct{ body, member string }{
		{"action def A { attribute v : T; %s }", "#M send x;"},
		{"action def A { attribute v : T; %s }", "#M assign v := 1;"},
		{"action def A { attribute v : T; %s }", "#M terminate;"},
		{"action def A { attribute v : T; %s }", "#M if true { }"},
		{"action def A { attribute v : T; %s }", "#M while true { }"},
		{"action def A { attribute v : T; %s }", "#M for i in (1, 2) { }"},
		{"action def A { attribute v : T; %s }", "#M loop { }"},
		{"part def D { %s }", "#M package Q { }"},
	}
	for _, tt := range tests {
		t.Run(tt.member, func(t *testing.T) {
			text := "metadata def M; attribute def T; part x; " + fmt.Sprintf(tt.body, tt.member)
			p := New(source.New("user_keyword_member.sysml", []byte(text)))
			p.ParseFile()
			if len(p.Diagnostics) > 0 {
				t.Errorf("unexpected diagnostics for %q: %v", tt.member, p.Diagnostics)
			}
		})
	}
}

// `ordered` and `nonunique` are reserved words, so after a kind keyword they are the usage's
// MultiplicityPart and never its name (SysML.xtext FeatureDeclaration, Name).
func TestLeadingMultiplicityPartIsNotAName(t *testing.T) {
	tests := []leadingMultiplicityCase{
		{member: "attribute ordered : T;", ordered: true},
		{member: "attribute nonunique : T;", nonunique: true},
		{member: "constraint ordered { }", ordered: true},
		{member: "action nonunique { }", nonunique: true},
	}
	for _, tt := range tests {
		t.Run(tt.member, func(t *testing.T) {
			parseLeadingMultiplicity(t, tt)
		})
	}
	// The quoted word is a name.
	p := New(source.New("quoted.sysml", []byte("attribute def T; attribute 'ordered' : T[*] ordered;")))
	root := p.ParseFile()
	if u := lastUsage(root.Members); len(p.Diagnostics) > 0 || u == nil || u.Ident.Name != "ordered" || !u.IsOrdered {
		t.Errorf("quoted name: usage %+v, diagnostics %v", u, p.Diagnostics)
	}
}

// Only FeatureSpecialization* follows the MultiplicityPart that opens a declaration (SysML.xtext
// FeatureSpecializationPart), whatever prefixes the usage carries.
func TestNegativeSecondMultiplicityPart(t *testing.T) {
	for _, member := range []string{
		"attribute ordered : T[*] ordered;",
		"ordered : T[*];",
		"ordered : T nonunique;",
		"nonunique : T[*] ordered;",
		"#M ordered : T[*] ordered;",
		"abstract #M ordered : T[*] ordered;",
		"abstract #M nonunique : T[2];",
		"private ordered : T[*] ordered;",
		"private abstract #M ordered : T[*] ordered;",
		"ref ordered : T[*];",
	} {
		expectLeadingMultiplicityRefused(t, member)
	}
}

// The user keywords written before a package in a body annotate that package (SysML.xtext
// Package: `PrefixMetadataMember* PackageDeclaration`).
func TestUserKeywordBeforeNestedPackageIsKept(t *testing.T) {
	p := New(source.New("nested_package.sysml", []byte("metadata def M; part def D { package Q { } #M package R { } }")))
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
	}
	var kept []string
	ast.Inspect(root, func(n ast.Node) bool {
		if pkg, ok := n.(*ast.Package); ok && len(pkg.Prefixes) == 1 {
			kept = append(kept, pkg.Ident.Name)
		}
		return true
	})
	if len(kept) != 1 || kept[0] != "R" {
		t.Errorf("packages keeping their user keyword: %v, want [R]", kept)
	}
}

// The user keywords written before an action node annotate that node (SysML.xtext ActionNode:
// `ActionNodePrefix` begins with `OccurrenceUsagePrefix`, which ends in UsageExtensionKeyword*).
func TestUserKeywordBeforeActionNodeIsKept(t *testing.T) {
	for _, member := range []string{
		"#M send x;", "#M assign v := 1;", "#M terminate;", "#M if true { }",
		"#M while true { }", "#M for i in (1, 2) { }", "#M loop { }",
	} {
		t.Run(member, func(t *testing.T) {
			text := "metadata def M; part x; action def A { attribute v = 0; " + member + " }"
			p := New(source.New("user_keyword_action_node.sysml", []byte(text)))
			root := p.ParseFile()
			if len(p.Diagnostics) > 0 {
				t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
			}
			var kept int
			ast.Inspect(root, func(n ast.Node) bool {
				var prefixes []*ast.PrefixMetadata
				switch node := n.(type) {
				case *ast.SendStatement:
					prefixes = node.Prefixes
				case *ast.AssignmentActionNode:
					prefixes = node.Prefixes
				case *ast.TerminateStatement:
					prefixes = node.Prefixes
				case *ast.IfActionNode:
					prefixes = node.Prefixes
				case *ast.WhileLoopActionNode:
					prefixes = node.Prefixes
				default:
					return true
				}
				if len(prefixes) == 1 && prefixes[0].Span().Offset == n.Span().Offset {
					kept++
				}
				return true
			})
			if kept != 1 {
				t.Errorf("action nodes keeping #M at their start: %d, want 1", kept)
			}
			if dump := ast.Dump(root); !strings.Contains(dump, "PrefixMetadata") {
				t.Errorf("the dump does not show the user keyword:\n%s", dump)
			}
		})
	}
}

// KerML reads the SysML action-node keywords as it did before them: `#M if : T;` in a class
// stays with the feature parser, which keeps the user keyword.
func TestUserKeywordBeforeKerMLFeatureNamedAsActionKeywordIsKept(t *testing.T) {
	for _, name := range []string{
		"fork", "join", "merge", "decide", "assign", "while", "loop", "for", "if", "send", "terminate",
	} {
		t.Run(name, func(t *testing.T) {
			p := New(source.New("kerml_feature.kerml",
				[]byte("metaclass M; classifier T; class C { #M "+name+" : T; }")))
			root := p.ParseFile()
			var kept int
			ast.Inspect(root, func(n ast.Node) bool {
				if u, ok := n.(*ast.Usage); ok && len(u.Prefixes) == 1 {
					kept++
				}
				return true
			})
			if kept != 1 {
				t.Errorf("features keeping #M: %d, want 1", kept)
			}
		})
	}
}

// An action node stands where ActionBodyItem does: in a part, requirement or state definition
// `#M send x;` and `#M fork f;` are refused with one report, the node skipped whole. The pilot
// (0.63.1) refuses each.
func TestUserKeywordBeforeActionNodeOutsideActionBodyIsRefused(t *testing.T) {
	for _, body := range []string{"part def D", "requirement def D", "state def D"} {
		for _, member := range []string{
			"#M fork f;", "#M join j;", "#M merge m;", "#M decide d;", "#M send x;", "#M assign v := 1;",
			"#M terminate;", "#M if true { }", "#M while true { }", "#M for i in (1, 2) { }", "#M loop { }",
		} {
			t.Run(body+" "+member, func(t *testing.T) {
				text := "metadata def M; part x; " + body + " { attribute v = 0; " + member + " }"
				p := New(source.New("user_keyword_action_node_misplaced.sysml", []byte(text)))
				p.ParseFile()
				if len(p.Diagnostics) != 1 || p.Diagnostics[0].Message != msgExpectedBodyMember {
					t.Errorf("diagnostics = %v, want one %q", p.Diagnostics, msgExpectedBodyMember)
				}
			})
		}
	}
}

// A constraint body is a calculation body, which carries action nodes (SysML.xtext
// CalculationBodyItem): a prefixed node is read there as the bare one is, keyword kept.
func TestUserKeywordBeforeActionNodeInConstraintBodyIsKept(t *testing.T) {
	for _, body := range []string{"constraint def K { %s }", "constraint def K { in p; %s }"} {
		for _, member := range []string{
			"#M fork f;", "#M join j;", "#M merge m;", "#M decide d;", "#M send x;", "#M assign v := 1;",
			"#M terminate;", "#M if true { }", "#M while true { }", "#M for i in (1, 2) { }", "#M loop { }",
		} {
			t.Run(strings.Replace(body, "%s", member, 1), func(t *testing.T) {
				text := "metadata def M; part x; attribute v = 0; " + strings.Replace(body, "%s", member, 1)
				p := New(source.New("user_keyword_action_node_constraint.sysml", []byte(text)))
				root := p.ParseFile()
				if len(p.Diagnostics) != 0 {
					t.Fatalf("diagnostics = %v, want none", p.Diagnostics)
				}
				kept := 0
				ast.Inspect(root, func(n ast.Node) bool {
					kept += len(ast.ActionNodePrefixes(n))
					return true
				})
				if kept != 1 {
					t.Errorf("action nodes keep %d user keywords, want 1", kept)
				}
			})
		}
	}
}

func TestUserKeywordNestedPackageMembershipHasItsSpan(t *testing.T) {
	text := "metadata def M; part def D { #M package R { } }"
	p := New(source.New("nested_package_span.sysml", []byte(text)))
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
	}
	var found bool
	ast.Inspect(root, func(n ast.Node) bool {
		m, ok := n.(*ast.Membership)
		if !ok {
			return true
		}
		if _, isPkg := m.Member.(*ast.Package); isPkg {
			found = true
			if got := text[m.Span().Offset:m.Span().End()]; got != "#M package R { }" {
				t.Errorf("membership text %q, want the whole member", got)
			}
		}
		return true
	})
	if !found {
		t.Error("no membership owning the nested package")
	}
}

// Every second multiplicity part is refused with the one report, whatever wrote the first:
// `attribute nonunique : A[*];`, `[2] ordered : A[*];` (the pilot refuses each at the `[`).
func TestRepeatedMultiplicityPartHasOneReport(t *testing.T) {
	for _, member := range []string{
		"attribute nonunique : A[*];", "attribute ordered : A[*];", "[2] ordered : A[*];",
		"[2] nonunique : A[*];", "attribute [2] ordered : A[*];", "part x[1] : A[2];",
		"ordered : A[*];", "#M ordered : A[*] ordered;",
	} {
		t.Run(member, func(t *testing.T) {
			p := New(source.New("repeated.sysml",
				[]byte("package P { metadata def M; part def A; part def D { "+member+" } }")))
			p.ParseFile()
			diags := p.Diagnostics
			if len(diags) != 1 || !strings.HasPrefix(diags[0].Message, "a declaration has one multiplicity part") {
				t.Errorf("diagnostics: %v, want the one multiplicity-part report", diags)
			}
		})
	}
}
