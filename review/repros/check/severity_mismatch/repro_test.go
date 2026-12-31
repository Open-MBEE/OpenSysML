//go:build review_repro

package repro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/codes"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

func mismatch(t *testing.T, src, code string) string {
	t.Helper()
	idx := libs.NewModelIndex()
	idx.ExpandWildcardImports()
	sf := source.New("t.sysml", []byte(src))
	p := parser.New(sf)
	root := p.ParseFile()
	idx.AddDocument("t.sysml", root)
	idx.ExpandWildcardImports()
	entry, _, ok := codes.Lookup(code)
	if !ok {
		t.Fatalf("code %q is not registered", code)
	}
	for _, d := range passes.Analyze("t.sysml", root, nil, idx) {
		if d.Code != code {
			continue
		}
		if d.Severity.String() != entry.Severity {
			return d.Code + ": emitted " + d.Severity.String() + " but registry/documentation says " + entry.Severity
		}
	}
	t.Fatalf("analyzing the model emitted no %s diagnostic", code)
	return ""
}

func TestSuccessionOrderCycleSeverityMismatch(t *testing.T) {
	m := mismatch(t, `part def Base {
		action a;
		action b;
		first a then b;
	}
	part def Derived :> Base {
		action :>> a;
		action :>> b;
		first b then a;
	}`, "succession-order-cycle")
	t.Errorf("%s", m)
}

func TestInvocationAmbiguousSeverityMismatch(t *testing.T) {
	m := mismatch(t, `package P {
		private import ScalarValues::*;
		part def A { calc def pick { in x : Integer; in y : Real; return : Integer = 1; } }
		part def B { calc def pick { in x : Real; in y : Integer; return : Integer = 2; } }
		part def C :> A, B {
			attribute tied = pick(1, 2);
		}
	}`, "invocation-ambiguous")
	t.Errorf("%s", m)
}
