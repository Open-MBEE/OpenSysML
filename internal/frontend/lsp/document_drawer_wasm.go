//go:build wasm && !sysml_lsp_core

package lsp

import "github.com/Open-MBEE/OpenSysML/internal/doc/docrender"

// unavailableDrawer stands in for Graphviz in a build that cannot start it.
type unavailableDrawer struct{}

func (unavailableDrawer) Available() bool { return false }

func (unavailableDrawer) Draw(diagrams []docrender.Diagram) ([]string, error) {
	return make([]string, len(diagrams)), nil
}

// documentDrawer reports that no diagram draw is available.
func documentDrawer() docrender.DiagramDrawer { return unavailableDrawer{} }
