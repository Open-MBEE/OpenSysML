package hygiene

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The race shards are named in five places that must agree: scripts/race-shard.sh, the Makefile
// (test-shard, RACE_*, COVERAGE_SHARDS), the CircleCI shard arrays and the PR workflow's matrices.

const (
	raceRuntimeDir = "../../internal/exec/runtime"
	raceExportDir  = "../../tests/export"
	raceCorpusDir  = "../../tests/corpus"
	raceModelDir   = "../../tests/model"
	raceTranslate  = "../../internal/translate/export"
	raceCLIDir     = "../../cmd/sysml"
	raceGRPCDir    = "../../internal/frontend/grpc"

	// The go-race-test node that runs the reads of internal/frontend/grpc, its library sweep first.
	circleGRPCReadsNode = "grpc-reads"
	// The go-race-test entry that runs tests/grpc, the grpc shard's other package.
	circleGRPCTestsNode = "grpc-tests"
	// The coverage shard that runs one package of the rest shard, which that shard drops;
	// the go-race-test entry of the same name splits the rest shard the same way.
	coverageRestLSP = "rest-lsp"
)

var (
	shardScriptList    = regexp.MustCompile(`(?m)^shards='([^']+)'$`)
	sweepScriptList    = regexp.MustCompile(`(?m)^sweeps='([^']+)'$`)
	makefileCorpus     = regexp.MustCompile(`(?m)^RACE_RUNTIME_CORPUS := (.+)$`)
	makefileExport     = regexp.MustCompile(`(?m)^RACE_EXPORT_CORPUS := (.+)$`)
	circleExport       = regexp.MustCompile(`(?m)^\s*exportcorpus='([^']+)'$`)
	makefileLibrary    = regexp.MustCompile(`(?m)^RACE_EXPORT_LIBRARY := (.+)$`)
	circleLibrary      = regexp.MustCompile(`(?m)^\s*exportlibrary='([^']+)'$`)
	makefileExamples   = regexp.MustCompile(`(?m)^RACE_EXPORT_EXAMPLES := (.+)$`)
	circleExamples     = regexp.MustCompile(`(?m)^\s*exportexamples='([^']+)'$`)
	makefileSweep      = regexp.MustCompile(`(?m)^RACE_CORPUS_SWEEP := (.+)$`)
	circleSweep        = regexp.MustCompile(`(?m)^\s*corpussweep='([^']+)'$`)
	makefileCommitted  = regexp.MustCompile(`(?m)^RACE_CORPUS_SWEEP_COMMITTED := (.+)$`)
	circleCommitted    = regexp.MustCompile(`(?m)^\s*sweepcommitted='([^']+)'$`)
	makefileCorpora    = regexp.MustCompile(`(?m)^RACE_CORPUS_SWEEP_CORPORA := (.+)$`)
	circleCorpora      = regexp.MustCompile(`(?m)^\s*sweepcorpora='([^']+)'$`)
	sweepPartTests     = regexp.MustCompile(`^TestExamplesSweep`)
	makefileGraph      = regexp.MustCompile(`(?m)^RACE_GRAPH_CORPORA := (.+)$`)
	circleGraph        = regexp.MustCompile(`(?m)^\s*graphcorpora='([^']+)'$`)
	makefileStructure  = regexp.MustCompile(`(?m)^RACE_TRANSLATE_STRUCTURE := (.+)$`)
	circleStructure    = regexp.MustCompile(`(?m)^\s*translatestructure='([^']+)'$`)
	makefileCoverage   = regexp.MustCompile(`(?m)^COVERAGE_SHARDS := (.+)$`)
	circleShardArrays  = regexp.MustCompile(`(?m)^\s*shards=\(([^)]+)\)$`)
	circleSweepJob     = regexp.MustCompile(`(?m)^\s*sweep_shards=\(([^)]+)\)$`)
	shardArrayEntry    = regexp.MustCompile(`"([^"]*)"|(\S+)`)
	circleParallelism  = regexp.MustCompile(`(?m)^  (go-race-test|go-race-sweep|go-coverage):\n(?:    .*\n)*?    parallelism: (\d+)$`)
	circleCorpus       = regexp.MustCompile(`(?m)^\s*corpus='([^']+)'$`)
	makefileExplore    = regexp.MustCompile(`(?m)^RACE_RUNTIME_EXPLORATION := (.+)$`)
	circleExplore      = regexp.MustCompile(`(?m)^\s*exploration='([^']+)'$`)
	circleGRPCLibrary  = regexp.MustCompile(`(?m)^\s*grpclibrary='([^']+)'$`)
	circleGRPCReads    = regexp.MustCompile(`(?m)^\s*grpcreads='([^']+)'$`)
	makefileGRPCReads  = regexp.MustCompile(`(?m)^COVERAGE_GRPC_READS := (.+)$`)
	circleRobustness   = regexp.MustCompile(`(?m)^\s*robustness='([^']+)'$`)
	workflowShards     = regexp.MustCompile(`go_shards=\[([^\]]+)\]`)
	workflowQuoted     = regexp.MustCompile(`"([^"]+)"`)
	workflowQuickGroup = regexp.MustCompile(`\s+`)
)

