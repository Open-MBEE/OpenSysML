//go:build sysml_re || sysml_norewrite

package edit

func (m Model) refactorSplices(i int, _ Operation) ([]splice, error) {
	return nil, &Error{Failure: FailureIllegalKind, OperationIndex: i,
		Message: "extracting and inlining definitions is not available in this build (built without rewrite)"}
}
