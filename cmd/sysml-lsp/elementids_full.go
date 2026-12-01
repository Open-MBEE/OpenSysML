//go:build !sysml_lsp_core

package main

// Queries report the elementId the conversion writes. The lean language server
// keeps no document or query rendering, so the registration would only link the
// conversion and execution stack.
import _ "github.com/Open-MBEE/OpenSysML/internal/doc/queryexec/elementids"
