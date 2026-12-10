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
// column "E" is an error develop gave for a value the type holds, which this rule takes.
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
		{"D_Real_MyStr", "differences Real, MyStr", "weweeeee", "weweeeee"},
		{"D_MyInt_MyStr", "differences MyInt, MyStr", "eeeeeeee", "weeeeeee"},
		{"D_LI_MyStr", "differences I_Int_Real, MyStr", "eeweeeee", "weweeeee"},
		{"D_Real_I", "differences Real, I_MyInt_MyReal", "weweeeee", "weweeeee"},
		{"D_U_MyStr", "differences U_I_Str, MyStr", "eeeeweee", "eeeeweee"},
		{"S_D_I_MyStr", ":> D_I_MyStr", "eeeeeeee", "eeeeeeee"},
		{"I_U_U", "intersects U_U_MyInt, U_I_Str", "eeeew.ee", "eeeewEee"},
		{"I_U_U_rev", "intersects U_I_Str, U_U_MyInt", "eeeew.ee", "eeeewEee"},
		{"I_U_Real", "intersects U_I_Str, Real", "eeeeeeee", "eeeeeeee"},
		{"I_UR_Real", "intersects U_I_Real, Real", "..w.eeee", "wEwEeeee"},
		{"I_D_Real", "intersects D_Real_MyStr, Real", ".eweeeee", "weweeeee"},
		{"I_D_MyInt", "intersects D_Real_MyStr, MyInt", "eeeeeeee", "weeeeeee"},
		{"CA", "unions CB, I_MyInt_MyReal", "eeeeeeee", "eeeeweee"},
		{"CB", "unions CA, MyStr", "eeeeeeee", "eeeeweee"},
		{"CC", "intersects CD, MyInt", "eeeeeeee", "eeeeeeee"},
		{"CD", "intersects CC, MyInt", "eeeeeeee", "eeeeeeee"},
		{"CE", "unions CF, Real", "w.w.eeee", "wEwEweee"},
		{"CF", "unions CE, MyStr", "w.w.eeee", "wEwEweee"},
		{"CG", "intersects CH, Real", "eeeeeeee", "eeeeeeee"},
		{"CH", "unions CG, MyStr", "eeeeeeee", "eeeeweee"},
		{"CI", "differences CJ, MyStr", "eeeeeeee", "eeeeeeee"},
		{"CJ", "unions CI, I_MyInt_MyReal", "eeeeeeee", "eeeeeeee"},
		{"X_Int", ":> Integer unions I_MyInt_MyReal, String", "ee..eeee", "ee..eeee"},
		{"X_Real", ":> Real unions I_MyInt_MyReal, Rational", "..w.eeee", "..w.eeee"},
	}
	literals := []string{"2.5", "3", `"s"`, "true"}
	var src strings.Builder
	src.WriteString("package P { private import ScalarValues::*;\n" +
		"datatype MyInt :> Integer; datatype MyInt2 :> Integer; datatype MyReal :> Real; datatype MyReal2 :> Real; datatype MyStr :> String;\n")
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
