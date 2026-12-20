//go:build sysml_re || sysml_norewrite

package main

import "errors"

// A build without the group declares none of its flags, so no run asks for a rewrite.
func rewritesModel() bool { return false }

func rewriteFlags() string { return "" }

func rewriteMisuse() string { return "" }

func runRewrite([]string) error {
	return errors.New("rewriting the model files is not available in this build (built without rewrite)")
}
