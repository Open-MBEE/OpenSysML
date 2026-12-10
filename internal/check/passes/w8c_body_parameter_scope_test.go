package passes

import (
	"strings"
	"testing"
)

// A body parameter's own body declares into its own scope: what it declares hides an outer
// element of the same name there, and is no member of the body it stands in. The pilot has each row.
func TestW8CBodyParameterBodyHidesOuterNames(t *testing.T) {
	for _, tc := range []struct {
		name, statement string
		want            string
	}{
		{"sibling hiding a definition", "assign x := F({ in k = y { attribute a; attribute b = a; } k });", ""},
		{"sibling hiding a definition, typed", "assign x := F({ in k = y { attribute a : ScalarValues::Integer; attribute b = a; } k });", ""},
		{"nested member reading the sibling", "assign x := F({ in k = y { attribute a; attribute c { attribute b = a; } } k });", ""},
		{"enclosing feature", "assign x := F({ in k = y { attribute b = y; } k });", ""},
		{"the parameter itself", "assign x := F({ in k = y { attribute b = k; } k });", ""},
		{"earlier parameter", "assign x := F({ in j = y; in k = y { attribute b = j; } k });", ""},
		{"through the parameter", "assign x := F({ in k = y { attribute q = 1; } k.q });", ""},
		{"outer definition, not hidden", "assign x := F({ in k = y { attribute b = a; } k });", "Must be a valid feature"},
		{"from the result", "assign x := F({ in k = y { attribute q = 1; } q });", "unresolved reference: q"},
		{"from another parameter", "assign x := F({ in k = y { attribute q = 1; } in j = y { attribute s = q; } k });", "unresolved reference: q"},
		{"from a body member", "assign x := F({ in k = y { attribute q = 1; } attribute s = q; k });", "unresolved reference: q"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package P {
	attribute def a;
	calc def F { in g; return : ScalarValues::Integer; }
	action def D {
		attribute x : ScalarValues::Integer;
		attribute y : ScalarValues::Integer;
		` + tc.statement + `
	}
}`
			errs := w8cLibraryErrorsIn(t, "<t>.sysml", src)
			if tc.want == "" && len(errs) != 0 || tc.want != "" && (len(errs) != 1 || !strings.HasPrefix(errs[0], tc.want)) {
				t.Fatalf("got errors %v, want %q", errs, tc.want)
			}
		})
	}
}
