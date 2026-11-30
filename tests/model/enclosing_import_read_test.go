package model_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testbudget"
)

// A nested package's own import answers before a member of the package around
// it: `Mode` in Inner is the imported Modes::Mode, not System::Mode.
func TestNestedImportIsFoundBeforeAnOuterMember(t *testing.T) {
	const src = `package Model {
	package Modes {
		enum def Mode { TRACK; }
	}
	package System {
		package Inner {
			public import Modes::*;
			part def Car {
				attribute mode : Modes::Mode;
				assert constraint { mode == Mode::TRACK }
			}
		}
		part def Mode;
	}
}`
	ws := model.NewWorkspace()
	ws.Open("car.sysml", []byte(src), 1)
	if diags := ws.Diagnostics("car.sysml"); len(diags) != 0 {
		t.Fatalf("Mode::TRACK names the imported enumeration; got %v", diags)
	}
}

// A view exposing many packages, each named from outside it through imports that
// do not hold the name, with aliases of sibling-imported packages beside it,
// analyses promptly and cleanly.
func TestViewExposingManyAliasedPackagesAnalysesPromptly(t *testing.T) {
	const n = 120
	var src strings.Builder
	for i := range n {
		fmt.Fprintf(&src, "package Pk%d { part def D%d; part p%d : D%d; package In%d { part def E%d; } }\n", i, i, i, i, i, i)
	}
	src.WriteString("package Src {")
	for i := range n {
		fmt.Fprintf(&src, " public import Pk%d::*;", i)
	}
	src.WriteString(" }\npackage Al { private import Src::*;")
	for i := range n {
		fmt.Fprintf(&src, " private alias A%d for In%d; public import A%d;", i, i, i)
	}
	src.WriteString(" }\npackage V { private import Al::*; metadata def Tag; view v {")
	for i := range n {
		fmt.Fprintf(&src, " expose Pk%d::*;", i)
	}
	src.WriteString(" expose Al::*; @Tag; }")
	for i := range n {
		fmt.Fprintf(&src, " part q%d : Al::A%d::E%d;", i, i, i)
	}
	src.WriteString(" }")

	limit := testbudget.Deadline(t, 10*time.Second)
	done := make(chan int, 1)
	go func() {
		ws := model.NewWorkspace()
		ws.Open("big.sysml", []byte(src.String()), 1)
		done <- len(ws.Diagnostics("big.sysml"))
	}()
	select {
	case count := <-done:
		if count != 0 {
			t.Fatalf("the model is valid SysML; got %d diagnostics", count)
		}
	case <-time.After(limit):
		t.Fatalf("a view exposing %d packages did not analyse in %v", n, limit)
	}
}
