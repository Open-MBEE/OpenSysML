//go:build race

package corpus

// raceBuild reports whether the tests run under the race detector, under which
// TestExamplesProjectReadBack leaves out the one directory too large for it.
const raceBuild = true
