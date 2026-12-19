package grpc

import (
	"os"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/gobuild"
)

// testBuilds holds the commands this package's tests build and drive as processes.
var testBuilds = gobuild.Scratch{Pattern: "frontend-grpc-builds"}

// TestMain removes the directory the commands under test were built into; the draw.io
// exports the tests edit are the grid's on every host.
func TestMain(m *testing.M) {
	if err := os.Setenv("OPENSYSML_DOT", "no-such-dot"); err != nil {
		panic(err)
	}
	testBuilds.Main(m)
}