func firstSubmatch(t *testing.T, re *regexp.Regexp, text, what string) string {
	t.Helper()
	m := re.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("%s: no match for %s", what, re)
	}
	return m[1]
}

// raceShards are the shard names scripts/race-shard.sh accepts, in its order.
func raceShards(t *testing.T) []string {
	t.Helper()
	return strings.Split(firstSubmatch(t, shardScriptList, readRepoFile(t, "scripts/race-shard.sh"), "scripts/race-shard.sh"), "|")
}

// TestCircleCIShardArraysMatchTheRaceShards: each CircleCI job dispatches one shard per
// node from an array that must list the shards (race) or COVERAGE_SHARDS (coverage) in
// the Makefile's sense, with parallelism equal to the array's length.
func TestCircleCIShardArraysMatchTheRaceShards(t *testing.T) {
	shards := raceShards(t)
	config := readRepoFile(t, ".circleci/config.yml")
	makefile := readRepoFile(t, "Makefile")

	arrays := circleShardArrays.FindAllStringSubmatch(config, -1)
	if len(arrays) != 2 {
		t.Fatalf(".circleci/config.yml: expected the race and coverage shard arrays, found %d", len(arrays))
	}
	raceNodes := shardArrayEntries(arrays[0][1])
	coverage := strings.Fields(arrays[1][1])

	// A race node runs one shard, or the shards of one quoted entry in turn; with the sweep job's
	// shards they run every shard once, in whatever order. grpc-reads, grpc-tests and rest-lsp are no shards but entries of this job.
	sweepNodes := strings.Fields(firstSubmatch(t, circleSweepJob, config, ".circleci/config.yml go-race-sweep"))
	race := slices.Clone(sweepNodes)
	for _, node := range raceNodes {
		for _, entry := range strings.Fields(node) {
			if entry != circleGRPCReadsNode && entry != circleGRPCTestsNode && entry != coverageRestLSP {
				race = append(race, entry)
			}
		}
	}
	slices.Sort(race)
	if !slices.Equal(race, slices.Sorted(slices.Values(shards))) {
		t.Errorf("race job nodes %q and the sweep job run shards %v, scripts/race-shard.sh %v", raceNodes, race, shards)
	}
	// The coverage job runs one node per race shard, then its own splits of the runtime, cli, grpc and rest shards.
	wantCoverage := append(slices.Clone(shards), "runtime-robustness", "cli-exploration", "cli-render", "grpc-reads", coverageRestLSP)
	if !slices.Equal(coverage, wantCoverage) {
		t.Errorf("coverage job shards %v, want the race shards and coverage's own five %v", coverage, wantCoverage)
	}
	makeCoverage := strings.Fields(firstSubmatch(t, makefileCoverage, makefile, "Makefile COVERAGE_SHARDS"))
	if !slices.Equal(coverage, makeCoverage) {
		t.Errorf("coverage job shards %v, Makefile COVERAGE_SHARDS %v", coverage, makeCoverage)
	}
	// A by-test-name shard and the package shard it is cut from each select their tests in
	// make coverage-shard; without that both would write the whole package's profile.
	for _, shard := range coverage {
		if !isCorpusShard(shard) || shard == coverageRestLSP {
			continue
		}
		for _, s := range []string{shard, strings.SplitN(shard, "-", 2)[0]} {
			if !strings.Contains(makefile, "\nCOVERAGE_SELECT_"+s+" = ") {
				t.Errorf("coverage shard %s: the Makefile has no COVERAGE_SELECT_%s", shard, s)
			}
		}
	}

	parallelism := map[string]string{}
	for _, m := range circleParallelism.FindAllStringSubmatch(config, -1) {
		parallelism[m[1]] = m[2]
	}
	if got, want := parallelism["go-race-test"], len(raceNodes); got != itoa(want) {
		t.Errorf("go-race-test parallelism %q, its shard array has %d entries", got, want)
	}
	if got, want := parallelism["go-race-sweep"], len(sweepNodes); got != itoa(want) {
		t.Errorf("go-race-sweep parallelism %q, its shard array has %d entries", got, want)
	}
	if got, want := parallelism["go-coverage"], len(coverage); got != itoa(want) {
		t.Errorf("go-coverage parallelism %q, its shard array has %d entries", got, want)
	}
}

// shardArrayEntries splits the body of a bash array literal into its entries: words, and
// double-quoted strings (which may hold several words) as one entry each.
func shardArrayEntries(body string) []string {
	var entries []string
	for _, m := range shardArrayEntry.FindAllStringSubmatch(body, -1) {
		if m[1] != "" {
			entries = append(entries, m[1])
		} else {
			entries = append(entries, m[2])
		}
	}
	return entries
}

// isCorpusShard says whether a shard is a by-test-name part of another shard's package
// (runtime-corpus, export-corpus, corpus-sweep-corpora, ...): the hyphenated names.
func isCorpusShard(shard string) bool { return strings.Contains(shard, "-") }

