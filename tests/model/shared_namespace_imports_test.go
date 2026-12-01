package model_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testbudget"
)

// A package many documents declare states every import of each of them: its
// imports are read once per expansion, not once for each import beside them.
func TestPackageDeclaredByManyDocumentsOpensPromptly(t *testing.T) {
	const n = 1200
	for _, tc := range []struct{ name, lib, imports string }{
		{"a named import", "part def Real; part def Whole;", "private import Lib::*; private import Lib::Real;"},
		// Each document adds a recursive import of its own beside an alias-led wildcard one.
		{"recursive imports", "part def Real; part def Whole; alias Also for Lib;", "private import Lib::*; private import Also::*; private import R%[1]d::**;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lib strings.Builder
			fmt.Fprintf(&lib, "package Lib { %s }\n", tc.lib)
			for i := range n {
				fmt.Fprintf(&lib, "package R%d { part def S%d; }\n", i, i)
			}
			inputs := []model.Input{{Name: "lib.sysml", Content: []byte(lib.String()), Version: 1, Kind: source.KindOf("lib.sysml")}}
			for i := range n {
				name := fmt.Sprintf("case%d.sysml", i)
				src := fmt.Sprintf("package test { "+tc.imports+" part p%[1]d : Real; part q%[1]d : Whole; }", i)
				inputs = append(inputs, model.Input{Name: name, Content: []byte(src), Version: 1, Kind: source.KindOf(name)})
			}
			limit := testbudget.Deadline(t, time.Minute)
			done := make(chan int, 1)
			go func() {
				ws := model.NewWorkspace()
				ws.OpenAll(inputs)
				done <- len(ws.Diagnostics("case0.sysml"))
			}()
			select {
			case count := <-done:
				if count != 0 {
					t.Fatalf("the model is valid SysML; got %d diagnostics", count)
				}
			case <-time.After(limit):
				t.Fatalf("a package declared by %d documents did not open in %v", n, limit)
			}
		})
	}
}
