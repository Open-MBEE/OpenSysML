package hygiene

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var rawRequireRead = regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\(\s*(?:"OPENSYSML_REQUIRE_[A-Z0-9_]+"|(?i:[\w.]*requir(?:e|ed)(?:env)?|normativeSchemaEnv|pilotLibraryXMIEnv))\s*\)`)

func TestRequireVariablesUseSharedPolicy(t *testing.T) {
	for _, path := range trackedFiles(t) {
		if !strings.HasSuffix(path, ".go") || path == "tests/hygiene/require_variables_test.go" {
			continue
		}
		source, err := os.ReadFile(filepath.Join(repoRoot, path))
		if err != nil {
			t.Fatal(err)
		}
		for n, line := range strings.Split(string(source), "\n") {
			if rawRequireRead.MatchString(line) {
				t.Errorf("%s:%d reads a require variable directly; use testgate.Required or testgate.Value:\n\t%s",
					path, n+1, strings.TrimSpace(line))
			}
		}
	}
}

func TestRawRequireReadPattern(t *testing.T) {
	for line, want := range map[string]bool{
		`if os.Getenv(requireEnv) == "1" {`:                        true,
		`if os.Getenv("OPENSYSML_REQUIRE_SMT") != "1" {`:           true,
		`if os.Getenv("OPENSYSML_REQUIRE_SMT")=="true" {`:          true,
		`if os.Getenv("OPENSYSML_REQUIRE_SMT") != "" {`:            true,
		`if os.Getenv(root.requireEnv) == "" {`:                    true,
		`if _, ok := os.LookupEnv("OPENSYSML_REQUIRE_SMT"); ok {`:  true,
		`if testgate.Required(root.requireEnv) {`:                  false,
		`if os.Getenv(requirementGroupShapeEnv) != "" {`:           false,
		`if os.Getenv("OPENSYSML_CORPUS_SUBSET") == "construct" {`: false,
	} {
		if got := rawRequireRead.MatchString(line); got != want {
			t.Errorf("match(%s) = %v, want %v", line, got, want)
		}
	}
}
