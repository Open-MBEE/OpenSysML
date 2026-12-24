//go:build sysml_re || sysml_nov1

package main

import "github.com/Open-MBEE/OpenSysML/internal/translate/convert"

// runMigrateExit answers -migrate in a build made without the migration; the
// flag itself is refused before this is reached (omittedUse).
func runMigrateExit([]string) int { return fail(convert.ErrMigrationNotLinked) }

// withdrawMigrationSidecars removes nothing: this build writes no migration report or results.
func withdrawMigrationSidecars([]string) error { return nil }

// projectIDMisuse finds nothing wrong: this build registers no -project-id to misuse.
func projectIDMisuse() string { return "" }
