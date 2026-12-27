// Package corpussubset answers, for the tests that sweep every model under
// examples/, whether OPENSYSML_CORPUS_SUBSET makes this run iterate a file.
package corpussubset

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
)

// EnvVar selects the subset of examples/ a sweep iterates.
const EnvVar = "OPENSYSML_CORPUS_SUBSET"

// ConstructCover names the committed subset that covers every syntactic
// construct the whole corpus exhibits, recorded by TestConstructCover.
const ConstructCover = "construct-cover"

// ListPath is the subset list, relative to the repository root: one sorted
// examples/-relative path per line, # lines being comments.
const ListPath = "tests/corpus/testdata/construct_cover.txt"

// Subset is the set of examples/ files a sweep iterates.
type Subset struct {
	name  string
	files map[string]bool
	seen  *tally // what a test's sweep asked about, for the scope Must announces
}

// tally records which examples/ files a sweep kept and which it left out.
type tally struct {
	mu            sync.Mutex
	kept, omitted map[string]bool
}

func (t *tally) record(rel string, kept bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if kept {
		t.kept[rel] = true
		delete(t.omitted, rel)
	} else if !t.kept[rel] {
		t.omitted[rel] = true
	}
}

// Load reads OPENSYSML_CORPUS_SUBSET and, for the construct-cover subset, the
// committed list under repoRoot. An unset variable selects the whole corpus.
func Load(repoRoot string) (Subset, error) {
	name := os.Getenv(EnvVar)
	switch name {
	case "":
		return Subset{}, nil
	case ConstructCover:
		files, err := ReadList(filepath.Join(repoRoot, filepath.FromSlash(ListPath)))
		if err != nil {
			return Subset{}, fmt.Errorf("%s=%s: %w", EnvVar, name, err)
		}
		set := make(map[string]bool, len(files))
		for _, f := range files {
			set[f] = true
		}
		return Subset{name: name, files: set}, nil
	default:
		return Subset{}, fmt.Errorf("%s=%q: unknown subset; unset it for the whole corpus or set %q", EnvVar, name, ConstructCover)
	}
}

// TB is the part of testing.TB that Must needs.
type TB interface {
	Helper()
	Name() string
	Cleanup(func())
	Logf(format string, args ...any)
	Fatalf(format string, args ...any)
}

// Must is Load for a test, failing it when the variable is unusable. A test that sweeps
// a subset announces its scope, on stderr and in its log, when it ends.
func Must(tb TB, repoRoot string) Subset {
	tb.Helper()
	s, err := Load(repoRoot)
	if err != nil {
		tb.Fatalf("%v", err)
	}
	if !s.Whole() {
		s.seen = &tally{kept: map[string]bool{}, omitted: map[string]bool{}}
		tb.Cleanup(func() {
			scope := s.scope(tb.Name())
			fmt.Fprintf(os.Stderr, "\n!!! %s\n\n", scope)
			tb.Logf("%s", scope)
		})
	}
	return s
}

// scope says how much of examples/ the test read.
func (s Subset) scope(test string) string {
	s.seen.mu.Lock()
	defer s.seen.mu.Unlock()
	kept, omitted := len(s.seen.kept), len(s.seen.omitted)
	return fmt.Sprintf("CORPUS SUBSET: %s read %d of the %d examples/ files it sweeps under %s=%s, leaving %d unchecked; "+
		"unset the variable to check them all", test, kept, kept+omitted, EnvVar, s.name, omitted)
}

// Whole reports whether every file of the corpus is iterated.
func (s Subset) Whole() bool { return s.name == "" }

// Name is the value of OPENSYSML_CORPUS_SUBSET this subset was loaded from.
func (s Subset) Name() string { return s.name }

// Wants reports whether the examples/-relative, slash-separated path rel is
// iterated. Under the whole corpus every path is.
func (s Subset) Wants(rel string) bool {
	if s.Whole() {
		return true
	}
	rel = filepath.ToSlash(rel)
	s.seen.record(rel, s.files[rel])
	return s.files[rel]
}

// WantsPath is Wants for a path under examplesDir, however either is spelt.
// A path outside examplesDir is not part of the corpus and is always iterated.
func (s Subset) WantsPath(examplesDir, path string) bool {
	if s.Whole() {
		return true
	}
	rel, inside := relative(examplesDir, path)
	return !inside || s.Wants(rel)
}

// relative is path relative to examplesDir, and whether it lies inside it.
func relative(examplesDir, path string) (string, bool) {
	rel, err := filepath.Rel(examplesDir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// WantsAny reports whether any of paths is iterated: a sweep whose unit is a
// directory of models iterates the whole directory when one of its files is listed.
func (s Subset) WantsAny(examplesDir string, paths []string) bool {
	if s.Whole() {
		return true
	}
	wanted := slices.ContainsFunc(paths, func(p string) bool {
		rel, inside := relative(examplesDir, p)
		return !inside || s.files[rel]
	})
	for _, p := range paths {
		if rel, inside := relative(examplesDir, p); inside {
			s.seen.record(rel, wanted)
		}
	}
	return wanted
}

// Filter keeps the examples/-relative paths of rel this subset iterates, in order.
func (s Subset) Filter(rel []string) []string {
	if s.Whole() {
		return rel
	}
	kept := make([]string, 0, len(s.files))
	for _, r := range rel {
		if s.Wants(r) {
			kept = append(kept, r)
		}
	}
	return kept
}

// FilterPaths keeps the paths this subset iterates, in order: those under
// examplesDir that are listed, and every path outside it.
func (s Subset) FilterPaths(examplesDir string, paths []string) []string {
	if s.Whole() {
		return paths
	}
	kept := make([]string, 0, len(paths))
	for _, p := range paths {
		if s.WantsPath(examplesDir, p) {
			kept = append(kept, p)
		}
	}
	return kept
}

// Recording is the error a recorder flag fails with under a subset: an
// expectation recorded from a partial sweep would drop every unvisited file.
func (s Subset) Recording(flag string) error {
	if s.Whole() {
		return nil
	}
	return fmt.Errorf("refusing %s under %s=%s: an expectation is recorded over the whole corpus, so unset the variable", flag, EnvVar, s.name)
}

// ReadList reads a subset list: one examples/-relative path per line, blank
// lines and # comments skipped. It is an error for the list to be unsorted or empty.
func ReadList(path string) ([]string, error) {
	f, err := os.Open(path) // #nosec G304 -- a committed testdata file
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var files []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		files = append(files, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s lists no files", path)
	}
	if !sort.StringsAreSorted(files) {
		return nil, fmt.Errorf("%s is not sorted; re-record it", path)
	}
	return files, nil
}
