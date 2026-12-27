package engine

import (
	"errors"
	"testing"
)

// A bigIntValue and a rationalValue's terms are canonical decimal: a `+`, a
// leading zero or a signed zero is refused, as the wire contract states.
func TestNumberArmsReadOnlyCanonicalDecimal(t *testing.T) {
	t.Parallel()
	for _, digits := range []string{"+7", "007", "00", "-0", "+18446744073709551616", "018446744073709551616"} {
		if v, err := protoToBigInteger(digits); !errors.Is(err, errBigIntegerNotDecimal) {
			t.Errorf("bigIntValue %q = %v, %v; want %v", digits, v, err, errBigIntegerNotDecimal)
		}
	}
	for _, terms := range [][2]string{{"+1", "3"}, {"1", "+3"}, {"1", "03"}, {"01", "3"}, {"-01", "3"}} {
		if v, err := protoToRational(&JRational{Numerator: terms[0], Denominator: terms[1]}); !errors.Is(err, errRationalNotLowestTerms) {
			t.Errorf("rationalValue %s/%s = %v, %v; want %v", terms[0], terms[1], v, err, errRationalNotLowestTerms)
		}
	}
	for _, digits := range []string{"0", "-7", "18446744073709551616", "-18446744073709551616"} {
		if v, err := protoToBigInteger(digits); err != nil || v.FormatInt() != digits {
			t.Errorf("bigIntValue %q = %v, %v", digits, v, err)
		}
	}
	if v, err := protoToRational(&JRational{Numerator: "-1", Denominator: "3"}); err != nil || v.FormatRational() != "-1/3" {
		t.Errorf("rationalValue -1/3 = %v, %v", v, err)
	}
}
