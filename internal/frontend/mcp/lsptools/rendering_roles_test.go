package lsptools

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// render_view's roles reaches the server: shared draws the actor two cases
// have alike once, the default each case's own, and another drawing is refused.
func TestRenderViewSharesCaseRoles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "cases.sysml", `package Cases {
    part def Machine; part def User;
    use case def Start { subject machine : Machine; actor user : User; }
    use case def Stop { subject machine : Machine; actor user : User; }
}
`)
	f := newFixtureOver(t, root, model.NewWorkspace())
	var render struct {
		Artifact string `json:"artifact"`
	}
	f.ok("render_view", map[string]any{"path": "cases.sysml", "form": "text", "view": "#case:Cases"}, &render)
	if strings.Count(render.Artifact, "actor user") != 2 {
		t.Errorf("the default draws each case's actor:\n%s", render.Artifact)
	}
	f.ok("render_view", map[string]any{"path": "cases.sysml", "form": "text", "view": "#case:Cases", "roles": "shared"}, &render)
	if strings.Count(render.Artifact, "actor user") != 1 || !strings.Contains(render.Artifact, "user -- Stop") {
		t.Errorf("roles=shared draws the shared actor once with every association:\n%s", render.Artifact)
	}
	if msg := f.fails("render_view", map[string]any{"path": "cases.sysml", "view": "#case:Cases", "roles": "merged"}); !strings.Contains(msg, "merged") {
		t.Errorf("error = %q", msg)
	}
}
