package passes

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// TestLiteralBindsAComposedTypeByWhatComposesIt holds the one rule for a literal bound to a
// composed scalar type, by feature value and by constructor argument, against what develop
// answered before constructor arguments reached inherited features. Each type has eight
// verdicts: 2.5, 3, "s" and true, each as a feature value and then as a constructor argument;
// "e" is an error, "w" the bound-feature-types warning and "." no diagnostic. In the develop
// column "E" is an error develop gave for a value the type holds, which this rule takes:
// 87 rows, all constructor arguments. 17 feature values lose develop's warning: 15 intersections
// whose types all hold the literal and two unions holding it by a type that does (U_I_Real,
// U_LI_SLI). 48 rows develop did not refuse are errors, each a literal nothing composing the type
// holds: X_Int's 3 and the X_D rows failed at evaluation there, and a difference of a type with
// itself, which holds no value, evaluated to the literal.
func TestLiteralBindsAComposedTypeByWhatComposesIt(t *testing.T) {
	types := []struct{ name, composed, want, develop string }{
		{"Integer", "", "ee..eeee", "ee..eeee"},
		{"Real", "", "....eeee", "....eeee"},
		{"MyInt", "", "ee..eeee", "ee..eeee"},
		{"MyReal", "", "..w.eeee", "..w.eeee"},
		{"Number", "", "....eeee", "....eeee"},
		{"U_MyReal_Str", "unions MyReal, String", "eeeew.ee", "eeeewEee"},
		{"CK", "intersects CL, Real", "eeeeeeee", "eeeeeeee"},
		{"CL", "intersects CK, Real", "eeeeeeee", "eeeeeeee"},
		{"I_Real_Num", "intersects Real, Number", "..w.eeee", "wEwEeeee"},
		{"I_Int_Real", "intersects Integer, Real", "ee..eeee", "wewEeeee"},
		{"I_Nat_Real", "intersects Natural, Real", "ee..eeee", "wewEeeee"},
		{"I_Int_Rat", "intersects Integer, Rational", "ee..eeee", "wewEeeee"},
		{"I_Int_Num", "intersects Integer, Number", "ee..eeee", "wewEeeee"},
		{"I_Any_Int", "intersects Base::Anything, Integer", "ee..eeee", "wewEeeee"},
		{"I_Real_Rat", "intersects Real, Rational", "..w.eeee", "wEwEeeee"},
		{"I_MyInt_Real", "intersects MyInt, Real", "eeeeeeee", "weeeeeee"},
		{"I_MyInt_MyReal", "intersects MyInt, MyReal", "eeeeeeee", "eeeeeeee"},
		{"I_MyInt_MyInt2", "intersects MyInt, MyInt2", "eeeeeeee", "weeeeeee"},
		{"I_MyReal_MyReal2", "intersects MyReal, MyReal2", "eeeeeeee", "eeeeeeee"},
		{"I_Int_Str", "intersects Integer, String", "eeeeeeee", "eeeeeeee"},
		{"S_I_Int_Real", ":> I_Int_Real", "eeeeeeee", "eeeeeeee"},
		{"S_I_MyInt_MyReal", ":> I_MyInt_MyReal", "eeeeeeee", "eeeeeeee"},
		{"S_I_MyInt_MyInt2", ":> I_MyInt_MyInt2", "eeeeeeee", "eeeeeeee"},
		{"SS_I_Int_Real", ":> S_I_Int_Real", "eeeeeeee", "eeeeeeee"},
		{"U_Int_Str", "unions Integer, String", "eew.w.ee", "wewEwEee"},
		{"U_MyInt_Str", "unions MyInt, String", "eeeew.ee", "weeewEee"},
		{"U_MyInt_MyInt2", "unions MyInt, MyInt2", "eeeeeeee", "..eeeeee"},
		{"U_MyInt_Real", "unions MyInt, Real", "..w.eeee", ".EwEeeee"},
		{"U_I_Str", "unions I_MyInt_MyReal, String", "eeeew.ee", "eeeewEee"},
		{"U_I_Real", "unions I_MyInt_MyReal, Real", "..w.eeee", "wEwEeeee"},
		{"U_SI_Bool", "unions S_I_MyInt_MyReal, Boolean", "eeeeeew.", "eeeeeewE"},
		{"U_LI_Str", "unions I_Int_Real, String", "eew.w.ee", "wewEwEee"},
		{"U_II_Str", "unions I_MyInt_MyInt2, String", "eeeew.ee", "weeewEee"},
		{"S_U_I_Str", ":> U_I_Str", "eeeeeeee", "eeeeeeee"},
		{"U_U_MyInt", "unions U_I_Str, MyInt", "eeeew.ee", "weeewEee"},
		{"U_U_Real", "unions U_I_Str, Real", "w.w.w.ee", "wEwEwEee"},
		{"D_I_MyStr", "differences I_MyInt_MyReal, MyStr", "eeeeeeee", "eeeeeeee"},
		{"D_Real_MyStr", "differences Real, MyStr", "w.w.eeee", "wEwEeeee"},
		{"D_MyInt_MyStr", "differences MyInt, MyStr", "eeeeeeee", "weeeeeee"},
		{"D_LI_MyStr", "differences I_Int_Real, MyStr", "eew.eeee", "wewEeeee"},
		{"D_Real_I", "differences Real, I_MyInt_MyReal", "w.w.eeee", "wEwEeeee"},
		{"D_U_MyStr", "differences U_I_Str, MyStr", "eeeew.ee", "eeeewEee"},
		{"S_D_I_MyStr", ":> D_I_MyStr", "eeeeeeee", "eeeeeeee"},
		{"I_U_U", "intersects U_U_MyInt, U_I_Str", "eeeew.ee", "eeeewEee"},
		{"I_U_U_rev", "intersects U_I_Str, U_U_MyInt", "eeeew.ee", "eeeewEee"},
		{"I_U_Real", "intersects U_I_Str, Real", "eeeeeeee", "eeeeeeee"},
		{"I_UR_Real", "intersects U_I_Real, Real", "..w.eeee", "wEwEeeee"},
		{"I_D_Real", "intersects D_Real_MyStr, Real", "..w.eeee", "wEwEeeee"},
		{"I_D_MyInt", "intersects D_Real_MyStr, MyInt", "eeeeeeee", "weeeeeee"},
		{"CA", "unions CB, I_MyInt_MyReal", "eeeew.ee", "eeeewEee"},
		{"CB", "unions CA, MyStr", "eeeew.ee", "eeeewEee"},
		{"CC", "intersects CD, MyInt", "eeeeeeee", "eeeeeeee"},
		{"CD", "intersects CC, MyInt", "eeeeeeee", "eeeeeeee"},
		{"CE", "unions CF, Real", "w.w.w.ee", "wEwEwEee"},
		{"CF", "unions CE, MyStr", "w.w.w.ee", "wEwEwEee"},
		{"CG", "intersects CH, Real", "eeeeeeee", "eeeeeeee"},
		{"CH", "unions CG, MyStr", "eeeew.ee", "eeeewEee"},
		{"CI", "differences CJ, MyStr", "eeeeeeee", "eeeeeeee"},
		{"CJ", "unions CI, I_MyInt_MyReal", "eeeeeeee", "eeeeeeee"},
		{"X_Int", ":> Integer unions I_MyInt_MyReal, String", "eeeeeeee", "ee..eeee"},
		{"X_Real", ":> Real unions I_MyInt_MyReal, Rational", "..w.eeee", "..w.eeee"},
		{"I_Nat_Pos", "intersects Natural, Positive", "ee..eeee", "wewEeeee"},
		{"I_Str_MyStr", "intersects String, MyStr", "eeee..ee", "eeeewEee"},
		{"I_Bool_MyBool", "intersects Boolean, MyBool", "eeeeee..", "eeeeeewE"},
		{"I_Rat_MyRat", "intersects Rational, MyRat", "..eeeeee", "wEeeeeee"},
		{"U_MyStr_Bool", "unions MyStr, Boolean", "eeeew.w.", "eeeewEwE"},
		{"U_MyInt_MyReal_MyStr", "unions MyInt, MyReal, MyStr", "w.eew.ee", "wEeewEee"},
		{"U_MyInt_MyStr", "unions MyInt, MyStr", "eeeew.ee", "weeewEee"},
		{"S_U_MyInt_MyStr", ":> U_MyInt_MyStr unions MyInt, MyStr", "eeeew.ee", "weeewEee"},
		{"U_D_MyStr", "unions D_Real_MyStr, MyStr", "w.w.w.ee", "wEwEwEee"},
		{"I_DR_Real", "intersects D_Real_MyStr, Real", "..w.eeee", "wEwEeeee"},
		{"CO", "unions CP, Integer", "eew.eeee", "wewEeeee"},
		{"CP", "intersects CO, Real", "eew.eeee", "wewEeeee"},
		{"CQ", "unions CR, MyStr", "w.w.w.ee", "wEwEwEee"},
		{"CR", ":> CQ differences Real, MyInt", "w.w.eeee", "wEwEeeee"},
		{"CS", "unions CT, String", "w.w.w.w.", "wEwEwEwE"},
		{"CT", ":> CS unions Real, Boolean", "w.w.eew.", "wEwEeewE"},
		{"X_Real_U", ":> Integer unions Real, String", "ee..eeee", "ee..eeee"},
		{"I_XRU_Real", "intersects X_Real_U, Real", "ee..eeee", "wewEeeee"},
		{"X_Int2", ":> Integer unions MyInt, String", "ee..eeee", "ee..eeee"},
		{"D_Real_Real", "differences Real, Real", "eeeeeeee", "weweeeee"},
		{"D_Int_Int", "differences Integer, Integer", "eeeeeeee", "weweeeee"},
		{"D_Str_Str", "differences String, String", "eeeeeeee", "eeeeweee"},
		{"D_U_U", "differences U_Int_Str, U_Int_Str", "eeeeeeee", "weweweee"},
		{"D_Int_Nat", "differences Integer, Natural", "eeeeeeee", "weeeeeee"},
		{"D_Int_LI", "differences Integer, I_Int_Real", "eeeeeeee", "weeeeeee"},
		{"D_Real_Rat", "differences Real, Rational", "eeeeeeee", "eeeeeeee"},
		{"D_Real_Num", "differences Real, Number", "eeeeeeee", "eeeeeeee"},
		{"D_Real_Any", "differences Real, Base::Anything", "eeeeeeee", "eeeeeeee"},
		{"X_D_Real_Rat", ":> Real differences Real, Rational", "eeeeeeee", "..w.eeee"},
		{"I_XD_Real", ":> Real intersects X_D_Real_Rat, Real", "eeeeeeee", "..w.eeee"},
		{"X_D_Real_Int", ":> Real differences Real, Integer", "..eeeeee", "..w.eeee"},
		{"D_Real_SI", "differences Real, S_I_MyInt_MyReal", "w.w.eeee", "wEwEeeee"},
		{"S_D_Int_Int", ":> D_Int_Int", "eeeeeeee", "eeeeeeee"},
		{"U_DD_Bool", "unions D_Real_Real, Boolean", "eeeeeew.", "weweeewE"},
		{"U_LI_SLI", "unions I_Int_Real, S_I_Int_Real", "ee..eeee", "wewEeeee"},
		{"D_Real_MyInt", "differences Real, MyInt", "w.w.eeee", "wEwEeeee"},
		{"D_Real_II", "differences Real, I_MyInt_MyInt2", "w.w.eeee", "wEwEeeee"},
		{"I_D_D", "intersects D_Real_I, D_Real_MyStr", "w.w.eeee", "wEwEeeee"},
	}
	literals := []string{"2.5", "3", `"s"`, "true"}
	var src strings.Builder
	src.WriteString("package P { private import ScalarValues::*;\n" +
		"datatype MyInt :> Integer; datatype MyInt2 :> Integer; datatype MyReal :> Real; datatype MyReal2 :> Real; datatype MyStr :> String; datatype MyBool :> Boolean; datatype MyRat :> Rational;\n")
	for _, typ := range types {
		if typ.composed != "" {
			fmt.Fprintf(&src, "datatype %s %s;\n", typ.name, typ.composed)
		}
		fmt.Fprintf(&src, "struct H_%[1]s { feature n : %[1]s; }\n", typ.name)
	}
	const header = 2
	firstRow := header + strings.Count(src.String()[strings.Index(src.String(), "\n")+1:], "\n") - 1
	for _, typ := range types {
		for i, literal := range literals {
			fmt.Fprintf(&src, "feature f_%[1]s_%[2]d : %[1]s = %[3]s;\nfeature c_%[1]s_%[2]d = new H_%[1]s(%[3]s);\n", typ.name, i, literal)
		}
	}
	src.WriteString("}\n")
	text := src.String()
	got := make([][]byte, len(types))
	for i := range got {
		got[i] = []byte(strings.Repeat(".", 2*len(literals)))
	}
	for _, d := range analyzeAll(t, "literal.kerml", text) {
		row := strings.Count(text[:d.Span.Offset], "\n") - firstRow
		if row < 0 || row >= len(types)*2*len(literals) {
			t.Errorf("diagnostic outside the table: %s", d.Message)
			continue
		}
		verdict := &got[row/(2*len(literals))][row%(2*len(literals))]
		switch {
		case d.Severity == diag.SeverityError:
			*verdict = 'e'
		case *verdict == '.':
			*verdict = 'w'
		}
	}
	for i, typ := range types {
		if string(got[i]) != typ.want {
			t.Errorf("%s %s: got %s, want %s", typ.name, typ.composed, got[i], typ.want)
		}
		for j := range typ.develop {
			if refusedOnDevelop, refused := typ.develop[j] == 'e', typ.want[j] == 'e'; refusedOnDevelop && !refused {
				t.Errorf("%s %s: verdict %d is refused on develop and wanted %c", typ.name, typ.composed, j, typ.want[j])
			}
		}
	}
}