// TestPRWorkflowMatricesCoverTheRaceShards excludes shards run outside the Go matrix.
func TestPRWorkflowMatricesCoverTheRaceShards(t *testing.T) {
	shards := raceShards(t)
	workflow := readRepoFile(t, ".github/workflows/pr.yml")
	matrices := workflowShards.FindAllStringSubmatch(workflow, -1)
	if len(matrices) != 2 {
		t.Fatalf(".github/workflows/pr.yml: expected the full and quick go_shards, found %d", len(matrices))
	}
	quoted := func(list string) []string {
		var out []string
		for _, m := range workflowQuoted.FindAllStringSubmatch(list, -1) {
			out = append(out, m[1])
		}
		return out
	}
	var full []string
	for _, group := range quoted(matrices[0][1]) {
		full = append(full, workflowQuickGroup.Split(strings.TrimSpace(group), -1)...)
	}
	wantFull := slices.DeleteFunc(slices.Clone(shards), func(s string) bool {
		return s == "tools" || s == "translate-structure"
	})
	if !slices.Equal(full, wantFull) {
		t.Errorf("full tier go_shards %v, want race shards not run outside the matrix %v", full, wantFull)
	}

	var quick []string
	for _, group := range quoted(matrices[1][1]) {
		quick = append(quick, workflowQuickGroup.Split(strings.TrimSpace(group), -1)...)
	}
	slices.Sort(quick)
	wantQuick := slices.Sorted(slices.Values(append(slices.Clone(wantFull), "translate-structure")))
	if !slices.Equal(quick, wantQuick) {
		t.Errorf("quick tier groups name %v, want each matrix shard and translate-structure once %v", quick, wantQuick)
	}
}

func TestPRWorkflowRunsTheStructureDifferentialBeforeMerge(t *testing.T) {
	workflow, _ := loadPRWorkflow(t)
	step := prWorkflowStep(t, workflow, "static-and-integrity", "Run the structure differential gate")
	if step.If != "needs.changes.outputs.tier != 'quick'" {
		t.Errorf("structure differential must run on queue and full tiers, got if: %s", step.If)
	}
	if !strings.Contains(step.Run, "go test -count=1 -v ./internal/translate/export -run 'TestSymbolStructureMatchesGraphStructure$'") {
		t.Errorf("structure differential must run race-free in the static gate, got: %s", step.Run)
	}
}

// TestRuntimeCorpusPatternPartitionsTheRuntimeTests: the runtime and runtime-corpus
// shards are internal/exec/runtime run with -skip and -run over one pattern, which the
// Makefile and the CircleCI job each spell out. The two must be the same, every name
// the pattern lists must be a test of the package (a renamed test would silently
// leave the corpus shard smaller), and each test must fall to exactly one shard.
func TestRuntimeCorpusPatternPartitionsTheRuntimeTests(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	corpus, tests := corpusPatternPartitions(t, "RACE_RUNTIME_CORPUS", makefileCorpus, circleCorpus, "corpus=", raceRuntimeDir, 100)

	// The corpus shard runs the exploration suite as its own process (race memory is per
	// process); its pattern must name one real test that the corpus pattern also matches.
	exploration := strings.ReplaceAll(firstSubmatch(t, makefileExplore, makefile, "Makefile RACE_RUNTIME_EXPLORATION"), "$$", "$")
	if circle := firstSubmatch(t, circleExplore, readRepoFile(t, ".circleci/config.yml"), ".circleci/config.yml exploration="); circle != exploration {
		t.Errorf(".circleci/config.yml exploration pattern %q, Makefile RACE_RUNTIME_EXPLORATION %q", circle, exploration)
	}
	name := strings.TrimSuffix(strings.TrimPrefix(exploration, "^"), "$")
	if "^"+name+"$" != exploration || !slices.Contains(tests, name) {
		t.Fatalf("RACE_RUNTIME_EXPLORATION %q is not an anchored name of one test of %s", exploration, raceRuntimeDir)
	}
	if !corpus.MatchString(name) {
		t.Errorf("RACE_RUNTIME_EXPLORATION names %s, which RACE_RUNTIME_CORPUS does not match", name)
	}
}

// TestExportCorpusPatternsPartitionTheExportTests: the four export shards are tests/export split the
// same way by the three RACE_EXPORT_* patterns, of which no test may match more than one.
func TestExportCorpusPatternsPartitionTheExportTests(t *testing.T) {
	corpus, tests := corpusPatternPartitions(t, "RACE_EXPORT_CORPUS", makefileExport, circleExport, "exportcorpus=", raceExportDir, 50)
	library, _ := corpusPatternPartitions(t, "RACE_EXPORT_LIBRARY", makefileLibrary, circleLibrary, "exportlibrary=", raceExportDir, 50)
	examples, _ := corpusPatternPartitions(t, "RACE_EXPORT_EXAMPLES", makefileExamples, circleExamples, "exportexamples=", raceExportDir, 50)
	for _, name := range tests {
		matches := 0
		for _, pattern := range []*regexp.Regexp{corpus, library, examples} {
			if pattern.MatchString(name) {
				matches++
			}
		}
		if matches > 1 {
			t.Errorf("%s falls to %d by-name export shards", name, matches)
		}
	}
}

