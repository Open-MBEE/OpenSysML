//go:build sysml_re || sysml_novalidateall

package main

import "github.com/Open-MBEE/OpenSysML/internal/frontend/repl"

// validateAllVerdicts validates nothing: this build declares no -validate-all to ask for it.
func validateAllVerdicts(*repl.Session, string) []repl.Verdict { return nil }