// TestLiteralReadsATypeSharedByNestedIntersectionsOnce holds that a literal bound to
// intersections sharing their types at every level reads each type once, not once per path.
func TestLiteralReadsATypeSharedByNestedIntersectionsOnce(t *testing.T) {
	var src strings.Builder
	src.WriteString("package P { private import ScalarValues::*;\n" +
		"datatype L unions Real, String;\ndatatype T0 intersects L, Real;\ndatatype S0 intersects L, Real;\n")
	const levels = 12
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&src, "datatype T%[1]d intersects T%[2]d, S%[2]d;\ndatatype S%[1]d intersects T%[2]d, S%[2]d;\n", i, i-1)
	}
	fmt.Fprintf(&src, "struct H { feature n : T%[1]d; }\nfeature a : T%[1]d = 2.5;\nfeature b = new H(2.5);\n"+
		"feature c : T%[1]d = true;\nfeature d = new H(true);\n}\n", levels)
	var refused []string
	for _, d := range analyzeAll(t, "shared.kerml", src.String()) {
		if d.Severity == diag.SeverityError {
			refused = append(refused, d.Message)
		}
	}
	if len(refused) != 2 || !strings.Contains(refused[0], "Boolean") || !strings.Contains(refused[1], "Boolean") {
		t.Errorf("got errors %q, want the two Boolean values refused and the two Rational values held", refused)
	}
}

