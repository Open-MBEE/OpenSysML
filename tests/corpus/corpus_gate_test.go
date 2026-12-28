// Package corpus holds the gates over the pinned OMG corpora and the RDF round
// trip of every model under examples/.
package corpus

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/corpussubset"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

// One mechanism for the four pinned OMG model roots, two policies: training is
// asserted clean, the other three ratchet per file (docs/project/pilot-corpora.md).

// corpusRoot is one model root of a gate: a repository-relative directory and
// the scope of the diagnostics counted in it.
type corpusRoot struct {
	name       string // label in log lines and, for multi-root gates, expectation paths
	dir        string
	errorsOnly bool // count error diagnostics only, ignoring lower severities
	sysmlOnly  bool // walk .sysml files only, ignoring .kerml
}

// corpusGate is the shared mechanism behind an OMG corpus gate: which roots it
// covers, where its expectations live, and how it announces an absent corpus.
type corpusGate struct {
	name       string
	roots      []corpusRoot
	expected   string
	requireEnv string // set in CI, where an absent corpus fails instead of skipping
	absent     string // "The OMG training corpus is absent, so ..."
	fetch      string // "Fetch it with ./scripts/download-training-examples.sh and re-run"
	runPattern string
	skipHint   string
}

var trainingGate = corpusGate{
	name: "training",
	roots: []corpusRoot{{
		name:       "training",
		dir:        "../../examples/sysml-v2-training",
		errorsOnly: true,
		sysmlOnly:  true,
	}},
	expected:   "testdata/training_examples_expected.txt",
	requireEnv: "OPENSYSML_REQUIRE_TRAINING_CORPUS",
	absent:     "The OMG training corpus is absent, so this run proves nothing about it.",
	fetch:      "Fetch it with ./scripts/download-training-examples.sh and re-run",
	runPattern: "TestTrainingExamples",
	skipHint:   "training examples not downloaded (run ./scripts/download-training-examples.sh)",
}

var pilotCorporaGate = corpusGate{
	name: "pilot-corpora",
	roots: []corpusRoot{
		{name: "kerml-examples", dir: "../../examples/pilot-corpora/kerml-examples"},
		{name: "sysml-examples", dir: "../../examples/pilot-corpora/sysml-examples"},
		{name: "sysml-validation", dir: "../../examples/pilot-corpora/sysml-validation"},
	},
	expected:   "testdata/pilot_corpora_expected.txt",
	requireEnv: "OPENSYSML_REQUIRE_PILOT_CORPORA",
	absent:     "The OMG pilot corpora are absent, so this run proves nothing about them.",
	fetch:      "Fetch them with ./scripts/download-pilot-corpora.sh and re-run",
	runPattern: "TestPilotCorpora",
	skipHint:   "pilot corpora not downloaded (run ./scripts/download-pilot-corpora.sh)",
}

var specExamplesGate = corpusGate{
	name: "spec-examples",
	roots: []corpusRoot{
		{name: "kerml", dir: "../../examples/spec-examples/kerml"},
		{name: "sysml", dir: "../../examples/spec-examples/sysml"},
	},
	expected:   "testdata/spec_examples_expected.txt",
	requireEnv: "OPENSYSML_REQUIRE_SPEC_EXAMPLES",
	absent:     "The OMG specification examples are absent, so this run proves nothing about them.",
	fetch:      "Fetch them with ./scripts/download-spec-examples.sh and re-run",
	runPattern: "TestSpecExamples",
	skipHint:   "specification examples not extracted (run ./scripts/download-spec-examples.sh)",
}

// skip skips locally but fails when the require-env is set, so the gate cannot
// pass by skipping. The banner names what did not run and how to run it.
func (g corpusGate) skip(t *testing.T, reason string) {
	t.Helper()
	if testgate.Required(g.requireEnv) {
		t.Fatalf("%s=%s but %s: %s", g.requireEnv, testgate.Value(g.requireEnv), reason, g.skipHint)
	}
	fmt.Fprintf(os.Stderr, "\n!!! GATE NOT RUN: %s SKIPPED - %s.\n"+
		"!!! %s\n"+
		"!!! %s\n"+
		"!!!   go test -count=1 ./tests/corpus -run %s\n"+
		"!!! CI sets %s=1, where an absent corpus fails instead of skipping.\n\n",
		t.Name(), reason, g.absent, g.fetch, g.runPattern, g.requireEnv)
	t.Skip(g.skipHint)
}

