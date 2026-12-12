package grpc

import (
	"fmt"
	"strings"
	"testing"
)

// TestRenderedLibraryElementIDsReadBack draws each top-level package of the bundled libraries,
// everything under it exposed, and reads the element id of every node, port and edge back
// through GetElementProperties: the ids of library elements, implied ones included.
func TestRenderedLibraryElementIDsReadBack(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	closeAtEnd(t, srv)
	_, bare := parseContent(t, srv, "package P;\n")
	var model strings.Builder
	var views, packages []string
	model.WriteString("package LibrarySweep {\n")
	for _, doc := range bare.Index.Documents() {
		if !bare.Index.IsLibraryDocument(doc) {
			continue
		}
		for _, top := range bare.Index.DocumentRoot(doc).AllMembers() {
			if !top.Named() {
				continue
			}
			views = append(views, fmt.Sprintf("LibrarySweep::v%d", len(views)))
			packages = append(packages, bare.Index.GetFQN(top))
			fmt.Fprintf(&model, "\tview v%d { expose %s::**; }\n", len(views)-1, bare.Index.GetFQN(top))
		}
	}
	model.WriteString("}\n")
	if len(views) == 0 {
		t.Fatal("no library package to draw")
	}
	parsed, _ := parseContent(t, srv, model.String())
	sweep := newRenderedIDSweep(srv)
	t.Run("views", func(t *testing.T) {
		for i, v := range views {
			t.Run(packages[i], func(t *testing.T) {
				t.Parallel()
				sweep.render(parsed.ModelHash, packages[i], v)
			})
		}
	})
	sweep.report(t)
}