// TestLiteralIsRefusedByADifferenceSubtractingItsType holds that a difference refuses a literal
// whose type it subtracts, though the difference or an intersection of it specializes a scalar.
func TestLiteralIsRefusedByADifferenceSubtractingItsType(t *testing.T) {
	const src = `package P { private import ScalarValues::*;
datatype DRR :> Real differences Real, Rational;
datatype J :> Real intersects DRR, Real;
datatype DRI :> Real differences Real, Integer;
struct HD { feature n : DRR; } struct HJ { feature n : J; } struct HI { feature n : DRI; }
feature a : DRR = 2.5;
feature b = new HD(2.5);
feature c : J = 2.5;
feature d = new HJ(2.5);
feature e : DRI = 3;
feature f = new HI(3);
feature g : DRI = 2.5;
feature h = new HI(2.5);
}
`
	refused := map[int]bool{}
	for _, d := range analyzeAll(t, "subtracted.kerml", src) {
		if d.Severity == diag.SeverityError {
			refused[strings.Count(src[:d.Span.Offset], "\n")+1] = true
		}
	}
	for line := 6; line <= 13; line++ {
		if want := line <= 11; refused[line] != want {
			t.Errorf("line %d: refused %t, want %t", line, refused[line], want)
		}
	}
}

// TestLiteralIsRefusedByADifferenceOfATypeWithItself holds that a difference subtracting its own
// first type holds no literal (KerML 1.1 §7.3.2.7), while one subtracting another type still does.
func TestLiteralIsRefusedByADifferenceOfATypeWithItself(t *testing.T) {
	const src = `package P { private import ScalarValues::*;
datatype D1 differences Real, Real; datatype D2 differences Integer, Integer;
datatype D13 differences String, String; datatype UIS unions Integer, String;
datatype DU differences UIS, UIS; datatype SD :> D2; datatype UD unions D1, Boolean;
datatype MyStr :> String; datatype DR differences Real, MyStr;
struct H1 { feature n : D1; } struct H2 { feature n : D2; } struct H13 { feature n : D13; }
struct HU { feature n : DU; } struct HS { feature n : SD; } struct HD { feature n : UD; }
struct HR { feature n : DR; }
feature a = new H1(2.5);
feature b = new H2(3);
feature c = new H13("s");
feature d = new HU(3);
feature e = new HS(3);
feature f = new HD(2.5);
feature g : D1 = 2.5;
feature h : DU = 3;
feature i = new HD(true);
feature j = new HR(2.5);
}
`
	refused := map[int]bool{}
	for _, d := range analyzeAll(t, "itself.kerml", src) {
		if d.Severity == diag.SeverityError {
			refused[strings.Count(src[:d.Span.Offset], "\n")+1] = true
		}
	}
	for line := 9; line <= 18; line++ {
		if want := line <= 16; refused[line] != want {
			t.Errorf("line %d: refused %t, want %t", line, refused[line], want)
		}
	}
}
