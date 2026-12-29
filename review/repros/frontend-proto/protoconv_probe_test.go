//go:build review_repro

package repro

import (
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// Value.big_int_value documentation says "`-` signed, no `+`, no leading zeros",
// but ParseInteger accepts +7, 007 and 00.
func TestBigIntAcceptsPlusAndLeadingZeros(t *testing.T) {
	idx := symbols.NewIndex()
	for _, text := range []string{"+7", "007", "00"} {
		v, err := protoconv.ProtoToValueIn(&pb.Value{Kind: &pb.Value_BigIntValue{BigIntValue: text}}, idx, nil)
		if err == nil {
			t.Errorf("big_int_value %q accepted as %v, want ErrBigIntegerNotDecimal", text, v)
		} else {
			t.Logf("big_int_value %q rejected: %v", text, err)
		}
	}
}

// Rational numerator/denominator are documented as big_int_value is; + and
// leading zeros are likewise accepted.
func TestRationalAcceptsPlusAndLeadingZeros(t *testing.T) {
	for _, text := range [][2]string{{"+1", "3"}, {"1", "03"}, {"01", "03"}} {
		v, err := protoconv.ProtoToRational(&pb.Rational{Numerator: text[0], Denominator: text[1]})
		if err == nil {
			t.Errorf("Rational %s/%s accepted as %v, want ErrRationalNotLowestTerms", text[0], text[1], v)
		} else {
			t.Logf("Rational %s/%s rejected: %v", text[0], text[1], err)
		}
	}
}
