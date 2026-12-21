//go:build sysml_re || sysml_novalidateall

package repl

import "errors"

func validateAllLinked() bool { return false }

func (s *Session) doValidateAll([]string) ([]string, bool, error) {
	return nil, false, errors.New("%validate-all is not available in this build (built without validateall)")
}
