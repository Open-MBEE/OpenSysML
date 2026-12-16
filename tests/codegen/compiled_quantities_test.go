package codegen_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/codegen"
)

// quantityCases are the calcs over quantities, vectors and tensors, which
// TestCompiledCalcsAgreeWithInterpreter runs with the scalar ones.
var quantityCases = []compiledCase{
	{"Qty::Literal", []string{"4"}}, {"Qty::Literal", []string{"-3"}},
	{"Qty::RealMagnitude", []string{"4.5"}}, {"Qty::RealMagnitude", []string{"-0.25"}},
	{"Qty::SumConverts", []string{"4"}}, {"Qty::SumConverts", []string{"-3"}},
	{"Qty::SumOfReals", []string{"4.5"}}, {"Qty::SumOfReals", []string{"-0.25"}},
	{"Qty::Difference", []string{"4"}}, {"Qty::Difference", []string{"-3"}},
	{"Qty::Negated", []string{"4"}}, {"Qty::Negated", []string{"-3"}},
	{"Qty::Scaled", []string{"4"}}, {"Qty::Scaled", []string{"-3"}},
	{"Qty::ScaledByReal", []string{"4.5"}}, {"Qty::ScaledByReal", []string{"-0.25"}},
	{"Qty::Product", []string{"4"}}, {"Qty::Product", []string{"-3"}},
	{"Qty::ProductComposes", []string{"4"}}, {"Qty::ProductComposes", []string{"-3"}},
	{"Qty::Ratio", []string{"4.5"}}, {"Qty::Ratio", []string{"-0.25"}},
	{"Qty::RatioConverts", []string{"4.5"}}, {"Qty::RatioConverts", []string{"-0.25"}},
	{"Qty::Speed", []string{"4.5"}}, {"Qty::Speed", []string{"-0.25"}},
	{"Qty::Squared", []string{"4"}}, {"Qty::Squared", []string{"-3"}},
	{"Qty::Root", []string{"4"}}, {"Qty::Root", []string{"-3"}},
	{"Qty::Kinds", []string{"4"}}, {"Qty::Kinds", []string{"-3"}},
	{"Qty::Chosen", []string{"4"}}, {"Qty::Chosen", []string{"1"}},
	{"Qty::Listed", []string{"4"}}, {"Qty::Listed", []string{"-3"}},
	{"Qty::Passed", []string{"4"}}, {"Qty::Passed", []string{"-3"}},
	{"Qty::Equal", []string{"4"}}, {"Qty::Equal", []string{"0"}},
	{"Qty::EqualToReal", []string{"4"}}, {"Qty::EqualToReal", []string{"-3"}},
	{"Qty::Unequal", []string{"4"}}, {"Qty::Unequal", []string{"-3"}},
	{"Qty::Less", []string{"4"}}, {"Qty::Less", []string{"5"}},
	{"Qty::AtLeast", []string{"4"}}, {"Qty::AtLeast", []string{"3000"}}, {"Qty::AtLeast", []string{"2999"}},
	{"Qty::RealAtMost", []string{"4.5"}}, {"Qty::RealAtMost", []string{"-0.25"}},
	{"Qty::IsNull", []string{"0"}}, {"Qty::IsNull", []string{"4"}},
	{"Qty::SumOfUnlike", []string{"4"}}, {"Qty::SumOfUnlike", []string{"-3"}},
	{"Qty::SumWithNumber", []string{"4"}}, {"Qty::SumWithNumber", []string{"-3"}},
	{"Qty::OrderedWithNumber", []string{"4"}}, {"Qty::OrderedWithNumber", []string{"-3"}},
	{"Qty::Tensor", []string{"4"}}, {"Qty::Tensor", []string{"-3"}},
	{"Qty::TensorOfReals", []string{"4.5"}}, {"Qty::TensorOfReals", []string{"-0.25"}},
	{"Qty::TensorMixed", []string{"4"}}, {"Qty::TensorMixed", []string{"-3"}},
	{"Qty::Vector", []string{"4"}}, {"Qty::Vector", []string{"-3"}},
	{"Qty::VectorUniform", []string{"4"}}, {"Qty::VectorUniform", []string{"-3"}},
	{"Qty::Component", []string{"4"}}, {"Qty::Component", []string{"-3"}},
	{"Qty::CubeComponent", []string{"4.5"}}, {"Qty::CubeComponent", []string{"-0.25"}},
	{"Qty::PointValue", []string{"4.5"}}, {"Qty::PointValue", []string{"-0.25"}},
	{"Qty::VectorComponent", []string{"4.5"}}, {"Qty::VectorComponent", []string{"-0.25"}},
	{"Qty::Magnitudes", []string{"4"}}, {"Qty::Magnitudes", []string{"-3"}},
	{"Qty::Shape", []string{"4"}}, {"Qty::Shape", []string{"-3"}},
	{"Qty::Dimensions", []string{"4"}}, {"Qty::Dimensions", []string{"-3"}},
	{"Qty::Bound", []string{"4"}}, {"Qty::Bound", []string{"-3"}},
	{"Qty::TensorSum", []string{"4.5"}}, {"Qty::TensorSum", []string{"-0.25"}},
	{"Qty::TensorDifference", []string{"4"}}, {"Qty::TensorDifference", []string{"-3"}},
	{"Qty::TensorScaled", []string{"4"}}, {"Qty::TensorScaled", []string{"-3"}},
	{"Qty::TensorTimesReal", []string{"4.5"}}, {"Qty::TensorTimesReal", []string{"-0.25"}},
	{"Qty::TensorTimesQuantity", []string{"4"}}, {"Qty::TensorTimesQuantity", []string{"-3"}},
	{"Qty::TensorEqual", []string{"4"}}, {"Qty::TensorEqual", []string{"1"}},
	{"Qty::TensorUnequal", []string{"4"}}, {"Qty::TensorUnequal", []string{"5"}},
	{"Qty::TensorAgainstVector", []string{"4"}}, {"Qty::TensorAgainstVector", []string{"-3"}},
	{"Qty::VectorSum", []string{"4"}}, {"Qty::VectorSum", []string{"-3"}},
	{"Qty::VectorDifference", []string{"4.5"}}, {"Qty::VectorDifference", []string{"-0.25"}},
	{"Qty::VectorNegated", []string{"4"}}, {"Qty::VectorNegated", []string{"-3"}},
	{"Qty::VectorScaled", []string{"4"}}, {"Qty::VectorScaled", []string{"-3"}},
	{"Qty::VectorOverQuantity", []string{"4.5"}}, {"Qty::VectorOverQuantity", []string{"-0.25"}},
	{"Qty::ExactOverQuantity", []string{"4.5"}},
	{"Qty::VectorTimesQuantity", []string{"4.5"}}, {"Qty::VectorTimesQuantity", []string{"-0.25"}},
	{"Qty::ExactOverZero", []string{"0"}},
	{"Qty::ExactComponent", []string{"4"}},
	{"Qty::IntegerComponent", []string{"4"}}, {"Qty::IntegerComponent", []string{"-3"}},
	{"Qty::SumBeyond", []string{"4"}}, {"Qty::SumBeyond", []string{"9007199254738991"}}, {"Qty::SumBeyond", []string{"9007199254740991"}},
	{"Qty::PassedDerived", []string{"4"}}, {"Qty::PassedDerived", []string{"-3"}},
	{"Qty::VectorShape", []string{"4"}}, {"Qty::VectorShape", []string{"-3"}},
	{"Qty::VectorMagnitudes", []string{"4"}}, {"Qty::VectorMagnitudes", []string{"-3"}},
	{"Qty::IsZero", []string{"0"}}, {"Qty::IsZero", []string{"1"}},
	{"Qty::IsUnit", []string{"1"}}, {"Qty::IsUnit", []string{"0"}}, {"Qty::IsUnit", []string{"2"}},
	{"Qty::TooManyElements", []string{"4"}}, {"Qty::TooManyElements", []string{"-3"}},
	{"Qty::IndexBeyond", []string{"4"}}, {"Qty::IndexBeyond", []string{"-3"}},
	{"Qty::ShapesDiffer", []string{"4"}}, {"Qty::ShapesDiffer", []string{"-3"}},
	{"Qty::VectorsOfUnlikeUnits", []string{"4"}}, {"Qty::VectorsOfUnlikeUnits", []string{"-3"}},
	{"Qty::VectorIndexes", []string{"4"}}, {"Qty::VectorIndexes", []string{"-3"}},
	{"Qty::TensorPlusScalar", []string{"4"}}, {"Qty::TensorPlusScalar", []string{"-3"}},
}

