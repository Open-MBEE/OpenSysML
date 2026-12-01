//go:build !sysml_lsp_core

package main

// Queries report the elementId the conversion writes; the lean language server
// renders no query, so there the registration would only link the conversion stack.
import _ "github.com/Open-MBEE/OpenSysML/internal/doc/queryexec/elementids"