// key is the path a diagnostic count is recorded under: a single-root gate needs
// no prefix, a multi-root one is qualified by its root.
func (g corpusGate) key(root corpusRoot, rel string) string {
	if len(g.roots) == 1 {
		return rel
	}
	return root.name + "/" + rel
}

// files returns each root's model files as sorted slash-separated paths relative
// to that root, so the expectations are machine-independent.
func (g corpusGate) files(t *testing.T) map[string][]string {
	t.Helper()

	roots := make(map[string][]string, len(g.roots))
	for _, root := range g.roots {
		if _, err := os.Stat(root.dir); os.IsNotExist(err) {
			g.skip(t, root.dir+" is missing")
		}

		var files []string
		err := filepath.WalkDir(root.dir, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !root.wants(path) {
				return nil
			}
			rel, err := filepath.Rel(root.dir, path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s: %v", root.dir, err)
		}
		sort.Strings(files)
		// An empty directory is a broken download or a bad cache restore, not a corpus.
		if len(files) == 0 {
			g.skip(t, root.dir+" holds no model files")
		}
		roots[root.name] = files
	}
	return roots
}

// visited keeps, per root, the files OPENSYSML_CORPUS_SUBSET iterates and their
// expectation keys: the files whose diagnostics are counted and checked.
func (g corpusGate) visited(subset corpussubset.Subset, files map[string][]string) (map[string][]string, map[string]bool) {
	kept := make(map[string][]string, len(files))
	keys := map[string]bool{}
	for _, root := range g.roots {
		for _, rel := range files[root.name] {
			if subset.WantsPath(corpusGateExamples, filepath.Join(root.dir, filepath.FromSlash(rel))) {
				kept[root.name] = append(kept[root.name], rel)
				keys[g.key(root, rel)] = true
			}
		}
	}
	return kept, keys
}

// recordedCoverage splits the recorded paths into those whose file is gone and
// the number still present that this run did not check.
func recordedCoverage(recorded []string, present, checked map[string]bool) (gone []string, unchecked int) {
	for _, path := range recorded {
		switch {
		case !present[path]:
			gone = append(gone, path)
		case !checked[path]:
			unchecked++
		}
	}
	return gone, unchecked
}

// uncheckedBanner is what a ratchet prints when a subset left recorded entries (unit: files, classes) unchecked.
func uncheckedBanner(gate string, subset corpussubset.Subset, unchecked, recorded int, unit string) string {
	return fmt.Sprintf("RATCHET INCOMPLETE: %s left %d of %d recorded %s unchecked under %s=%s; "+
		"unset the variable to check them all", gate, unchecked, recorded, unit, corpussubset.EnvVar, subset.Name())
}

// announceUnchecked makes a partial ratchet visible on stderr and in the test log;
// outside a subset an unchecked recorded entry is a failure.
func announceUnchecked(t *testing.T, gate string, subset corpussubset.Subset, unchecked, recorded int, unit string) {
	t.Helper()
	switch {
	case unchecked == 0:
	case subset.Whole():
		t.Errorf("%s: %d of %d recorded %s were not checked although no subset is selected", gate, unchecked, recorded, unit)
	default:
		banner := uncheckedBanner(gate, subset, unchecked, recorded, unit)
		fmt.Fprintf(os.Stderr, "\n!!! %s\n\n", banner)
		t.Log(banner)
	}
}

// checkRecorded fails on a recorded file that is gone from its root and announces
// the recorded files the subset leaves unchecked.
func (g corpusGate) checkRecorded(t *testing.T, subset corpussubset.Subset, files map[string][]string, visitedKeys map[string]bool, want map[string]int, regenerate string) {
	t.Helper()
	present := map[string]bool{}
	for _, root := range g.roots {
		for _, rel := range files[root.name] {
			present[g.key(root, rel)] = true
		}
	}
	gone, unchecked := recordedCoverage(sortedKeys(want), present, visitedKeys)
	for _, path := range gone {
		t.Errorf("%s: recorded %d diagnostic(s) but the file is gone; "+
			"re-download the pinned corpus or regenerate with %s", path, want[path], regenerate)
	}
	announceUnchecked(t, t.Name(), subset, unchecked, len(want), "files")
}

// corpusGateExamples is the examples/ directory the subset list is relative to.
const corpusGateExamples = "../../examples"

// wants reports whether a file belongs to this root's counted set.
func (r corpusRoot) wants(path string) bool {
	switch source.KindOf(path) {
	case source.KindSysML:
		return true
	case source.KindKerML:
		return !r.sysmlOnly
	default:
		return false
	}
}

// counts loads every root and returns the number of diagnostics per recorded
// path, logging each file's messages; a nil keys counts every file.
func (g corpusGate) counts(t *testing.T, files map[string][]string, keys map[string]bool) map[string]int {
	t.Helper()

	got := make(map[string]int)
	for _, root := range g.roots {
		for _, batch := range languageBatches(files[root.name]) {
			for key, count := range g.batchCounts(t, root, batch, keys) {
				got[key] = count
			}
		}
	}
	return got
}

// batchCounts loads one language batch of a root and counts the diagnostics of its
// files in keys. Every file is opened before any is diagnosed: the corpora import across files.
func (g corpusGate) batchCounts(t *testing.T, root corpusRoot, files []string, keys map[string]bool) map[string]int {
	t.Helper()

	got := make(map[string]int, len(files))
	ws := model.NewWorkspace()
	current := ""
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic while loading %s/%s: %v", root.name, current, r)
		}
	}()
	for _, rel := range files {
		current = rel
		content, err := os.ReadFile(filepath.Join(root.dir, rel))
		if err != nil {
			t.Fatalf("read %s/%s: %v", root.name, rel, err)
		}
		ws.Open(rel, content, 1)
	}

	for _, rel := range files {
		if keys != nil && !keys[g.key(root, rel)] {
			continue
		}
		current = rel

		var messages []string
		for _, d := range ws.Diagnostics(rel) {
			if root.errorsOnly && d.Severity != diag.SeverityError {
				continue
			}
			messages = append(messages, d.Severity.String()+": "+d.Message)
		}
		if len(messages) > 0 {
			got[g.key(root, rel)] = len(messages)
			t.Logf("%s/%s: %s", root.name, rel, strings.Join(messages, "; "))
		}
	}
	return got
}

