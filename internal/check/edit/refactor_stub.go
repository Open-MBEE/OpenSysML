//go:build sysml_re || sysml_norewrite

package edit

// RefactoringsLinked reports whether this build links extracting and inlining a definition.
const RefactoringsLinked = false

func (m Model) refactorSplices(i int, _ Operation) ([]splice, error) {
	return nil, &Error{Failure: FailureIllegalKind, OperationIndex: i,
		Message: "extracting and inlining definitions is not available in this build (built without rewrite)"}
}
