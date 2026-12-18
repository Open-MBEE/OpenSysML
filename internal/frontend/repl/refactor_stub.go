//go:build sysml_re || sysml_norewrite

package repl

import "errors"

func refactorLinked() bool { return false }

func (s *Session) doRefactor(string) ([]string, bool, error) {
	return nil, false, errors.New("%refactor is not available in this build (built without rewrite)")
}
