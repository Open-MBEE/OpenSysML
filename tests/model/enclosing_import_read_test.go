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

// exposedAliasModel is n packages, each exposed by one view and named from
// outside it, with an alias of a package nested in each imported beside them.
func exposedAliasModel(n int) []byte {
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
	return []byte(src.String())
}

// Most names in such a model are found outside the namespace using them, whose
// imports do not hold them. It analyses promptly and cleanly.
func TestViewExposingManyAliasedPackagesAnalysesPromptly(t *testing.T) {
	const n = 120
	src := exposedAliasModel(n)
	limit := testbudget.Deadline(t, 10*time.Second)
	done := make(chan int, 1)
	go func() {
		ws := model.NewWorkspace()
		ws.Open("big.sysml", src, 1)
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

// The imports of a namespace are read once for a name they do not hold, not as
// its members and again as its imports: the second read cost half as much again.
func BenchmarkViewExposingAliasedPackages(b *testing.B) {
	for _, n := range []int{100, 300} {
		src := exposedAliasModel(n)
		b.Run(fmt.Sprintf("packages=%d", n), func(b *testing.B) {
			for b.Loop() {
				ws := model.NewWorkspace()
				ws.Open("big.sysml", src, 1)
				if count := len(ws.Diagnostics("big.sysml")); count != 0 {
					b.Fatalf("the model is valid SysML; got %d diagnostics", count)
				}
			}
		})
	}
}
