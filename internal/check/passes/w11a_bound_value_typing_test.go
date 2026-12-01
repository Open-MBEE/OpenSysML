package passes

import "testing"

// An attribute stating no type takes the types of the feature it is bound to, so one bound to a
// calculation, a part or an action is typed by no attribute definition; the pilot has each row.
func TestW11ABoundValueTypesAttribute(t *testing.T) {
	const msg = "An attribute must be typed by attribute definitions."
	for _, tc := range []struct {
		name, statement string
		want            int
	}{
		{"calculation", "attribute a = c;", 1},
		{"calculation, qualified", "attribute a = D::c;", 1},
		{"calculation, in parentheses", "attribute a = (c);", 1},
		{"calculation, initial value", "attribute a := c;", 1},
		{"calculation, then a body", "attribute a = c { in a = 1; }", 1},
		{"calculation, in a body argument", "assign x := F({ attribute a = c; a });", 1},
		{"part", "attribute a = prt;", 1},
		{"action stating no type", "attribute a = act;", 1},
		{"attribute", "attribute a = y;", 0},
		{"attribute, then a body", "attribute a = y { in a = 1; }", 0},
		{"attribute stating no type", "attribute a = un;", 0},
		{"default value", "attribute a default c;", 0},
		{"invocation", "attribute a = c();", 0},
		{"operator", "attribute a = c + 1;", 0},
		{"conditional", "attribute a = if true ? c else y;", 0},
		{"chain to a parameter", "attribute a = c.g;", 0},
		{"chain to a calculation", "attribute a = prt.pc;", 1},
		{"chain to an attribute", "attribute a = prt.pa;", 0},
		{"chain to a part", "attribute a = prt.sub;", 1},
		{"the performance", "attribute a = this;", 1},
		{"reference usage of the performance", "ref a = this;", 0},
		{"reference usage of a chain to a part", "ref a = prt.sub;", 0},
		{"reference usage", "ref a = c;", 0},
		{"part bound to a part", "part pp = prt;", 0},
		{"body parameter", "assign x := F({ in k = c; k });", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package P {
	calc def F { in g; return : ScalarValues::Integer; }
	calc def G { in g; return : ScalarValues::Integer; }
	part def R;
	part def Q { calc pc : G; attribute pa : ScalarValues::Integer; part sub : R; }
	action def D {
		attribute x : ScalarValues::Integer;
		attribute y : ScalarValues::Integer;
		calc c : G;
		part prt : Q;
		action act;
		attribute un;
		` + tc.statement + `
	}
}`
			errs := w8cLibraryErrorsIn(t, "<t>.sysml", src)
			if got := w8cCount(errs, msg); got != tc.want || len(errs) != tc.want {
				t.Fatalf("got errors %v, want %d of %q and no other", errs, tc.want, msg)
			}
		})
	}
}
