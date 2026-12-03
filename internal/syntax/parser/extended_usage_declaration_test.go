package parser

import (
	"fmt"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// extendedUsageOwners are the places an ExtendedUsage is written: a package
// body, the root namespace and a definition body.
var extendedUsageOwners = []struct{ name, format string }{
	{"package", "package P { metadata def M; part def T; part x : T; %s }"},
	{"root", "metadata def M; part def T; part x : T; %s"},
	{"definition", "metadata def M; part def T; part def D { part x : T; %s }"},
}

// An ExtendedUsage is `UsageExtensionKeyword+ Usage` (SysML.xtext), and a Usage
// is `UsageDeclaration? ValuePart? UsageBody`: every part of the declaration is
// optional, so a short name, a specialization, a value, a body or `;` may follow `#M`.
func TestExtendedUsageDeclarationForms(t *testing.T) {
	tests := []struct {
		name, member    string
		short, declared string
		check           func(*ast.Usage) bool
	}{
		{"short_name_and_name", "#M <s> n;", "s", "n", nil},
		{"short_name_only", "#M <s>;", "s", "", nil},
		{"short_name_name_and_typing", "#M <s> n : T;", "s", "n", func(u *ast.Usage) bool { return len(u.Relationships) == 1 }},
		{"two_keywords_and_short_name", "#M #M <s> n;", "s", "n", func(u *ast.Usage) bool { return len(u.Prefixes) == 2 }},
		{"visibility_and_short_name", "private #M <s> n;", "s", "n", nil},
		{"modifier_and_short_name", "abstract #M <s> n;", "s", "n", func(u *ast.Usage) bool { return u.IsAbstract }},
		{"empty_declaration", "#M;", "", "", func(u *ast.Usage) bool { return !u.HasBody }},
		{"body_only", "#M { }", "", "", func(u *ast.Usage) bool { return u.HasBody }},
		{"typing_only", "#M : T;", "", "", func(u *ast.Usage) bool { return len(u.Relationships) == 1 }},
		{"subsetting_only", "#M :> x;", "", "", func(u *ast.Usage) bool { return len(u.Relationships) == 1 }},
		{"multiplicity_then_typing", "#M [1] : T;", "", "", func(u *ast.Usage) bool { return u.Multiplicity != nil && len(u.Relationships) == 1 }},
		{"value_only", "#M = 1;", "", "", func(u *ast.Usage) bool { return u.Value != nil }},
		{"initial_value_only", "#M := 1;", "", "", func(u *ast.Usage) bool { return u.Value != nil }},
		{"default_value_only", "#M default 1;", "", "", func(u *ast.Usage) bool { return u.Value != nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, owner := range extendedUsageOwners {
				p := New(source.New("extended.sysml", []byte(fmt.Sprintf(owner.format, tt.member))))
				root := p.ParseFile()
				if len(p.Diagnostics) > 0 {
					t.Errorf("%s: unexpected diagnostics for %q: %v", owner.name, tt.member, p.Diagnostics)
					continue
				}
				u := findExtendedUsage(root.Members)
				if u == nil {
					t.Errorf("%s: no prefixed usage read from %q", owner.name, tt.member)
					continue
				}
				if ast.SimpleName(u.Prefixes[0].Type) != "M" {
					t.Errorf("%s: prefixes = %v, want #M first", owner.name, u.Prefixes)
				}
				if u.Ident.ShortName != tt.short || u.Ident.Name != tt.declared {
					t.Errorf("%s: identification = <%s> %s, want <%s> %s", owner.name, u.Ident.ShortName, u.Ident.Name, tt.short, tt.declared)
				}
				if tt.check != nil && !tt.check(u) {
					t.Errorf("%s: %q was not read as written: %+v", owner.name, tt.member, u)
				}
			}
		})
	}
}

// findExtendedUsage is findFirstUsageWithPrefixes looking through packages too.
func findExtendedUsage(members []ast.Node) *ast.Usage {
	for _, m := range members {
		if mem, ok := m.(*ast.Membership); ok {
			if pkg, ok := mem.Member.(*ast.Package); ok {
				return findExtendedUsage(pkg.Members)
			}
		}
	}
	return findFirstUsageWithPrefixes(members)
}

// A name cannot follow the multiplicity of a FeatureSpecializationPart, and an
// extension keyword with nothing after it declares nothing.
func TestNegativeExtendedUsageDeclaration(t *testing.T) {
	members := []string{"#M [2] n;", "#M <s> [2] n;", "#M <s", "#M <> n;", "#M", "#M import x;"}
	for _, member := range members {
		t.Run(member, func(t *testing.T) {
			for _, owner := range extendedUsageOwners {
				p := New(source.New("extended_neg.sysml", []byte(fmt.Sprintf(owner.format, member))))
				p.ParseFile()
				if len(p.Diagnostics) == 0 {
					t.Errorf("%s: expected diagnostics for %q, got none", owner.name, member)
				}
			}
		})
	}
}
