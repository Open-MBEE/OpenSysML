//go:build !sysml_re && !sysml_norewrite

package lsptools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefactoringsExtractAndInlineADefinition(t *testing.T) {
	f := newFixture(t)
	before := f.snapshot()
	var actions CodeActionsResult
	f.ok("code_actions", map[string]any{"path": "b.sysml", "range": Range{Start: pos(3, 10), End: pos(3, 10)}}, &actions)
	var extract *CodeAction
	for i, a := range actions.Actions {
		if a.Kind == "refactor.extract" {
			extract = &actions.Actions[i]
		}
	}
	if extract == nil || extract.Disabled != "" || len(extract.Changes) != 1 || extract.Changes[0].Path != "b.sysml" {
		t.Fatalf("code actions on myCar = %+v, want its extraction into a definition", actions.Actions)
	}
	// A definition several usages name is offered with why it is not inlined.
	f.ok("code_actions", map[string]any{"path": "a.sysml", "range": Range{Start: pos(2, 15), End: pos(2, 15)}}, &actions)
	if len(actions.Actions) == 0 || actions.Actions[len(actions.Actions)-1].Kind != "refactor.inline" || !strings.Contains(actions.Actions[len(actions.Actions)-1].Disabled, "Vehicles::Wheel is named in") {
		t.Errorf("code actions on Wheel = %+v, want the inline refused", actions.Actions)
	}
	// The document's fix-all comes with the actions of any range of it.
	write(t, f.root, "fix.sysml", "package F {\n    requirement def R {\n        attribute x : ScalarValues::Real;\n        require x > 0;\n    }\n}\n")
	f.ok("code_actions", map[string]any{"path": "fix.sysml", "range": Range{Start: pos(1, 1), End: pos(1, 1)}}, &actions)
	if n := len(actions.Actions); n == 0 || actions.Actions[n-1].Kind != "source.fixAll" || len(actions.Actions[n-1].Changes) != 1 {
		t.Errorf("code actions on fix.sysml = %+v, want its fix-all", actions.Actions)
	}
	if err := os.Remove(filepath.Join(f.root, "fix.sysml")); err != nil {
		t.Fatal(err)
	}
	f.unchanged(before)

	var res ModelEditResult
	ops := []map[string]any{{"kind": "extractDefinition", "target": "Fleet::myCar", "newName": "FleetCar"}}
	f.ok("apply_model_edit", map[string]any{"path": "b.sysml", "operations": ops, "apply": true}, &res)
	if !res.Applied || !strings.Contains(f.read("b.sysml"), "    part def FleetCar :> Car {\n        part frontLeft : Wheel;\n    }\n    part myCar : FleetCar;\n") {
		t.Fatalf("extractDefinition = %+v:\n%s", res, f.read("b.sysml"))
	}
	ops = []map[string]any{{"kind": "inlineDefinition", "target": "Fleet::FleetCar"}}
	f.ok("apply_model_edit", map[string]any{"path": "b.sysml", "operations": ops, "apply": true}, &res)
	if !res.Applied || f.read("b.sysml") != fleet {
		t.Fatalf("inlineDefinition = %+v:\n%s", res, f.read("b.sysml"))
	}
}
