package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const flowAllContext = "class C { feature x; feature y; } behavior B { feature fa : C; feature fb : C; %s }"

// TestKerMLFlowSufficientAll pins where a KerML flow states `all`: after
// `flow`, ahead of a declaration or the shorthand ends (KerML.xtext FlowDeclaration).
func TestKerMLFlowSufficientAll(t *testing.T) {
	accepted := []struct{ name, stmt string }{
		{"flow_named", "flow all g from fa.x to fb.y;"},
		{"flow_shorthand", "flow all fa.x to fb.y;"},
		{"succession_flow_named", "succession flow all f from fa.x to fb.y;"},
		{"succession_flow_shorthand", "succession flow all fa.x to fb.y;"},
		{"succession_flow_typed", "succession flow all : C from fa.x to fb.y;"},
		{"succession_flow_payload", "succession flow all f of C from fa.x to fb.y;"},
		{"succession_flow_prefixed_body", "abstract succession flow all f from fa.x to fb.y { }"},
	}
	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			p := New(source.New(tt.name+".kerml", []byte(strings.Replace(flowAllContext, "%s", tt.stmt, 1))))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
			}
			var flow *ast.Usage
			ast.Inspect(root, func(n ast.Node) bool {
				if u, ok := n.(*ast.Usage); ok && u.Kind == ast.UsageFlow {
					flow = u
				}
				return true
			})
			if flow == nil {
				t.Fatalf("no flow usage parsed:\n%s", ast.Dump(root))
			}
			if !flow.IsAll {
				t.Errorf("IsAll = false, want true (isSufficient)")
			}
			if want := strings.Contains(tt.stmt, "succession"); (flow.PrefixKeyword == "succession") != want {
				t.Errorf("PrefixKeyword = %q, want succession: %t", flow.PrefixKeyword, want)
			}
		})
	}

	refused := []struct{ name, stmt string }{
		{"all_before_flow", "succession all flow f from fa.x to fb.y;"},
		{"all_before_flow_shorthand", "succession all flow fa.x to fb.y;"},
		{"all_twice", "succession flow all all f from fa.x to fb.y;"},
		{"all_both_sides", "succession all flow all f from fa.x to fb.y;"},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			p := New(source.New(tt.name+".kerml", []byte(strings.Replace(flowAllContext, "%s", tt.stmt, 1))))
			p.ParseFile()
			if len(p.Diagnostics) == 0 {
				t.Fatalf("%q parsed without a diagnostic", tt.stmt)
			}
		})
	}
}
