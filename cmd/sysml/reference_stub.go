//go:build sysml_re || sysml_noreference

package main

// refuseBesideReference refuses nothing: this build has no reference question to ask.
func refuseBesideReference() (int, bool) { return 0, false }

// answerReference answers nothing: this build carries no reference, and its flags are refused.
func answerReference([]string) (int, bool) { return 0, false }
