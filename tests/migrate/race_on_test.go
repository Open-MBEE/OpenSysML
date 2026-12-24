//go:build race

package migrate_test

// raceBuild reports whether the tests run under the race detector, under which
// the repeatability check covers a subset of the fixtures.
const raceBuild = true