// TestCorpusPatternsPartitionTheCorpusTests: RACE_CORPUS_SWEEP splits tests/corpus into the corpus shard and the sweep
// tests, which the two part patterns divide one each; TestSweepPartsPartitionTheExamples there holds the models.
func TestCorpusPatternsPartitionTheCorpusTests(t *testing.T) {
	sweep, tests := corpusPatternPartitions(t, "RACE_CORPUS_SWEEP", makefileSweep, circleSweep, "corpussweep=", raceCorpusDir, 10)
	committed, _ := corpusPatternPartitions(t, "RACE_CORPUS_SWEEP_COMMITTED", makefileCommitted, circleCommitted, "sweepcommitted=", raceCorpusDir, 10)
	corpora, _ := corpusPatternPartitions(t, "RACE_CORPUS_SWEEP_CORPORA", makefileCorpora, circleCorpora, "sweepcorpora=", raceCorpusDir, 10)
	swept := 0
	for _, name := range tests {
		parts := 0
		for _, pattern := range []*regexp.Regexp{committed, corpora} {
			if pattern.MatchString(name) {
				parts++
			}
		}
		// A sweep test no part runs would run nowhere (the corpus shard skips it); one both run, twice.
		if want := btoi(sweep.MatchString(name)); parts != want {
			t.Errorf("%s falls to %d corpus-sweep shards, want %d", name, parts, want)
		}
		// A sweep part declared in tests/corpus and missing from RACE_CORPUS_SWEEP would run under -race in the corpus shard.
		if sweepPartTests.MatchString(name) != sweep.MatchString(name) {
			t.Errorf("%s: a sweep part and RACE_CORPUS_SWEEP must be the same tests", name)
		}
		swept += parts
	}
	if swept != 2 {
		t.Errorf("the corpus-sweep shards run %d tests, want one each", swept)
	}
	if !slices.Contains(tests, "TestSweepPartsPartitionTheExamples") {
		t.Errorf("%s has no TestSweepPartsPartitionTheExamples, which holds the parts to one sweep of every model", raceCorpusDir)
	}
	makefile := readRepoFile(t, "Makefile")
	for shard, variable := range map[string]string{"corpus-sweep-committed": "RACE_CORPUS_SWEEP_COMMITTED", "corpus-sweep-corpora": "RACE_CORPUS_SWEEP_CORPORA"} {
		for _, selection := range []string{"SHARD_SELECT_", "COVERAGE_SELECT_"} {
			if want := "\n" + selection + shard + " = -run '$(" + variable + ")'"; !strings.Contains(makefile, want) {
				t.Errorf("Makefile: %s%s does not run $(%s)", selection, shard, variable)
			}
		}
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestGraphPatternPartitionsTheModelTests: the graph and graph-corpora shards are
// tests/model split the same way by RACE_GRAPH_CORPORA.
func TestGraphPatternPartitionsTheModelTests(t *testing.T) {
	corpusPatternPartitions(t, "RACE_GRAPH_CORPORA", makefileGraph, circleGraph, "graphcorpora=", raceModelDir, 20)
}

// TestStructurePatternPartitionsTheTranslateTests: the translate and translate-structure shards
// are internal/translate/export split the same way by RACE_TRANSLATE_STRUCTURE.
func TestStructurePatternPartitionsTheTranslateTests(t *testing.T) {
	corpusPatternPartitions(t, "RACE_TRANSLATE_STRUCTURE", makefileStructure, circleStructure, "translatestructure=", raceTranslate, 20)
	if !strings.Contains(readRepoFile(t, "Makefile"), "\nSHARD_SELECT_translate-structure = -run '$(RACE_TRANSLATE_STRUCTURE)'\n") {
		t.Error("make translate-structure must run the structure differential without a skip filter")
	}
}

func TestQueueStructureShardRunsRaceFreeOverTheWholeCorpus(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	if !strings.Contains(makefile, "translate-structure:*) $(MAKE) --no-print-directory test-shard SHARD=$$shard TEST_SHARD_RACE= ") {
		t.Error("make test-queue must run translate-structure without -race or a corpus subset")
	}
}

// TestGRPCShardRunsOnThreeNodes: CircleCI splits internal/frontend/grpc by -run and -skip over the coverage job's reads
// pattern, the reads node running the library sweep, one test of that package, as a process of its own first; tests/grpc,
// the shard's other package, runs whole after another node's shard.
func TestGRPCShardRunsOnThreeNodes(t *testing.T) {
	config := readRepoFile(t, ".circleci/config.yml")
	pattern := firstSubmatch(t, circleGRPCLibrary, config, ".circleci/config.yml grpclibrary=")
	name := strings.TrimSuffix(strings.TrimPrefix(pattern, "^"), "$")
	if "^"+name+"$" != pattern || !slices.Contains(topLevelTests(t, raceGRPCDir), name) {
		t.Fatalf("grpclibrary %q is not an anchored name of one test of %s", pattern, raceGRPCDir)
	}
	reads := firstSubmatch(t, circleGRPCReads, config, ".circleci/config.yml grpcreads=")
	if want := firstSubmatch(t, makefileGRPCReads, readRepoFile(t, "Makefile"), "Makefile COVERAGE_GRPC_READS"); reads != want {
		t.Errorf(".circleci/config.yml grpcreads %q, Makefile COVERAGE_GRPC_READS %q", reads, want)
	}
	if selected, err := regexp.Compile(reads); err != nil || !selected.MatchString(name) {
		t.Errorf("grpcreads %q does not select the library sweep %s, which the grpc node would then run too (%v)", reads, name, err)
	}
	nodes := shardArrayEntries(firstSubmatch(t, circleShardArrays, config, ".circleci/config.yml go-race-test shards="))
	var entries []string
	for _, node := range nodes {
		entries = append(entries, strings.Fields(node)...)
	}
	for _, entry := range []string{"grpc", circleGRPCReadsNode, circleGRPCTestsNode} {
		if n := len(slices.DeleteFunc(slices.Clone(entries), func(e string) bool { return e != entry })); n != 1 {
			t.Errorf("go-race-test nodes %q run %s %d times, want once", nodes, entry, n)
		}
	}
	for _, entry := range []string{circleGRPCReadsNode, circleGRPCTestsNode} {
		if slices.Contains(raceShards(t), entry) {
			t.Errorf("scripts/race-shard.sh names %s, which is a CircleCI entry of the grpc shard, not a shard", entry)
		}
	}
	script := readRepoFile(t, "scripts/race-shard.sh")
	for _, want := range []string{
		"grpc_tests=\"$module/tests/grpc\"\n",
		"grpc_frontend=\"$module/internal/frontend/grpc\"\n",
		"  grpc)\n    printf '%s\\n' \"$grpc_tests\" \"$grpc_frontend\"\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("scripts/race-shard.sh: expected %q, the two packages the three nodes name themselves", want)
		}
	}
	for _, want := range []string{
		`grpc) GOGC=25 go test -json -race -pgo=off -timeout 55m -parallel 4 -skip "$grpcreads" ./internal/frontend/grpc | stream ;;`,
		`GOGC=25 go test -json -race -pgo=off -timeout 55m -parallel 2 -run "$grpclibrary" ./internal/frontend/grpc | stream`,
		`GOGC=25 go test -json -race -pgo=off -timeout 55m -parallel 4 -run "$grpcreads" -skip "$grpclibrary" ./internal/frontend/grpc | stream`,
		circleGRPCTestsNode + `) GOGC=25 go test -json -race -pgo=off -timeout 55m -parallel 4 ./tests/grpc | stream ;;`,
		circleGRPCReadsNode + `|` + circleGRPCTestsNode + `) pkgs=$(scripts/race-shard.sh grpc) ;;`,
	} {
		if strings.Count(config, want) != 1 {
			t.Errorf(".circleci/config.yml: expected one line %q", want)
		}
	}
}

// TestRuntimeRaceNodeBoundsItsMemory: CircleCI gives every go-race-test process a soft heap ceiling under its class's
// 8 GB and runs the runtime shard as two processes, the robustness suite then the rest, split by the pattern coverage splits it by;
// the corpus shard, which converts examples/self-model as one model, collects at GOGC=25, there and in make test-shard under -race.
func TestRuntimeRaceNodeBoundsItsMemory(t *testing.T) {
	config := readRepoFile(t, ".circleci/config.yml")
	makefile := readRepoFile(t, "Makefile")
	for _, want := range []string{
		"\nSHARD_RACE_ENV_corpus := GOGC=25\n",
		"\nSHARD_RACE_ENV = $(if $(TEST_SHARD_RACE),$(SHARD_RACE_ENV_$(SHARD)))\n",
		"&& $(SHARD_RACE_ENV) go test $(SHARD_SELECT) -v $(TEST_SHARD_RACE) ",
	} {
		if strings.Count(makefile, want) != 1 {
			t.Errorf("Makefile: expected once %q", want)
		}
	}
	robustness := firstSubmatch(t, regexp.MustCompile(`(?m)^COVERAGE_RUNTIME_ROBUSTNESS := (.+)$`), readRepoFile(t, "Makefile"), "Makefile COVERAGE_RUNTIME_ROBUSTNESS")
	if circle := firstSubmatch(t, circleRobustness, config, ".circleci/config.yml robustness="); circle != robustness {
		t.Errorf(".circleci/config.yml robustness pattern %q, Makefile COVERAGE_RUNTIME_ROBUSTNESS %q", circle, robustness)
	}
	_, job, found := strings.Cut(config, "\n  go-race-test:\n")
	if job, _, _ = strings.Cut(job, "\n  go-race-sweep:\n"); !found {
		t.Fatal(".circleci/config.yml: no go-race-test job")
	}
	for _, want := range []string{
		"\n            GOMEMLIMIT: 6GiB\n",
		"\n" + `              corpus) GOGC=25 go test -json -race -pgo=off -timeout 30m -skip "$corpussweep" $pkgs | stream ;;` + "\n",
		"\n              runtime)\n" +
			`                go test -json -race -pgo=off -timeout 30m -run "$robustness" $pkgs | stream` + "\n" +
			`                go test -json -race -pgo=off -timeout 30m -skip "$corpus|$robustness" $pkgs | stream` + "\n" +
			"                ;;\n",
	} {
		if strings.Count(job, want) != 1 {
			t.Errorf(".circleci/config.yml go-race-test: expected once %q", want)
		}
	}
}

// TestCoverageOwnShardsPartitionTheirRaceShards: runtime-robustness, cli-exploration, cli-render and grpc-reads are a race shard's packages
// run with -run over a pattern its shard skips, which must leave tests on each side and none to a second by-name shard.
func TestCoverageOwnShardsPartitionTheirRaceShards(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	runtimeCorpus := regexp.MustCompile(strings.ReplaceAll(firstSubmatch(t, makefileCorpus, makefile, "Makefile RACE_RUNTIME_CORPUS"), "$$", "$"))
	cliExploration := regexp.MustCompile(firstSubmatch(t, regexp.MustCompile(`(?m)^COVERAGE_CLI_EXPLORATION := (.+)$`), makefile, "Makefile COVERAGE_CLI_EXPLORATION"))
	cliRender := regexp.MustCompile(firstSubmatch(t, regexp.MustCompile(`(?m)^COVERAGE_CLI_RENDER := (.+)$`), makefile, "Makefile COVERAGE_CLI_RENDER"))
	for _, own := range []struct {
		shard, of, variable, skip, dir string
		others                         *regexp.Regexp
	}{
		{"runtime-robustness", "runtime", "COVERAGE_RUNTIME_ROBUSTNESS", "$(RACE_RUNTIME_CORPUS)|$(COVERAGE_RUNTIME_ROBUSTNESS)", raceRuntimeDir, runtimeCorpus},
		{"cli-exploration", "cli", "COVERAGE_CLI_EXPLORATION", "$(COVERAGE_CLI_EXPLORATION)|$(COVERAGE_CLI_RENDER)", raceCLIDir, cliRender},
		{"cli-render", "cli", "COVERAGE_CLI_RENDER", "$(COVERAGE_CLI_EXPLORATION)|$(COVERAGE_CLI_RENDER)", raceCLIDir, cliExploration},
		{"grpc-reads", "grpc", "COVERAGE_GRPC_READS", "$(COVERAGE_GRPC_READS)", raceGRPCDir, nil},
	} {
		for _, want := range []string{
			"\nCOVERAGE_SELECT_" + own.of + " = -skip '" + own.skip + "'\n",
			"\nCOVERAGE_SELECT_" + own.shard + " = -run '$(" + own.variable + ")'\n",
			"\nCOVERAGE_SHARD_PACKAGES_" + own.shard + " := " + own.of + "\n",
		} {
			if !strings.Contains(makefile, want) {
				t.Errorf("Makefile: no %q", strings.TrimSpace(want))
			}
		}
		definition := regexp.MustCompile(`(?m)^` + own.variable + ` := (.+)$`)
		pattern := firstSubmatch(t, definition, makefile, "Makefile "+own.variable)
		if !strings.HasPrefix(pattern, "^Test") {
			t.Fatalf("%s %q is not anchored at a test name's start", own.variable, pattern)
		}
		selected, err := regexp.Compile(pattern)
		if err != nil {
			t.Fatalf("%s %q: %v", own.variable, pattern, err)
		}
		tests := topLevelTests(t, own.dir)
		matched := 0
		for _, name := range tests {
			if !selected.MatchString(name) {
				continue
			}
			matched++
			if own.others != nil && own.others.MatchString(name) {
				t.Errorf("%s falls to %s and to another by-name shard of %s", name, own.shard, own.of)
			}
		}
		if matched == 0 || matched == len(tests) {
			t.Errorf("%s matches %d of %s's %d tests, so one of the two shards runs none", own.variable, matched, own.dir, len(tests))
		}
	}
}

// corpusPatternPartitions checks one by-test-name split: the Makefile variable and the
// CircleCI job spell the same anchored pattern, every name it lists is a test of dir, and
// it matches exactly the tests it names, so -run and -skip over it partition the package.
func corpusPatternPartitions(t *testing.T, variable string, makefileRe, circleRe *regexp.Regexp, circleWhat, dir string, minTests int) (*regexp.Regexp, []string) {
	t.Helper()
	pattern := strings.ReplaceAll(firstSubmatch(t, makefileRe, readRepoFile(t, "Makefile"), "Makefile "+variable), "$$", "$")
	circles := circleRe.FindAllStringSubmatch(readRepoFile(t, ".circleci/config.yml"), -1)
	if len(circles) == 0 {
		t.Fatalf(".circleci/config.yml: no %s", circleWhat)
	}
	for _, m := range circles {
		if m[1] != pattern {
			t.Errorf(".circleci/config.yml %s pattern %q, Makefile %s %q", circleWhat, m[1], variable, pattern)
		}
	}
	if !strings.HasPrefix(pattern, "^") || !strings.HasSuffix(pattern, "$") {
		t.Fatalf("%s %q is not anchored, so it could match more tests than it names", variable, pattern)
	}
	corpus, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatalf("%s %q: %v", variable, pattern, err)
	}

	tests := topLevelTests(t, dir)
	if len(tests) < minTests {
		t.Fatalf("found only %d top-level tests under %s", len(tests), dir)
	}
	named := []string{strings.TrimSuffix(strings.TrimPrefix(pattern, "^"), "$")}
	if group := named[0]; strings.HasPrefix(group, "Test(") && strings.HasSuffix(group, ")") {
		named = nil
		for _, name := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(group, "Test("), ")"), "|") {
			named = append(named, "Test"+name)
		}
	}
	for _, name := range named {
		if !slices.Contains(tests, name) {
			t.Errorf("%s names %s, which is not a test of %s", variable, name, dir)
		}
	}
	var matched int
	for _, name := range tests {
		// go test -run and -skip apply the pattern to the top-level name; a test matched by
		// -run is the corpus shard's, every other the package shard's, so the shards partition.
		if corpus.MatchString(name) {
			matched++
			if !slices.Contains(named, name) {
				t.Errorf("%s matches %s, which it does not name", variable, name)
			}
		}
	}
	if matched != len(named) {
		t.Errorf("%s matches %d tests, names %d", variable, matched, len(named))
	}
	return corpus, tests
}