// heldQuantityRefusals is the run-time refusal of a run whose magnitude is an
// exact Rational binary64 does not hold, which the interpreter computes.
var heldQuantityRefusals = map[string]string{
	"Qty::ExactOverQuantity(4.5)":      "unsupported: exact Rational arithmetic '*' over a value binary64 does not hold exactly",
	"Qty::ExactComponent(4)":           "unsupported: exact Rational arithmetic '*' over a value binary64 does not hold exactly",
	"Qty::SumBeyond(9007199254740991)": "unsupported: exact Rational arithmetic reaching 2^53",
}

// heldQuantityRefused reports whether c is a run its program refuses as
// heldQuantityRefusals records, where the interpreter succeeds or runs out of steps.
func heldQuantityRefused(c compiledCase, gotFailure, wantFailure string) bool {
	want, ok := heldQuantityRefusals[c.calc+"("+strings.Join(c.args, ", ")+")"]
	return ok && strings.HasPrefix(gotFailure, want) &&
		(wantFailure == "" || strings.HasPrefix(wantFailure, "evaluation step limit exceeded"))
}

// A quantity the compiler holds no layout for is refused naming what it is,
// never compiled to a magnitude that differs from the interpreter's.
func TestCompileRefusesQuantitiesItCannotHold(t *testing.T) {
	s := loadCompileFixture(t)
	for _, tc := range []struct{ calc, reason string }{
		{"QuantityParam", "parameter v takes a quantity, whose unit a command-line argument cannot state"},
		{"ExactQuotient", "a quantity whose magnitude is an exact Rational computed at run time (compiled code holds Rationals as binary64)"},
		{"ExactSum", "a quantity whose magnitude is an exact Rational computed at run time"},
		{"ExactHeld", "exact Rational arithmetic '*' over a value binary64 does not hold exactly"},
		{"ExactRatio", "a quantity whose magnitude is an exact Rational computed at run time"},
		{"QuantityPower", "`**` of a quantity by an exponent that is not a literal number"},
		{"QuantityOrder", "'<' between a quantity in [m] and a number that is not a literal: only zero compares with it"},
		{"QuantityList", "q: a feature of a multiplicity other than `[1]` holding quantities of type ISQBase::LengthValue"},
		{"TensorProduct", "'*' over tensor quantity of dimensions [2, 2] and tensor quantity of dimensions [2, 2]"},
		{"TensorQuotient", "'/' over tensor quantity of dimensions [2, 2] and Integer"},
		{"TensorNegated", "unary '-' over a tensor quantity of dimensions [2, 2]"},
		{"TensorIndex", "a tensor index that is not an Integer literal: the component's unit is fixed where the calc is compiled"},
		{"TensorComputedBound", "whether a tensor a calculation computed is bound, which the library does not state"},
		{"TensorElements", "tensor elements that are not listed one by one: their count is fixed where the calc is compiled"},
		{"TensorParam", "parameter t takes a quantity, whose unit a command-line argument cannot state"},
		{"TensorSequence", "a tensor quantity as an element of a sequence"},
		{"TensorExactNumbers", "the numbers of a tensor with an exact Rational component"},
		{"VectorInner", "'*' over tensor quantity of dimensions [2] and tensor quantity of dimensions [2]"},
		{"VectorOverNumber", "a vector quantity divided by a number that is not a non-zero literal"},
	} {
		for _, target := range codegen.Targets() {
			_, err := compileCalc(s, "Refused::Qty::"+tc.calc, target)
			switch {
			case err == nil:
				t.Errorf("%s (%s): compiled, want a refusal mentioning %q", tc.calc, target, tc.reason)
			case !errors.Is(err, codegen.ErrUnsupported):
				t.Errorf("%s (%s): %v is not an ErrUnsupported", tc.calc, target, err)
			case !strings.Contains(err.Error(), tc.reason):
				t.Errorf("%s (%s): %v does not mention %q", tc.calc, target, err, tc.reason)
			}
		}
	}
}
