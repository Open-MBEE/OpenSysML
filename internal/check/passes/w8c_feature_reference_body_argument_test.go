package passes

import "testing"

// A body written as an invocation's argument names features as any expression does: a
// definition named in it is no valid feature, as the pilot has it for each row.
func TestW8CBodyArgumentReferentIsFeature(t *testing.T) {
	for _, tc := range []struct {
		name, statement string
		want            int
	}{
		{"parameter value", "assign x := F({ in k = G; k });", 1},
		{"parameter value with an empty body", "assign x := F({ in k = G {} k });", 1},
		{"parameter value with a stated body", "assign x := F({ in k = G { doc /* d */ } k });", 1},
		{"result", "assign x := F({ in k; G });", 1},
		{"attribute value", "attribute w = F({ in k = G; k });", 1},
		{"feature value", "assign x := F({ in k = y; k });", 0},
		{"feature value with an empty body", "assign x := F({ in k = y {} k });", 0},
		{"feature value with a stated body", "assign x := F({ in k = y { doc /* d */ } k });", 0},
		{"no value", "assign x := F({ in k {} k });", 0},
		{"invocation", "assign x := F({ in k = G({}); k });", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package P {
	calc def F { in g; return : ScalarValues::Integer; }
	calc def G { in h; return : ScalarValues::Integer; }
	action def D {
		attribute x : ScalarValues::Integer;
		attribute y : ScalarValues::Integer;
		` + tc.statement + `
	}
}`
			errs := w8cLibraryErrorsIn(t, "<t>.sysml", src)
			if got := w8cCount(errs, msgReferentIsFeature); got != tc.want || len(errs) != tc.want {
				t.Fatalf("got errors %v, want %d of %q and no other", errs, tc.want, msgReferentIsFeature)
			}
		})
	}
}