// languageBatches splits a root's files into one batch per language, SysML first:
// as in tools/referee/diff, KerML and SysML files must not share a workspace.
func languageBatches(files []string) [][]string {
	var sysml, kerml []string
	for _, rel := range files {
		if source.KindOf(rel) == source.KindKerML {
			kerml = append(kerml, rel)
			continue
		}
		sysml = append(sysml, rel)
	}
	var batches [][]string
	for _, batch := range [][]string{sysml, kerml} {
		if len(batch) > 0 {
			batches = append(batches, batch)
		}
	}
	return batches
}

// readExpected returns the recorded size of each root and the expected
// diagnostic count per recorded path. Lines are "<count>\t<path>"; blank and
// #-prefixed lines are comments, and a root's size is "# files: <n>" for a
// single-root gate and "# files: <root> <n>" otherwise.
func (g corpusGate) readExpected(t *testing.T) (map[string]int, map[string]int) {
	t.Helper()

	content, err := os.ReadFile(g.expected)
	if err != nil {
		t.Fatalf("read %s: %v", g.expected, err)
	}
	totals, want, err := g.parseExpected(string(content))
	if err != nil {
		t.Fatal(err)
	}
	return totals, want
}

func (g corpusGate) parseExpected(content string) (totals, want map[string]int, err error) {
	totals = make(map[string]int, len(g.roots))
	want = make(map[string]int)
	for i, line := range strings.Split(content, "\n") {
		line = strings.TrimRight(line, "\r")
		if rest, ok := strings.CutPrefix(line, "# files: "); ok {
			root, count, found := strings.Cut(rest, " ")
			if !found {
				if len(g.roots) > 1 {
					return nil, nil, fmt.Errorf("%s:%d: want \"# files: <root> <n>\", got %q", g.expected, i+1, line)
				}
				root, count = g.roots[0].name, rest
			}
			if _, dup := totals[root]; dup {
				return nil, nil, fmt.Errorf("%s:%d: the size of %s is recorded twice", g.expected, i+1, root)
			}
			totals[root], err = strconv.Atoi(count)
			if err != nil {
				return nil, nil, fmt.Errorf("%s:%d: bad file count: %v", g.expected, i+1, err)
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		count, path, found := strings.Cut(line, "\t")
		if !found {
			return nil, nil, fmt.Errorf("%s:%d: want \"<count>\\t<path>\", got %q", g.expected, i+1, line)
		}
		n, err := strconv.Atoi(count)
		if err != nil {
			return nil, nil, fmt.Errorf("%s:%d: bad count: %v", g.expected, i+1, err)
		}
		if _, dup := want[path]; dup {
			return nil, nil, fmt.Errorf("%s:%d: %s is recorded twice", g.expected, i+1, path)
		}
		want[path] = n
	}
	return totals, want, nil
}

func TestExpectationsRejectDuplicates(t *testing.T) {
	gate := corpusGate{expected: "expected.txt", roots: []corpusRoot{{name: "one"}, {name: "two"}}}
	for name, tc := range map[string]struct{ content, wantErr string }{
		"distinct":       {"# files: one 1\n# files: two 1\n1\tone/a.sysml\n2\ttwo/a.sysml\n", ""},
		"repeated path":  {"1\tone/a.sysml\n2\tone/a.sysml\n", "expected.txt:2: one/a.sysml is recorded twice"},
		"repeated total": {"# files: one 1\n# files: one 2\n", "expected.txt:2: the size of one is recorded twice"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := gate.parseExpected(tc.content)
			if got := fmt.Sprint(err); (tc.wantErr == "" && err != nil) || (tc.wantErr != "" && got != tc.wantErr) {
				t.Errorf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

// checkRootSizes fails when a root holds a different number of files than the
// expectations were recorded against, so a partial download cannot pass.
func (g corpusGate) checkRootSizes(t *testing.T, files map[string][]string, totals map[string]int, regenerate string) {
	t.Helper()
	for _, root := range g.roots {
		if totals[root.name] != len(files[root.name]) {
			t.Errorf("%s holds %d model file(s), expectations were recorded against %d; "+
				"re-download the pinned corpus or regenerate with %s",
				root.name, len(files[root.name]), totals[root.name], regenerate)
		}
	}
}

// writeExpected rewrites the expectation file from the given counts, under the
// given comment header.
func (g corpusGate) writeExpected(t *testing.T, header string, files map[string][]string, got map[string]int) {
	t.Helper()

	var b strings.Builder
	b.WriteString(header)
	for _, root := range g.roots {
		if len(g.roots) == 1 {
			fmt.Fprintf(&b, "# files: %d\n", len(files[root.name]))
			continue
		}
		fmt.Fprintf(&b, "# files: %s %d\n", root.name, len(files[root.name]))
	}
	for _, path := range sortedKeys(got) {
		fmt.Fprintf(&b, "%d\t%s\n", got[path], path)
	}

	if err := os.WriteFile(g.expected, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write %s: %v", g.expected, err)
	}
}

// Restoring the persistent library cache instead of parsing the library must not
// change a diagnostic on any of the four roots: run each gate cold, then warm.
func TestCorpusGatesCacheStateIndependent(t *testing.T) {
	for _, gate := range []corpusGate{trainingGate, pilotCorporaGate, specExamplesGate} {
		t.Run(gate.name, func(t *testing.T) {
			files := gate.files(t)
			t.Setenv("XDG_CACHE_HOME", t.TempDir())

			cold := gate.counts(t, files, nil)
			warm := gate.counts(t, files, nil)

			for _, path := range sortedKeys(cold) {
				if warm[path] != cold[path] {
					t.Errorf("%s: %d diagnostic(s) on an empty cache, %d on a populated one",
						path, cold[path], warm[path])
				}
			}
			for _, path := range sortedKeys(warm) {
				if _, ok := cold[path]; !ok {
					t.Errorf("%s: clean on an empty cache, %d diagnostic(s) on a populated one",
						path, warm[path])
				}
			}
		})
	}
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