// topLevelTests lists the Test functions declared in the package directory's test files.
func topLevelTests(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	fset := token.NewFileSet()
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, entry.Name()), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") && len(fn.Name.Name) > 4 {
				names = append(names, fn.Name.Name)
			}
		}
	}
	slices.Sort(names)
	return names
}

func itoa(n int) string { return strconv.Itoa(n) }

// TestSweepShardsAreByNameRaceShards: the examples/ sweeps `scripts/race-shard.sh --sweeps` names
// are by-test-name race shards (the queue tier runs them race-free), and make test-queue reads that list.
func TestSweepShardsAreByNameRaceShards(t *testing.T) {
	shards := raceShards(t)
	sweeps := strings.Fields(firstSubmatch(t, sweepScriptList, readRepoFile(t, "scripts/race-shard.sh"), "scripts/race-shard.sh sweeps="))
	if len(sweeps) == 0 {
		t.Fatal("scripts/race-shard.sh names no sweep shards")
	}
	for _, sweep := range sweeps {
		if !slices.Contains(shards, sweep) {
			t.Errorf("sweep shard %s is not a race shard %v", sweep, shards)
		}
		if !isCorpusShard(sweep) {
			t.Errorf("sweep shard %s is a whole package, so the queue tier would run its race-prone tests without -race", sweep)
		}
	}
	makefile := readRepoFile(t, "Makefile")
	if !strings.Contains(makefile, "scripts/race-shard.sh --sweeps") {
		t.Error("Makefile test-queue does not read the sweep shards from scripts/race-shard.sh --sweeps")
	}
	if !strings.Contains(makefile, "OPENSYSML_CORPUS_SUBSET=construct-cover $(MAKE) --no-print-directory test-shard SHARD=$$shard TEST_SHARD_RACE=") {
		t.Error("Makefile test-queue does not run a sweep shard race-free over the construct-cover subset")
	}
}

