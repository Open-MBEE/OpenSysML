package solve

import (
	"bufio"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ModelValue is one variable's value in a model, read back exactly from the
// solver's own text: a consumer decoding a witness reads it rather than parsing
// the rendered Assignment.
type ModelValue struct {
	// Kind is the sort of the value, the variable's own.
	Kind SortKind

	// Bool holds a SortBool value.
	Bool bool

	// Number holds a SortInt value, which is integral, or a SortReal value, exact.
	Number *big.Rat

	// Text holds a SortString value, or the name of a SortDatatype value: the
	// qualified name of the literal or variant, as the sort declares it.
	Text string
}

// DecodeValue reads an assignment back exactly. A value the variable's sort does
// not hold — a datatype value the sort does not declare, an algebraic number the
// solver writes as a root, a term rather than a literal — is an error.
func DecodeValue(a Assignment) (ModelValue, error) {
	if a.Var == nil {
		return ModelValue{}, fmt.Errorf("a value of no variable")
	}
	value, err := readSexpr(bufio.NewReader(strings.NewReader(a.Raw)))
	if err != nil {
		return ModelValue{}, fmt.Errorf("unreadable value %s", a.Raw)
	}
	return decodeSexpr(a.Var, value)
}

// decodeSexpr reads a solver value of the variable's sort exactly.
func decodeSexpr(v *Var, value sexpr) (ModelValue, error) {
	raw := value.String()
	kind := v.Sort.Kind
	switch kind {
	case SortBool:
		if !value.IsList && (value.Atom == "true" || value.Atom == "false") {
			return ModelValue{Kind: kind, Bool: value.Atom == "true"}, nil
		}
	case SortString:
		if !value.IsList && value.Quoted {
			return ModelValue{Kind: kind, Text: value.Atom}, nil
		}
	case SortDatatype:
		if value.IsList {
			break
		}
		name := smtName(value.Atom)
		if !slices.Contains(v.Sort.Values, name) {
			return ModelValue{}, fmt.Errorf("%s is not a value of %s", name, v.Sort.Name)
		}
		return ModelValue{Kind: kind, Text: name}, nil
	case SortInt:
		rat, ok := ratOfSexpr(value)
		if !ok || !rat.IsInt() {
			return ModelValue{}, fmt.Errorf("no integer in %s", raw)
		}
		return ModelValue{Kind: kind, Number: rat}, nil
	case SortReal:
		rat, ok := ratOfSexpr(value)
		if !ok {
			return ModelValue{}, fmt.Errorf("no rational in %s", raw)
		}
		return ModelValue{Kind: kind, Number: rat}, nil
	}
	return ModelValue{}, fmt.Errorf("unreadable value %s", raw)
}

// Render writes the value as the notation does for the variable: a quantity with
// its unit, an enumeration or variant by name, a number, a boolean or a string.
func (v ModelValue) Render(variable *Var) string {
	switch v.Kind {
	case SortBool:
		return strconv.FormatBool(v.Bool)
	case SortString:
		return source.StringText(v.Text)
	case SortDatatype:
		return v.Text
	case SortInt:
		return v.Number.Num().String()
	case SortReal:
		return withUnit(renderRat(v.Number), variable.Unit, variable.Dimension)
	}
	return ""
}

// Written is the value as an expression the notation reads back to it, exact,
// for a witness to fix the variable's feature at. A magnitude in base units no
// unit names has no such spelling.
func (v ModelValue) Written(variable *Var) (string, error) {
	if v.Kind == SortReal && variable.Unit == "" && variable.Dimension != "" {
		return "", fmt.Errorf("its magnitude is in the base units of %s, which no unit names", variable.Dimension)
	}
	if text := v.Render(variable); text != "" {
		return text, nil
	}
	return "", fmt.Errorf("a value of no sort")
}

// Literal is the term denoting a decoded value, which is what denies a model in
// an enumeration.
func (v ModelValue) Literal(sort Sort) (*Term, error) {
	switch v.Kind {
	case SortBool:
		return BoolTerm(v.Bool), nil
	case SortString:
		return StringTerm(v.Text), nil
	case SortDatatype:
		return ValueTerm(sort, v.Text), nil
	case SortInt:
		if !v.Number.IsInt() {
			return nil, fmt.Errorf("%s is no Integer", v.Number.RatString())
		}
		return BigIntTerm(new(big.Int).Set(v.Number.Num())), nil
	case SortReal:
		return RealTerm(v.Number), nil
	}
	return nil, fmt.Errorf("a value of no sort")
}

// Assign is the assignment a solver's model would carry for x holding v: the
// literal as the solver writes it, rendered as the notation writes it.
func (v ModelValue) Assign(x *Var) (Assignment, error) {
	if v.Kind != x.Sort.Kind {
		return Assignment{}, fmt.Errorf("a value of another sort for %s, whose sort is %s", x.Name, x.Sort.Name)
	}
	term, err := v.Literal(x.Sort)
	if err != nil {
		return Assignment{}, err
	}
	raw, err := readSexpr(bufio.NewReader(strings.NewReader(writeTerm(term))))
	if err != nil {
		return Assignment{}, fmt.Errorf("unreadable value %s", writeTerm(term))
	}
	return assign(x, raw), nil
}

// ValueOf reads a value a witness states for v as a protocol spells one: a number, a
// boolean or a text, and the unit of a magnitude, which must be the base unit v's
// magnitudes are expressed in. A value v's sort does not hold is an error saying why.
func (v *Var) ValueOf(given runtime.ToolValue) (ModelValue, error) {
	kind := v.Sort.Kind
	if lit := given.Enum; lit != nil {
		if kind != SortDatatype || !slices.Contains(v.Sort.Values, lit.LiteralID) {
			return ModelValue{}, fmt.Errorf("%s is not a value of %s", lit.LiteralID, v.Sort.Name)
		}
		return ModelValue{Kind: kind, Text: lit.LiteralID}, nil
	}
	if given.Value.Kind == semantics.ValInvalid {
		switch kind {
		case SortString:
			return ModelValue{Kind: kind, Text: given.Text}, nil
		case SortDatatype:
			if !slices.Contains(v.Sort.Values, given.Text) {
				return ModelValue{}, fmt.Errorf("%q is not a value of %s", given.Text, v.Sort.Name)
			}
			return ModelValue{Kind: kind, Text: given.Text}, nil
		}
		return ModelValue{}, fmt.Errorf("%q is a text, and %s", given.Text, msgValuesAre+v.Sort.Name)
	}
	if given.Unit != "" && (kind != SortReal || v.Dimension == "") {
		return ModelValue{}, fmt.Errorf("%s is measured in %s, and %s", semantics.FormatConst(given.Value), given.Unit, msgValuesAre+v.Sort.Name)
	}
	switch kind {
	case SortBool:
		if given.Value.Kind == semantics.ValBool {
			return ModelValue{Kind: kind, Bool: given.Value.Bool}, nil
		}
	case SortInt:
		if given.Value.Kind == semantics.ValInt {
			return ModelValue{Kind: kind, Number: new(big.Rat).SetInt(given.Value.BigInt())}, nil
		}
	case SortReal:
		rat, ok := ratOfConst(given.Value)
		if !ok {
			break
		}
		switch {
		case v.Dimension != "" && given.Unit == "":
			return ModelValue{}, fmt.Errorf("%s is a bare number, and %s", semantics.FormatConst(given.Value), msgValuesMeasuredIn+v.Dimension)
		case v.Dimension != "" && given.Unit != v.Unit:
			return ModelValue{}, fmt.Errorf("%s is measured in %s, and %s", semantics.FormatConst(given.Value), given.Unit, msgValuesMeasuredIn+v.Unit)
		}
		return ModelValue{Kind: kind, Number: rat}, nil
	}
	return ModelValue{}, fmt.Errorf("%s is not a value of %s", semantics.FormatConst(given.Value), v.Sort.Name)
}

// assign renders one variable's solver value in the notation's own terms, keeping
// the solver's S-expression for a value the notation cannot write.
func assign(v *Var, value sexpr) Assignment {
	raw := value.String()
	decoded, err := decodeSexpr(v, value)
	if err != nil {
		return Assignment{Var: v, Value: raw, Raw: raw}
	}
	return Assignment{Var: v, Value: decoded.Render(v), Raw: raw, Rendered: true}
}

// withUnit writes a magnitude in the base units it is expressed in, as a quantity
// is written; a dimension whose base units are unnamed is named as the dimension
// it is, since the magnitude is not in the unit any literal was written in.
func withUnit(magnitude, unit, dimension string) string {
	return magnitude + unitSuffix(unit, dimension)
}

// unitSuffix is what withUnit writes after a magnitude.
func unitSuffix(unit, dimension string) string {
	switch {
	case unit != "":
		return " [" + unit + "]"
	case dimension != "":
		return " (in the base units of " + dimension + ")"
	}
	return ""
}

// Magnitude is a rendered quantity without the units written after it, for a
// reader that takes the unit and the dimension as fields of their own.
func Magnitude(rendered, unit, dimension string) string {
	return strings.TrimSuffix(rendered, unitSuffix(unit, dimension))
}

// renderRat writes an exact rational as the notation writes a number: a decimal
// when it has a terminating one, else the quotient it is.
func renderRat(r *big.Rat) string {
	if r.IsInt() {
		return r.Num().String() + ".0"
	}
	if digits, ok := decimalDigits(r.Denom()); ok {
		return r.FloatString(digits)
	}
	return r.Num().String() + "/" + r.Denom().String()
}

// ratOfSexpr reads a numeral, a decimal, or the negation, quotient or widening a
// solver writes a numeric model value with.
func ratOfSexpr(value sexpr) (*big.Rat, bool) {
	if !value.IsList {
		if value.Quoted {
			return nil, false
		}
		rat, ok := new(big.Rat).SetString(value.Atom)
		if !ok || strings.ContainsAny(value.Atom, "eE/") {
			// SetString accepts exponents and quotients, which SMT-LIB numerals
			// and decimals are not.
			return nil, false
		}
		return rat, true
	}
	switch {
	case len(value.List) == 2 && value.List[0].Atom == "-":
		inner, ok := ratOfSexpr(value.List[1])
		if !ok {
			return nil, false
		}
		return inner.Neg(inner), true
	case len(value.List) == 2 && value.List[0].Atom == "to_real":
		return ratOfSexpr(value.List[1])
	case len(value.List) == 3 && value.List[0].Atom == "/":
		num, ok := ratOfSexpr(value.List[1])
		if !ok {
			return nil, false
		}
		den, okDen := ratOfSexpr(value.List[2])
		if !okDen || den.Sign() == 0 {
			return nil, false
		}
		return num.Quo(num, den), true
	}
	return nil, false
}
