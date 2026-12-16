package view

import (
	"os"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

// hostDot is what OPENSYSML_DOT named when the tests started.
var hostDot = os.Getenv(layout.EnvVar)

// TestMain runs the tests with no Graphviz dot to find, so that the draw.io goldens are the
// grid's on every host; a test of the layered layout asks for the host's with locateHostDot.
func TestMain(m *testing.M) {
	if err := os.Setenv(layout.EnvVar, "no-such-dot"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// locateHostDot points the test at the host's own Graphviz dot and locates it.
func locateHostDot(t *testing.T) (string, error) {
	t.Helper()
	t.Setenv(layout.EnvVar, hostDot)
	return layout.Locate()
}
