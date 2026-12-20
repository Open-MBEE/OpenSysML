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
		{"parameter value with a parameter in its body", "assign x := F({ in k = G { in a; } k });", 1},
		{"feature value with a parameter in its body", "assign x := F({ in k = y { in a; } k });", 0},
		{"declaration in the body", "assign x := F({ attribute a = G; a });", 1},
		{"declaration with a body", "assign x := F({ attribute a = G { in a = 1; } a });", 1},
		{"declaration in an attribute's value", "attribute w = F({ attribute a = G { in a = 1; } a });", 1},
		{"declaration in a parameter's body", "assign x := F({ in k { attribute a = G; } k });", 1},
		{"declaration in a declaration's body", "assign x := F({ attribute a { attribute c = G; } a });", 1},
		{"declaration of a feature value", "assign x := F({ attribute a = y; a });", 0},
		{"declaration of a feature value with a body", "assign x := F({ attribute a = y { in a = 1; } a });", 0},
		{"declaration of an invocation", "assign x := F({ attribute a = G({ in a = 1; }); a });", 0},
		{"plain attribute with a body", "attribute w = G { in a = 1; }", 1},
		{"plain attribute after an operator", "attribute w = 1 + G { in a = 1; }", 1},
		{"plain attribute of a feature value with a body", "attribute w = y { in a = 1; }", 0},
		{"plain attribute of an invocation", "attribute w = G({ in a = 1; });", 0},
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