// TestCoverageRestLSPPartitionsTheRestShard: rest-lsp keeps the one package of the rest shard that rest drops,
// a package of the module that scripts/race-shard.sh leaves to rest, so every package runs on one node.
func TestCoverageRestLSPPartitionsTheRestShard(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	for _, want := range []string{
		"\nCOVERAGE_SHARD_PACKAGES_" + coverageRestLSP + " := rest\n",
		"\nCOVERAGE_KEEP_" + coverageRestLSP + " := $(COVERAGE_REST_LSP)\n",
		"\nCOVERAGE_DROP_rest := $(COVERAGE_REST_LSP)\n",
	} {
		if !strings.Contains(makefile, want) {
			t.Errorf("Makefile: no %q", strings.TrimSpace(want))
		}
	}
	const module = "github.com/Open-MBEE/OpenSysML/"
	pkg := firstSubmatch(t, regexp.MustCompile(`(?m)^COVERAGE_REST_LSP := (.+)$`), makefile, "Makefile COVERAGE_REST_LSP")
	dir, ok := strings.CutPrefix(pkg, module)
	if !ok || len(topLevelTests(t, "../../"+dir)) == 0 {
		t.Fatalf("COVERAGE_REST_LSP %q is not a tested package of this module", pkg)
	}
	if script := readRepoFile(t, "scripts/race-shard.sh"); strings.Contains(script, "$module/"+dir+"\"") {
		t.Errorf("scripts/race-shard.sh names %s, so the rest shard does not run it", pkg)
	}
}

