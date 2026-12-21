//go:build !sysml_re && !sysml_novalidateall

package main

import (
	"flag"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

func init() {
	validateAllFeature.link(func(fs *flag.FlagSet) {
		fs.Var(&modelChecks.validateAll, "validate-all", "Check every assertion about each usage a package declares and the objects it holds, as -validate=<object> does for one, or with -validate-all=<name> about the named usage or those a named package declares, and exit: a usage nothing is asserted about is passed over, a failed assertion exits 1 and an undecided one 2 (repeatable)")
	})
}

// validateAllVerdicts validates every usage the target names, or the model declares.
func validateAllVerdicts(sess *repl.Session, target string) []repl.Verdict {
	return sess.ValidateModel(target)
}
