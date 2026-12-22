package passes

import (
	"testing"

	catalogue "github.com/Open-MBEE/OpenSysML/internal/check/codes"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

func TestInvocationAmbiguityCatalogueMatchesBlockingTie(t *testing.T) {
	diags := libraryDiags(t, `package P {
		private import ScalarValues::*;
		part def A { calc def pick { in x : Integer; in y : Real; return : Integer = 1; } }
		part def B { calc def pick { in x : Real; in y : Integer; return : Integer = 2; } }
		part def C :> A, B { attribute tied = pick(1, 2); }
	}`)
	requireCatalogueSeverity(t, diags, "invocation-ambiguous")
}

func TestSuccessionCycleCatalogueMatchesValidation(t *testing.T) {
	diags := constraintDiags(t, `
		part def Base { action a; action b; first a then b; }
		part def Derived :> Base { action :>> a; action :>> b; first b then a; }
	`)
	requireCatalogueSeverity(t, diags, "succession-order-cycle")
}

func requireCatalogueSeverity(t *testing.T, diags []diag.Diagnostic, code string) {
	t.Helper()
	entry, kind, ok := catalogue.Lookup(code)
	if !ok {
		t.Fatalf("%s is not catalogued", code)
	}
	found := only(diags, code)
	if len(found) == 0 {
		t.Fatalf("no %s diagnostic in %v", code, diags)
	}
	for _, d := range found {
		if want := d.Severity.String(); entry.MemberSeverity(kind) != want {
			t.Errorf("%s catalogue severity = %q, want %q", code, entry.MemberSeverity(kind), want)
		}
	}
}
