package passes

import (
	"strings"
	"testing"
)

// A body member's own body features its members, so one reads its sibling there and what the
// enclosing body reaches, and nothing outside reads them bare; the pilot has each row.
func TestW8CBodyMemberBodyReadsItsSiblings(t *testing.T) {
	for _, tc := range []struct {
		name, statement string
		want            string
	}{
		{"attribute", "attribute w = F({ attribute a { attribute q = 1; attribute r = q; } 1 });", ""},
		{"attribute with a value", "assign x := F({ attribute a = y { attribute q = 1; attribute s = q; } 1 });", ""},
		{"part", "assign x := F({ part a { attribute q = 1; attribute s = q; } 1 });", ""},
		{"no kind", "assign x := F({ a { attribute q = 1; attribute s = q; } 1 });", ""},
		{"nested member", "assign x := F({ attribute a { attribute b { attribute q = 1; attribute s = q; } } 1 });", ""},
		{"from a nested member", "assign x := F({ attribute a { attribute q = 1; attribute b { attribute s = q; } } 1 });", ""},
		{"parameter body", "assign x := F({ in k { attribute q = 1; attribute s = q; } 1 });", ""},
		{"enclosing feature", "assign x := F({ attribute a { attribute s = y; } 1 });", ""},
		{"the member itself", "assign x := F({ attribute a { attribute s = a; } 1 });", ""},
		{"through the member", "assign x := F({ attribute a { attribute q = 1; } a.q });", ""},
		{"from the result", "assign x := F({ attribute a { attribute q = 1; } q });", "unresolved reference: q"},
		{"from another member", "assign x := F({ attribute a { attribute q = 1; } attribute b { attribute s = q; } 1 });", "unresolved reference: q"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package P {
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
