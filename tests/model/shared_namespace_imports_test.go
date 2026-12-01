package model_test

import (
	"fmt"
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
	inputs := []model.Input{{
		Name:    "lib.sysml",
		Content: []byte("package Lib { part def Real; part def Whole; }"),
		Version: 1,
		Kind:    source.KindOf("lib.sysml"),
	}}
	for i := range n {
		name := fmt.Sprintf("case%d.sysml", i)
		src := fmt.Sprintf("package test { private import Lib::*; private import Lib::Real; part p%d : Real; part q%d : Whole; }", i, i)
		inputs = append(inputs, model.Input{Name: name, Content: []byte(src), Version: 1, Kind: source.KindOf(name)})
	}
	limit := testbudget.Deadline(t, 20*time.Second)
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
}
