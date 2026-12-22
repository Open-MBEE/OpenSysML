package parser_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// parseDiagnostics parses src as a SysML file and returns its diagnostic messages.
func parseDiagnostics(t *testing.T, src string) []string {
	t.Helper()
	p := parser.New(source.New("prefix.sysml", []byte(src)))
	_ = p.ParseFile()
	messages := make([]string, 0, len(p.Diagnostics))
	for _, d := range p.Diagnostics {
		messages = append(messages, d.Message)
	}
	return messages
}

// A usage prefix is ordered on every usage and cross feature, not only on a directed
// parameter (SysML.xtext RefPrefix, BasicUsagePrefix).
func TestUsagePrefixOrder(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
	}{
		{"ref_derived_part", "package P { part def D; ref derived part x : D; }", "`derived` must come before `ref`"},
		{"constant_derived_attribute", "package P { part def D { constant derived attribute x; } }", "`derived` must come before `constant`"},
		{"ref_abstract_part", "package P { part def D; ref abstract part x : D; }", "`abstract` must come before `ref`"},
		{"constant_direction", "package P { action def A { constant in attribute x; } }", "`in` must come before `constant`"},
		{"ref_individual_order", "package P { part def D; individual ref part x : D; }", "`ref` must come before `individual`"},
		{"cross_feature", "package P { item def T; connection def C { end ref derived x [1] item y : T; } }", "`derived` must come before `ref`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := parseDiagnostics(t, tc.src)
			if len(got) != 1 || !strings.HasPrefix(got[0], tc.want) {
				t.Fatalf("diagnostics = %q, want one starting %q", got, tc.want)
			}
		})
	}
	for _, src := range []string{
		"package P { part def D; derived ref part x : D; }",
		"package P { part def D { derived constant attribute x; } }",
		"package P { part def D; abstract ref part x : D; }",
		"package P { action def A { in constant attribute x; } }",
		"package P { part def D; ref individual part x : D; }",
		"package P { item def T; connection def C { end derived ref x [1] item y : T; } }",
	} {
		if got := parseDiagnostics(t, src); len(got) != 0 {
			t.Errorf("%s: diagnostics = %q, want none", src, got)
		}
	}
}

// A member states one visibility, before every other prefix (SysML.xtext MemberPrefix).
func TestMemberVisibilityPlacement(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
	}{
		{"repeated_usage", "package P { part def D; public private part x : D; }", "a member states one visibility"},
		{"repeated_definition", "package P { public private part def D; }", "a member states one visibility"},
		{"repeated_in_body", "package P { part def D { public private attribute x; } }", "a member states one visibility"},
		{"after_ref", "package P { part def D; ref public part x : D; }", "a visibility comes first: write 'public' before 'ref'"},
		{"after_derived", "package P { part def D { derived private attribute x; } }", "a visibility comes first: write 'private' before 'derived'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := parseDiagnostics(t, tc.src)
			if len(got) != 1 || !strings.HasPrefix(got[0], tc.want) {
				t.Fatalf("diagnostics = %q, want one starting %q", got, tc.want)
			}
		})
	}
	if got := parseDiagnostics(t, "package P { part def D; private ref part x : D; }"); len(got) != 0 {
		t.Errorf("leading visibility: diagnostics = %q, want none", got)
	}
}