// TestRaceShardScriptGivesEveryPackageOneShard: the script exits 0 for every shard, whichever shard owns the package
// `go list` prints last, and each package is in exactly one, a hyphenated shard counting as part of the one it splits.
func TestRaceShardScriptGivesEveryPackageOneShard(t *testing.T) {
	const module = "github.com/Open-MBEE/OpenSysML/"
	list := exec.Command("go", "list", "./...")
	list.Dir = "../.."
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list ./...: %v", err)
	}
	packages := strings.Fields(string(out))
	// The last package is one of the internal shard, one of rest and one the script names itself.
	for _, last := range []string{"internal/syntax/ast", "tests/writethrough", "tests/wasm"} {
		t.Run(last, func(t *testing.T) {
			at := slices.Index(packages, module+last)
			if at < 0 {
				t.Fatalf("%s is not a package of this module", last)
			}
			listed := append(slices.Delete(slices.Clone(packages), at, at+1), module+last)
			owners := raceShardOwners(t, listed)
			for _, pkg := range packages {
				if len(owners[pkg]) != 1 {
					t.Errorf("%s is in shards %v, want exactly one", pkg, owners[pkg])
				}
				delete(owners, pkg)
			}
			for pkg, shards := range owners {
				t.Errorf("shards %v name %s, which is not a package of this module", shards, pkg)
			}
		})
	}
	owners := raceShardOwners(t, packages)
	for pkg, want := range map[string]string{
		"tests/writethrough":                      "rest",
		"internal/translate/interop/writethrough": "internal",
	} {
		if got := owners[module+pkg]; !slices.Equal(got, []string{want}) {
			t.Errorf("%s is in shards %v, want %s", pkg, got, want)
		}
	}
}

