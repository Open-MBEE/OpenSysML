package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A metadata usage's type is a QualifiedName, `$::` first or not (KerML 8.2.3.4.1), so in a constraint
// body both spellings are an annotation before `{`, `;` or `about`, and a condition elsewhere.
func TestConstraintBodyReadsGlobalMetadataAsPlain(t *testing.T) {
	const annotation, condition = "annotation", "condition"
	bodies := []string{
		"constraint c { %s }",
		"constraint def C { %s }",
		"part def B { assert constraint { %s } }",
		"requirement def R { require constraint { %s } }",
		"requirement def R { assume constraint { %s } }",
		"constraint c { constraint d { %s } }",
	}
	for _, tc := range []struct{ form, want string }{
		{"@$::M { }", annotation},
		{"@$::M { a = 1; }", annotation},
		{"@$::P::M { a = 1; }", annotation},
		{"@$::'a b' { }", annotation},
		{"@$::M;", annotation},
		{"@$::M about x;", annotation},
		{"@ m : $::M { }", annotation},
		{"@ <s> m : $::M;", annotation},
		{"@ m typed by $::M;", annotation},
		{"@$::M", condition},
		{"@$::P::M", condition},
		{"@$::M and x", condition},
		{"@$::M < x", condition},
		{"(@$::M)", condition},
		{"not @$::M", condition},
		{"x @ $::M", condition},
		{"x @ $::M;", condition},
		{"x @ $::M { }", condition},
		{"x @ $::P::M and y", condition},
	} {
		for _, body := range bodies {
			src := "package Q { " + strings.Replace(body, "%s", tc.form, 1) + " }"
			t.Run(src, func(t *testing.T) {
				global := constraintBodyDump(t, src)
				plain := constraintBodyDump(t, strings.ReplaceAll(src, "$::", ""))
				if got := strings.ReplaceAll(global, "$::", ""); got != plain {
					t.Errorf("parsed as\n%s\nwant it as the plain name parses\n%s", got, plain)
				}
				for name, dump := range map[string]string{"global": global, "plain": plain} {
					got := condition
					if strings.Contains(dump, "(PrefixMetadata ") {
						got = annotation
					}
					if states := strings.Contains(dump, "(ConstraintMember "); got != tc.want || states != (tc.want == condition) {
						t.Errorf("the %s name reads as %s, want %s, in\n%s", name, got, tc.want, dump)
					}
				}
			})
		}
	}
}

func constraintBodyDump(t *testing.T, src string) string {
	t.Helper()
	p := New(source.New("test.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Errorf("diagnostics in %s: %v", src, p.Diagnostics)
	}
	return ast.Dump(root)
}
