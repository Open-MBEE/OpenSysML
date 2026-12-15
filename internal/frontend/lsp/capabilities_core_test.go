//go:build sysml_lsp_core

package lsp

import (
	"context"
	"testing"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// TestTheLeanServerAdvertisesNoRenderNodeShapeCapability holds the lean build to the vocabulary
// it serves: it renders nothing, so it must not advertise a rendering's node shape.
func TestTheLeanServerAdvertisesNoRenderNodeShapeCapability(t *testing.T) {
	t.Parallel()
	s := NewServer(model.NewWorkspace())
	res, err := s.Initialize(context.Background(), &protocol.InitializeParams{})
	if err != nil {
		t.Fatalf("Initialize err = %v", err)
	}
	// The constant is native-only, so the capability is named as it goes on the wire.
	const capability = "openSysmlRenderNodeShape"
	if value, ok := experimentalCaps(t, res)[capability]; ok {
		t.Errorf("%s = %#v, want it absent from the lean build", capability, value)
	}
}
