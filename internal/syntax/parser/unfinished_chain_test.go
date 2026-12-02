package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A `.` left without its member does not take the keyword of the declaration after
// it as one, so that declaration is still parsed; a keyword naming a member still is.
func TestUnfinishedFeatureChainKeepsTheDeclarationAfterIt(t *testing.T) {
	for _, tc := range []struct {
		name, src, kept string
		clean           bool
	}{
		{"definition", "package P { attribute zz = v. part def T; }", "T", false},
		{"usage", "package P { attribute zz = v.\n part w : T; }", "w", false},
		{"quoted name", "package P { attribute zz = v. part 'w w'; }", "w w", false},
		{"keyword member", "package P { attribute zz = v.exit; part w; }", "w", true},
		{"keyword member before an operator", "package P { attribute zz = v.part + 1; part w; }", "w", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := New(source.New("t.sysml", []byte(tc.src)))
			root := p.ParseFile()
			if clean := len(p.Diagnostics) == 0; clean != tc.clean {
				t.Errorf("diagnostics = %v, want none: %v", p.Diagnostics, tc.clean)
			}
			if dump := ast.Dump(root); !strings.Contains(dump, `name="`+tc.kept+`"`) {
				t.Errorf("the declaration of %q is not parsed:\n%s", tc.kept, dump)
			}
		})
	}
}
