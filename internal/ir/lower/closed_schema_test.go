package lower

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/birschema"
)

// publishedEnum is the closed set the published schema states for one member of a record.
func publishedEnum(t *testing.T, def, member string) []string {
	t.Helper()
	raw, err := os.ReadFile(birschema.SchemaPath())
	if err != nil {
		t.Fatalf("the reference publishes no schema: %v", err)
	}
	var schema struct {
		Defs map[string]struct {
			Properties map[string]struct {
				Enum []string `json:"enum"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	return schema.Defs[def].Properties[member].Enum
}

// The published schema enumerates exactly the words lowering writes for each closed set.
func TestPublishedSchemaEnumeratesLoweringsWords(t *testing.T) {
	var nodeKinds []string
	for kind := program.NodeKind(0); !strings.HasPrefix(kind.String(), "NodeKind("); kind++ {
		nodeKinds = append(nodeKinds, kind.String())
	}
	sets := []struct {
		def, member string
		want        []string
	}{
		{"expr", "kind", exprKindNames[:]},
		{"node", "kind", nodeKinds},
		{"node", "form", nodeForms[FormOther+1:]},
		{"objectFlow", "kind", []string{flowKindStreaming, flowKindSuccession}},
		{"feature", "direction", []string{ast.DirIn.String(), ast.DirOut.String(), ast.DirInOut.String()}},
		{"traits", "direction", []string{ast.DirIn.String(), ast.DirOut.String(), ast.DirInOut.String()}},
		{"statement", "loop", []string{ast.LoopWhile.String(), ast.LoopUntil.String(), ast.LoopFor.String()}},
		{"statement", "effect", []string{EffectPerform.String(), EffectAccept.String(), EffectTerminate.String(), EffectStart.String()}},
		{"statement", "terminates", terminateTargets[:]},
	}
	for _, set := range sets {
		if got := publishedEnum(t, set.def, set.member); !reflect.DeepEqual(got, set.want) {
			t.Errorf("%s.%s enumerates %q, lowering writes %q", set.def, set.member, got, set.want)
		}
	}
}
