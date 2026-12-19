//go:build !wasm && !sysml_lsp_core

package lsp

import (
	"github.com/Open-MBEE/OpenSysML/internal/doc/docpdf"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
)

// documentDrawer draws a Markdown document's DOT diagrams through Graphviz.
func documentDrawer() docrender.DiagramDrawer { return docpdf.Graphviz{} }
