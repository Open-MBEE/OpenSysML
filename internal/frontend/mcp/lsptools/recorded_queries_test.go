package lsptools

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const (
	motors = "package A {\n    part def Motor;\n    part def Wheel;\n}\n"
	drive  = "package B {\n    public import A::*;\n    part m : Motor;\n}\n"
)

// positional asks every tool that reads the name at a position about the
// `Motor` typing `m`, each answer as the JSON the tool gave.
func positional(t *testing.T, f *fixture) map[string]string {
	t.Helper()
	answers := map[string]string{}
	for _, tool := range []string{"hover", "definition", "references", "completion", "signature_help", "rename"} {
		args := map[string]any{"path": "b.sysml", "position": map[string]any{"line": 3, "column": 15}}
		if tool == "rename" {
			args["newName"] = "Engine"
		}
		var raw json.RawMessage
		f.ok(tool, args, &raw)
		answers[tool] = string(raw)
	}
	return answers
}

// Checking a document against its own text, or opening and closing it unchanged,
// leaves it held as its record; a position in it still answers from its tree,
// in that session and in the next one over the cache the first one filled.
func TestPositionalToolsAnswerOverADocumentHeldAsItsRecord(t *testing.T) {
	steps := map[string]func(f *fixture){
		"check_text": func(f *fixture) {
			var res CheckTextResult
			f.ok("check_text", map[string]any{"path": "b.sysml", "text": drive}, &res)
			if len(res.Diagnostics)+len(res.Elsewhere) != 0 {
				f.t.Fatalf("the file's own text reports %+v", res)
			}
		},
		"open_document and close_document": func(f *fixture) {
			f.ok("open_document", map[string]any{"path": "b.sysml", "text": drive}, nil)
			f.ok("close_document", map[string]any{"path": "b.sysml"}, nil)
		},
	}
	for name, step := range steps {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "a.sysml", motors)
			write(t, root, "b.sysml", drive)
			cache, err := libs.NewCacheIn(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			checked := filepath.Join(root, "b.sysml")

			first := newFixtureOver(t, root, model.NewWorkspace(model.WithRecordCache(cache)))
			want := positional(t, first)
			var hover HoverResult
			var def LocationsResult
			if err := json.Unmarshal([]byte(want["hover"]), &hover); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(want["definition"]), &def); err != nil {
				t.Fatal(err)
			}
			if hover.Markdown != "```sysml\npart def Motor\n```" || hover.Range == nil || *hover.Range != (Range{Start: pos(3, 14), End: pos(3, 19)}) {
				t.Fatalf("hover before the step is %s", want["hover"])
			}
			if len(def.Locations) != 1 || def.Locations[0].Path != "a.sysml" || def.Locations[0].Range != (Range{Start: pos(2, 5), End: pos(2, 20)}) {
				t.Fatalf("definition before the step is %s", want["definition"])
			}

			step(first)
			if !first.host.Workspace.Recorded(checked) {
				t.Fatal("b.sysml is not held as its record after the step: the fixture is vacuous")
			}
			same(t, "after the step", positional(t, first), want)

			second := newFixtureOver(t, root, model.NewWorkspace(model.WithRecordCache(cache)))
			if !second.host.Workspace.Recorded(checked) {
				t.Fatal("b.sysml is not held as its record by a second session: the fixture is vacuous")
			}
			same(t, "in a second session over the warm cache", positional(t, second), want)
		})
	}
}

func same(t *testing.T, when string, got, want map[string]string) {
	t.Helper()
	for tool, answer := range want {
		if got[tool] != answer {
			t.Errorf("%s %s answers\n  %s\nnot\n  %s", tool, when, got[tool], answer)
		}
	}
}