// raceShardOwners runs scripts/race-shard.sh for every shard, with a `go` that lists packages in the given order,
// and returns the shards naming each package, a hyphenated shard under the name of the one it splits.
func raceShardOwners(t *testing.T, packages []string) map[string][]string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "packages"), []byte(strings.Join(packages, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stub := "#!/bin/sh\nexec cat \"$(dirname \"$0\")/packages\"\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(stub), 0o755); err != nil { // #nosec G306 -- the stub must be executable
		t.Fatal(err)
	}
	owners := map[string][]string{}
	for _, shard := range raceShards(t) {
		cmd := exec.Command("bash", "scripts/race-shard.sh", shard) // #nosec G204 -- a script of this repository
		cmd.Dir = "../.."
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.Output()
		if err != nil {
			t.Errorf("scripts/race-shard.sh %s: %v", shard, err)
		}
		named := strings.Fields(string(out))
		if len(named) == 0 {
			t.Errorf("scripts/race-shard.sh %s names no package", shard)
		}
		whole, _, _ := strings.Cut(shard, "-")
		for _, pkg := range named {
			if !slices.Contains(owners[pkg], whole) {
				owners[pkg] = append(owners[pkg], whole)
			}
		}
	}
	return owners
}

// TestRaceRestLSPPartitionsTheRestShard: CircleCI runs the rest shard on two go-race-test nodes, split by the
// package coverage splits it by: rest-lsp runs that package and rest every other, each once.
func TestRaceRestLSPPartitionsTheRestShard(t *testing.T) {
	config := readRepoFile(t, ".circleci/config.yml")
	pkg := firstSubmatch(t, regexp.MustCompile(`(?m)^\s*restlsp='([^']+)'$`), config, ".circleci/config.yml restlsp=")
	want := firstSubmatch(t, regexp.MustCompile(`(?m)^COVERAGE_REST_LSP := (.+)$`), readRepoFile(t, "Makefile"), "Makefile COVERAGE_REST_LSP")
	if pkg != want {
		t.Errorf(".circleci/config.yml restlsp %q, Makefile COVERAGE_REST_LSP %q", pkg, want)
	}
	nodes := shardArrayEntries(firstSubmatch(t, circleShardArrays, config, ".circleci/config.yml go-race-test shards="))
	var entries []string
	for _, node := range nodes {
		entries = append(entries, strings.Fields(node)...)
	}
	for _, entry := range []string{"rest", coverageRestLSP} {
		if n := len(slices.DeleteFunc(slices.Clone(entries), func(e string) bool { return e != entry })); n != 1 {
			t.Errorf("go-race-test nodes %q run %s %d times, want once", nodes, entry, n)
		}
	}
	if slices.Contains(raceShards(t), coverageRestLSP) {
		t.Errorf("scripts/race-shard.sh names %s, which is a CircleCI entry of the rest shard, not a shard", coverageRestLSP)
	}
	for _, want := range []string{
		coverageRestLSP + `) pkgs=$(scripts/race-shard.sh rest) ;;`,
		coverageRestLSP + `) go test -json -race -pgo=off -timeout 45m $(grep -Fx -- "$restlsp" \<<<"$pkgs") | stream ;;`,
		`rest) go test -json -race -pgo=off -timeout 45m $(grep -Fxv -- "$restlsp" \<<<"$pkgs") | stream ;;`,
	} {
		if strings.Count(config, want) != 1 {
			t.Errorf(".circleci/config.yml: expected one line %q", want)
		}
	}
}
