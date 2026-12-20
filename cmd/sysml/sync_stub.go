//go:build sysml_re || sysml_nosync

package main

import (
	"errors"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// syncTokenEnv is unnamed: the help leaves the section naming it out.
const syncTokenEnv = ""

var errSyncNotLinked = errors.New("a repository branch is not available in this build (built without sync)")

func runSyncDiff([]string) int { return fail(errSyncNotLinked) }

func runSyncApply([]string) int { return fail(errSyncNotLinked) }

// convertBranch refuses a conversion either side of which names a repository.
func convertBranch(input string, _ convert.Format) (int, bool, error) {
	if namesRepository(input) || namesRepository(outputPath) {
		return 0, true, errSyncNotLinked
	}
	return 0, false, nil
}

// pushStatePath names no sync state: this build pushes to no branch.
func pushStatePath(string) string { return "" }

// migrateBranch refuses a migration either side of which names a repository.
func migrateBranch(input string, _ convert.Format, _ producer) (int, bool, error) {
	if namesRepository(input) || namesRepository(outputPath) {
		return 0, true, errSyncNotLinked
	}
	return 0, false, nil
}

// branchURL refuses a path naming a repository; any other is a file.
func branchURL(path string) (string, bool, error) {
	if namesRepository(path) {
		return "", false, errSyncNotLinked
	}
	return "", false, nil
}

func namesRepository(path string) bool {
	scheme, _, ok := strings.Cut(path, "://")
	return ok && slices.Contains([]string{"flexo", "http", "https"}, scheme)
}

// pushLibrary refuses to publish the library: no repository is linked.
func pushLibrary(*rdf.Graph, convert.Format, int) (int, error) { return 0, errSyncNotLinked }
