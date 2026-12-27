package runtime

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The error collect reports of several subactions whose values cannot be
// derived is that of the first by name, on every call.
func TestActionFrameCollectReportsTheFirstSubactionErrorByName(t *testing.T) {
	src := `package test {
		action run {
			action delta; action alpha; action charlie; action bravo;
			first start; then delta; then alpha; then charlie; then bravo; then done;
		}
	}`
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, src))
	sym := findSymbolByName(idx.DocumentRoot("<test>"), "run", ast.DefAction)
	if sym == nil {
		t.Fatal("action run not found")
	}
	exec, err := ctx.CreateActionExecutor(sym)
	if err != nil {
		t.Fatalf("create action executor: %v", err)
	}
	if err := exec.RunToCompletion(); err != nil {
		t.Fatalf("run: %v", err)
	}
	failing := 0
	for node, sub := range exec.root.subactions {
		name := node.Name()
		if name == "" {
			continue
		}
		failing++
		sub.perfs = &exec.performances
		sub.cells = &bodyCells{
			vars:  map[string]Value{},
			cells: map[string]*bodyCell{name: {name: name, binding: &bodyBinding{}}},
			order: []string{name},
		}
	}
	if failing < 4 {
		t.Fatalf("named subactions = %d, want the four performed", failing)
	}
	const want = "body binding alpha has no evaluation context"
	for call := range 200 {
		err := exec.root.collect("", map[string]Value{})
		if err == nil || err.Error() != want {
			t.Fatalf("call %d: error = %v, want %q", call, err, want)
		}
	}
}
