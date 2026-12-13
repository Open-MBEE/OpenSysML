package derived

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Open-MBEE/OpenSysML/tools/oracle/baseline"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/cellmerge"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/exporter"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/repo"
	"github.com/Open-MBEE/OpenSysML/tools/referee/diff"
)

// options are the parsed command line.
type options struct {
	repo, launcher, out string
	roots               []string
	timeout             time.Duration
	update, check       bool
	requireExporter     bool
	// recordedPilot reuses the recorded pilot column though the exporter is present.
	recordedPilot bool
	restate       bool
	libraries     string
	log           io.Writer
}

// Main runs the census with the command-line arguments and returns the exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(toolName, flag.ContinueOnError)
	flags.SetOutput(stderr)
	repoFlag := flags.String("repo", "", "repository root (default: module root)")
	launcherFlag := flags.String("exporter", "", "pilot JSON exporter launcher (default: <repo>/build/pilot-json-exporter/export-json)")
	outFlag := flags.String("out", "", "output directory (default: <repo>/build/"+toolName+")")
	rootsFlag := flags.String("roots", "", "comma-separated subset of the corpus roots to measure (default: all)")
	timeoutFlag := flags.Duration("timeout", 30*time.Minute, "time allowed for the pilot's export of one root (0 means no limit)")
	updateFlag := flags.Bool("update", false, "re-record "+CommittedBaseline+" from this run")
	checkFlag := flags.Bool("check", false, "fail unless this run reproduces "+CommittedBaseline+" and no served rule is newly silent where the pilot answers")
	requireFlag := flags.Bool("require-exporter", false, "fail rather than reuse the recorded pilot column when the exporter is absent")
	restateFlag := flags.Bool("restate", false, "restate the pilotRecords digests "+CommittedBaseline+" holds in the scheme before "+cellmerge.SumScheme+", each once its recorded pilot column verifies it, and in a merge in progress state the merged digests over the ancestor restated the same way; measures nothing")
	recordedFlag := flags.Bool("recorded-pilot", false, "measure our side alone and take the pilot column "+CommittedBaseline+" records, though the exporter is present")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintf(stderr, "%s: unexpected argument %q\n", toolName, flags.Arg(0))
		return 2
	}
	root, err := repo.Choose(*repoFlag)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", toolName, err)
		return 1
	}
	opts := options{repo: root, timeout: *timeoutFlag, update: *updateFlag, check: *checkFlag, requireExporter: *requireFlag, recordedPilot: *recordedFlag, restate: *restateFlag, log: stdout}
	if opts.restate && (opts.update || opts.check || opts.requireExporter || opts.recordedPilot || *rootsFlag != "") {
		fmt.Fprintf(stderr, "%s: -restate runs alone\n", toolName)
		return 2
	}
	if opts.requireExporter && opts.recordedPilot {
		fmt.Fprintf(stderr, "%s: -require-exporter and -recorded-pilot are exclusive\n", toolName)
		return 2
	}
	if opts.update && opts.check {
		fmt.Fprintf(stderr, "%s: -update and -check are exclusive\n", toolName)
		return 2
	}
	opts.launcher = repo.Resolve(root, *launcherFlag)
	if opts.launcher == "" {
		opts.launcher = filepath.Join(root, "build", "pilot-json-exporter", "export-json")
	}
	opts.out = repo.Resolve(root, *outFlag)
	if opts.out == "" {
		opts.out = filepath.Join(root, "build", toolName)
	}
	if *rootsFlag != "" {
		if opts.check {
			fmt.Fprintf(stderr, "%s: -check compares every root; drop -roots\n", toolName)
			return 2
		}
		opts.roots = strings.Split(*rootsFlag, ",")
		for _, name := range opts.roots {
			if !slices.ContainsFunc(roots(), func(r diff.Root) bool { return r.Name == name }) {
				fmt.Fprintf(stderr, "%s: unknown root %q; the roots are %s\n", toolName, name, strings.Join(rootNames(), ", "))
				return 2
			}
		}
	}
	if opts.libraries, err = diff.LibrariesHandedOver(root); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", toolName, err)
		return 1
	}
	if err := run(opts); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", toolName, err)
		return 1
	}
	return 0
}

func run(opts options) error {
	record, inputs, err := provenance(opts.repo, opts.libraries)
	if err != nil {
		return err
	}
	committed := filepath.Join(opts.repo, filepath.FromSlash(CommittedBaseline))
	if opts.restate {
		return restate(opts, committed, record, inputs)
	}
	present, err := exporterPresent(opts)
	if err != nil {
		return err
	}
	var recorded *Report
	if present {
		if err := underDeclaredJVM(opts, record.PilotJava); err != nil {
			return err
		}
	}
	if !present {
		if recorded, err = recordedColumn(opts, committed, record, inputs); err != nil {
			return err
		}
	}
	classes := newMetaclasses()
	report := &Report{Provenance: record, inputs: inputs}
	for _, root := range roots() {
		if len(opts.roots) > 0 && !slices.Contains(opts.roots, root.Name) {
			continue
		}
		entry, err := measureRoot(opts, root, classes, present, recorded)
		if err != nil {
			return err
		}
		if entry == nil {
			continue
		}
		report.Roots = append(report.Roots, *entry)
	}
	report.finish()
	if _, err := writeReports(opts.out, report, measuredInputs(report.inputs, opts.roots), opts.log); err != nil {
		return err
	}
	if opts.update || opts.check {
		if err := refuseUnexportedRoots(report); err != nil {
			return err
		}
	}
	if opts.update {
		return recordBaseline(opts, committed, report)
	}
	if opts.check {
		return checkBaseline(committed, record, recorded, report)
	}
	return nil
}

// recordedColumn reads the pilot column the committed baseline records, for a run without the pilot
// exporter, holding an update to the provenance and the inputs that column was recorded under.
func recordedColumn(opts options, committed string, record baseline.Record, inputs []inputFile) (*Report, error) {
	recorded, err := readCommitted(committed)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if opts.update {
		if err := reusable(recorded, record, inputs); err != nil {
			return nil, err
		}
	}
	if opts.recordedPilot {
		fmt.Fprintf(opts.log, "the pilot column is the one %s records; our side alone is measured\n", CommittedBaseline)
	} else {
		fmt.Fprintf(opts.log, "pilot JSON exporter is absent at %s; the pilot column is the one %s records (run %s to re-export it)\n", opts.launcher, CommittedBaseline, exporter.ProvisionCommand)
	}
	return recorded, nil
}

// measureRoot censuses one corpus root, its pilot column exported when the exporter is present and
// taken from the recorded baseline otherwise. It is nil for a root with no files.
func measureRoot(opts options, root diff.Root, classes metaclasses, present bool, recorded *Report) (*RootReport, error) {
	files, err := diff.CollectFiles(opts.repo, root)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, nil
	}
	dir := filepath.Join(opts.repo, filepath.FromSlash(root.Dir))
	fmt.Fprintf(opts.log, "%s: %d files\n", root.Name, len(files))
	ours, err := censusRoot(dir, files)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", root.Name, err)
	}
	entry := RootReport{Name: root.Name, Dir: root.Dir, Files: len(files), Rejected: len(ours.Rejected),
		Elements: ours.Elements, Implied: ours.Implied, Rules: map[string]RuleCounts{}}
	for name, counts := range ours.Rules {
		entry.Rules[name] = RuleCounts{Ours: counts}
	}
	if present {
		pilot, err := runExporter(opts.launcher, dir, opts.libraries, files, opts.timeout, classes)
		if err != nil {
			return nil, err
		}
		entry.PilotElements, entry.PilotImplied, entry.PilotDuplicates, entry.PilotFailed = pilot.Elements, pilot.Implied, pilot.Duplicates, len(pilot.Failed)
		for name, counts := range pilot.Rules {
			row := entry.Rules[name]
			row.Pilot = counts
			entry.Rules[name] = row
		}
	} else if previous, ok := recorded.root(root.Name); ok {
		entry.PilotElements, entry.PilotImplied, entry.PilotDuplicates, entry.PilotFailed = previous.PilotElements, previous.PilotImplied, previous.PilotDuplicates, previous.PilotFailed
		if err := unrecordedRules(opts, root.Name, entry.Rules, previous.Rules); err != nil {
			return nil, err
		}
		for name, counts := range previous.Rules {
			row := entry.Rules[name]
			row.Pilot = counts.Pilot
			entry.Rules[name] = row
		}
	}
	return &entry, nil
}

// recordBaseline re-records the committed baseline and its records from the report.
func recordBaseline(opts options, committed string, report *Report) error {
	if len(opts.roots) > 0 {
		return fmt.Errorf("-update records every root; drop -roots")
	}
	head, err := committedHeader(report)
	if err != nil {
		return err
	}
	if err := baseline.Write(committed, head, opts.log); err != nil {
		return err
	}
	if err := os.WriteFile(recordsPath(committed), encodeRecords(report), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(opts.log, "recorded %s\n", recordsPath(committed))
	if err := os.WriteFile(inputsPath(committed), encodeInputs(report.inputs), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(opts.log, "recorded %s\n", inputsPath(committed))
	return nil
}

// checkBaseline holds the report to the committed baseline: the same provenance, no newly silent rule,
// and the same header and records.
func checkBaseline(committed string, record baseline.Record, recorded, report *Report) error {
	if err := baseline.CheckCommitted(committed, refreshCommand, record); err != nil {
		return err
	}
	inputs, err := readInputs(committed)
	if err != nil {
		return err
	}
	if err := inputsCurrent(inputs, report.inputs); err != nil {
		return err
	}
	if recorded == nil {
		if recorded, err = readCommitted(committed); err != nil {
			return err
		}
	}
	if err := inSumScheme(recorded); err != nil {
		return err
	}
	if newly := newlySilent(recorded, report); len(newly) > 0 {
		return fmt.Errorf("served rules answer nothing on every element where the pilot answers, and %s does not record them as silent:\n  %s",
			CommittedBaseline, strings.Join(newly, "\n  "))
	}
	head, err := committedHeader(report)
	if err != nil {
		return err
	}
	if err := baseline.Reproduces(committed, head); err != nil {
		return err
	}
	return recordsReproduce(recordsPath(committed), encodeRecords(report))
}

// underDeclaredJVM holds the export to the declared JVM: a record is written under no
// other, and a run that only compares says which JVM the pilot's column came from.
func underDeclaredJVM(opts options, declared string) error {
	jvm, err := exporter.JVM(opts.launcher)
	if err != nil {
		return err
	}
	if jvm == declared {
		return nil
	}
	if opts.update {
		return fmt.Errorf("the pilot exporter runs under Java %s and %s declares Java %s for the record: put a Java %s first on PATH and re-run",
			jvm, baseline.PinPath, declared, declared)
	}
	fmt.Fprintf(opts.log, "the pilot exporter runs under Java %s, not the Java %s %s declares; a difference in the pilot's column may be the JVM's\n",
		jvm, declared, baseline.PinPath)
	return nil
}

// restateCommand rewrites the digests of a baseline recorded before SumScheme, without the pilot.
const restateCommand = "go run -C tools ./cmd/derived-census -restate"

// reusable refuses to re-record around a pilot column recorded under an undeclared JVM, over a pin,
// bridge or input other than the checkout's, or moved since its export.
func reusable(recorded *Report, current baseline.Record, inputs []inputFile) error {
	if recorded == nil {
		return nil
	}
	if err := exportedHere(recorded, current, inputs); err != nil {
		return err
	}
	if err := inSumScheme(recorded); err != nil {
		return err
	}
	for _, root := range recorded.Roots {
		if digest := pilotRecordsDigest(root); digest != root.pilotRecords {
			return moved(root, digest)
		}
	}
	return nil
}

// exportedHere refuses a pilot column recorded under an undeclared JVM or over a pin, bridge or
// input other than the checkout's.
func exportedHere(recorded *Report, current baseline.Record, inputs []inputFile) error {
	if recorded.Provenance.PilotJava != current.PilotJava {
		return fmt.Errorf("%s holds a pilot column recorded under Java %q and %s declares Java %s: provision the exporter and re-record under that Java",
			CommittedBaseline, recorded.Provenance.PilotJava, baseline.PinPath, current.PilotJava)
	}
	if mismatches := baseline.Compare(recorded.Provenance, current); len(mismatches) > 0 {
		return fmt.Errorf("the recorded pilot column was not exported from this checkout's inputs, so it cannot be reused:\n%s",
			baseline.Explain(CommittedBaseline, refreshCommand, mismatches))
	}
	if mismatches := inputMismatches(recorded.inputs, inputs); len(mismatches) > 0 {
		return fmt.Errorf("the recorded pilot column was not exported from this checkout's inputs, so it cannot be reused:\n%s",
			baseline.Explain(CommittedInputs, refreshCommand, mismatches))
	}
	return nil
}

// moved is the refusal of a root whose pilot column is not the one its stated digest was taken over.
func moved(root RootReport, digest string) error {
	return fmt.Errorf("the recorded pilot column of %s digests to %s and %s states pilotRecords %q: a merge or an edit moved the column, which only a re-export re-records (%s with the exporter provisioned)",
		root.Name, digest, CommittedBaseline, root.pilotRecords, refreshCommand)
}

// inSumScheme refuses a baseline that states a root's digest in the scheme before SumScheme.
func inSumScheme(recorded *Report) error {
	for _, root := range recorded.Roots {
		if !strings.HasPrefix(root.pilotRecords, cellmerge.SumScheme) {
			return fmt.Errorf("%s states pilotRecords %q of %s in the scheme before %s, which no merge restates: restate it with %s before merging a branch that states the new one",
				CommittedBaseline, root.pilotRecords, root.Name, cellmerge.SumScheme, restateCommand)
		}
	}
	return nil
}

// restate rewrites each digest the baseline states in the scheme before SumScheme, once the recorded
// pilot column verifies it and was exported from the checkout's inputs; the pilot is not run.
func restate(opts options, committed string, current baseline.Record, inputs []inputFile) error {
	if theirs, merging := revision(opts.repo, "MERGE_HEAD"); merging {
		// A baseline the merge or the developer already resolved is restated as it stands.
		if unmerged, err := git(opts.repo, "ls-files", "--unmerged", "--", CommittedBaseline); err != nil {
			return err
		} else if len(unmerged) > 0 {
			return restateMerge(opts, committed, theirs)
		}
	}
	recorded, err := readCommitted(committed)
	if err != nil {
		return err
	}
	if err := exportedHere(recorded, current, inputs); err != nil {
		return err
	}
	restated := 0
	for _, root := range recorded.Roots {
		digest := pilotRecordsDigest(root)
		if strings.HasPrefix(root.pilotRecords, cellmerge.SumScheme) {
			if digest != root.pilotRecords {
				return moved(root, digest)
			}
			continue
		}
		if former := formerPilotRecordsDigest(root); former != root.pilotRecords {
			return moved(root, former)
		}
		restated++
	}
	head, err := committedHeader(recorded)
	if err != nil {
		return err
	}
	if err := baseline.Write(committed, head, opts.log); err != nil {
		return err
	}
	fmt.Fprintf(opts.log, "restated the pilotRecords digest of %d of %d roots in %s\n", restated, len(recorded.Roots), CommittedBaseline)
	return nil
}

// restateMerge states the baseline a merge in progress left in conflict because its ancestor, or either side, states its
// digests in the scheme before SumScheme: it restates each of the
// three as restate does, over that commit's own records, and writes the driver's merge of them.
func restateMerge(opts options, committed, theirs string) error {
	ours, ok := revision(opts.repo, "HEAD")
	if !ok {
		return fmt.Errorf("the merge in progress in %s has no HEAD", opts.repo)
	}
	bases, err := git(opts.repo, "merge-base", "--all", ours, theirs)
	if err != nil {
		return err
	}
	ancestors := strings.Fields(string(bases))
	if len(ancestors) != 1 {
		return fmt.Errorf("the merge in progress has %d merge bases and the digests merge over one: re-export with %s", len(ancestors), refreshCommand)
	}
	var versions [3][]byte
	for i, commit := range []string{ancestors[0], ours, theirs} {
		if versions[i], err = restatedAt(opts.repo, commit); err != nil {
			return err
		}
	}
	merged, err := cellmerge.Merge(versions[0], versions[1], versions[2])
	var conflict *cellmerge.Conflict
	if errors.As(err, &conflict) {
		return fmt.Errorf("%s of the merge in progress: %s; re-record it after the merge", CommittedBaseline, conflict.Reason)
	}
	if err != nil {
		return err
	}
	if err := os.WriteFile(committed, merged.Content, 0o600); err != nil {
		return err
	}
	fmt.Fprintf(opts.log, "restated %s of the merge of %s into %s over their ancestor %s; it is the measurement only once -check -recorded-pilot reproduces it\n",
		CommittedBaseline, theirs, ours, ancestors[0])
	return nil
}

// restatedAt is the baseline a commit holds with each digest of the scheme before SumScheme
// restated, and every digest verified by the pilot column the commit records.
func restatedAt(repo, commit string) ([]byte, error) {
	content, err := git(repo, "show", commit+":"+CommittedBaseline)
	if err != nil {
		return nil, err
	}
	records, err := git(repo, "show", commit+":"+CommittedRecords)
	if err != nil {
		return nil, err
	}
	recorded, err := decodeCommitted(commit+":"+CommittedBaseline, content, records)
	if err != nil {
		return nil, err
	}
	for _, root := range recorded.Roots {
		digest := pilotRecordsDigest(root)
		if strings.HasPrefix(root.pilotRecords, cellmerge.SumScheme) {
			if digest != root.pilotRecords {
				return nil, fmt.Errorf("at %s: %w", commit, moved(root, digest))
			}
			continue
		}
		if former := formerPilotRecordsDigest(root); former != root.pilotRecords {
			return nil, fmt.Errorf("at %s: %w", commit, moved(root, former))
		}
		content = bytes.ReplaceAll(content, []byte(`"`+root.pilotRecords+`"`), []byte(`"`+digest+`"`))
	}
	return content, nil
}

// revision resolves a name to the commit it names in the checkout, if it names one.
func revision(repo, name string) (string, bool) {
	out, err := git(repo, "rev-parse", "--quiet", "--verify", name+"^{commit}")
	return strings.TrimSpace(string(out)), err == nil
}

// git runs a git command over the checkout and returns what it printed.
func git(repo string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...) // #nosec G204 -- fixed git subcommands over this checkout
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// exporterPresent reports whether the pilot's exporter is provisioned; its
// absence is an error only when the run requires it.
func exporterPresent(opts options) (bool, error) {
	if opts.recordedPilot {
		return false, nil
	}
	_, err := os.Stat(opts.launcher)
	switch {
	case err == nil:
		return true, nil
	case os.IsNotExist(err) && opts.requireExporter:
		return false, fmt.Errorf("pilot JSON exporter is absent at %s; run %s to provision it", opts.launcher, exporter.ProvisionCommand)
	case os.IsNotExist(err):
		return false, nil
	}
	return false, fmt.Errorf("inspect exporter: %w", err)
}

// unrecordedRules refuses to record or check a rule the recorded pilot column has no record of:
// reusing the column would score the pilot as answering nothing there.
func unrecordedRules(opts options, root string, measured, recorded map[string]RuleCounts) error {
	if !opts.update && !opts.check {
		return nil
	}
	var missing []string
	for name := range measured {
		if _, ok := recorded[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	return fmt.Errorf("%s records no pilot column for %s in root %s: provision the exporter with %s and re-record with %s",
		CommittedBaseline, strings.Join(missing, ", "), root, exporter.ProvisionCommand, refreshCommand)
}

// refuseUnexportedRoots refuses a census whose pilot column failed on every file of a root.
func refuseUnexportedRoots(report *Report) error {
	roots := make([]exporter.Root, 0, len(report.Roots))
	for _, root := range report.Roots {
		roots = append(roots, exporter.Root{Name: root.Name, Files: root.Files, Failed: root.PilotFailed})
	}
	return exporter.RefuseUnexported(roots)
}

// readCommitted reads the recorded census.
func readCommitted(path string) (*Report, error) {
	content, err := os.ReadFile(path) // #nosec G304 -- the committed baseline in this repository
	if err != nil {
		if os.IsNotExist(err) {
			return nil, err
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	records, err := os.ReadFile(recordsPath(path)) // #nosec G304 -- the committed records beside the baseline
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", recordsPath(path), err)
	}
	report, err := decodeCommitted(path, content, records)
	if err != nil {
		return nil, err
	}
	if report.inputs, err = readInputs(path); err != nil {
		return nil, err
	}
	report.finish()
	return report, nil
}

// decodeCommitted reads a recorded census from its header and its records, named for the errors.
func decodeCommitted(name string, content, records []byte) (*Report, error) {
	var report Report
	var head headerView
	if err := json.Unmarshal(content, &report); err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	if err := json.Unmarshal(content, &head); err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	stated := make(map[string]string, len(head.Roots))
	for _, root := range head.Roots {
		stated[root.Name] = root.PilotRecords
	}
	if err := decodeRecords(records, &report); err != nil {
		return nil, err
	}
	for i := range report.Roots {
		report.Roots[i].pilotRecords = stated[report.Roots[i].Name]
	}
	return &report, nil
}

// recordsPath names the records file beside a committed baseline header.
func recordsPath(committed string) string {
	return filepath.Join(filepath.Dir(committed), filepath.Base(filepath.FromSlash(CommittedRecords)))
}

// committedHeader encodes the header the committed baseline keeps.
func committedHeader(report *Report) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(header(report)); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// recordsReproduce reports the records that differ between the committed file and a fresh run.
func recordsReproduce(path string, fresh []byte) error {
	committed, err := os.ReadFile(path) // #nosec G304 -- the committed records in this repository
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if bytes.Equal(committed, fresh) {
		return nil
	}
	was, now := recordLines(committed), recordLines(fresh)
	var moved []string
	for key, line := range now {
		if was[key] != line {
			moved = append(moved, "  "+line)
		}
	}
	for key, line := range was {
		if _, ok := now[key]; !ok {
			moved = append(moved, "  gone: "+line)
		}
	}
	if len(moved) == 0 {
		return fmt.Errorf("%s holds the run's records in another order or layout; re-record with %s", path, refreshCommand)
	}
	sort.Strings(moved)
	return fmt.Errorf("%s does not reproduce; records moved:\n%s\nadjudicate the movement, then re-record with %s", path, strings.Join(moved, "\n"), refreshCommand)
}

func recordLines(data []byte) map[string]string {
	lines := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 3 {
			continue
		}
		lines[fields[0]+"\t"+fields[1]] = line
	}
	return lines
}

func (r *Report) root(name string) (RootReport, bool) {
	if r == nil {
		return RootReport{}, false
	}
	for _, root := range r.Roots {
		if root.Name == name {
			return root, true
		}
	}
	return RootReport{}, false
}

// newlySilent lists the rules silent in fresh that recorded does not list.
func newlySilent(recorded, fresh *Report) []string {
	var out []string
	for _, name := range fresh.Silent {
		if !slices.Contains(recorded.Silent, name) {
			out = append(out, name)
		}
	}
	return out
}

// measuredInputs keeps the files a run restricted to the named roots read: those roots' and the
// libraries'. A run of every root read them all.
func measuredInputs(inputs []inputFile, roots []string) []inputFile {
	if len(roots) == 0 {
		return inputs
	}
	var out []inputFile
	for _, file := range inputs {
		if file.Input == diff.LibrariesInput || slices.Contains(roots, file.Input) {
			out = append(out, file)
		}
	}
	return out
}

// writeReports writes the JSON report, the digests of the owned inputs the run measured and a text
// summary under out and returns the JSON bytes.
func writeReports(out string, report *Report, measured []inputFile, log io.Writer) ([]byte, error) {
	if err := os.MkdirAll(out, 0o750); err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return nil, err
	}
	jsonPath := filepath.Join(out, toolName+".json")
	if err := os.WriteFile(jsonPath, buffer.Bytes(), 0o600); err != nil {
		return nil, err
	}
	inputsPath := filepath.Join(out, toolName+"-inputs.tsv")
	if err := os.WriteFile(inputsPath, encodeInputs(measured), 0o600); err != nil {
		return nil, err
	}
	text := summarize(report)
	textPath := filepath.Join(out, toolName+".txt")
	if err := os.WriteFile(textPath, []byte(text), 0o600); err != nil {
		return nil, err
	}
	fmt.Fprint(log, text)
	fmt.Fprintf(log, "wrote %s, %s and %s\n", jsonPath, inputsPath, textPath)
	return buffer.Bytes(), nil
}

// summarize renders the report for a reader: the roots, the classes and the
// silent rules with their counts.
func summarize(report *Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "structure: %s\n", report.Structure)
	for _, root := range report.Roots {
		fmt.Fprintf(&b, "%s: files %d (rejected %d), elements %d (implied %d); pilot elements %d (implied %d, copies dropped %d, files failed %d)\n",
			root.Name, root.Files, root.Rejected, root.Elements, root.Implied, root.PilotElements, root.PilotImplied, root.PilotDuplicates, root.PilotFailed)
	}
	s := report.Summary
	fmt.Fprintf(&b, "served rules %d: answering %d, empty everywhere %d, not derived %d, carried by no element %d; the pilot answers %d\n",
		s.Served, s.Answering, s.Empty, s.NotDerived, s.Uncarried, s.PilotAnswering)
	fmt.Fprintf(&b, "silent (ours never a value, the pilot a value somewhere): %d\n", s.Silent)
	for _, name := range report.Silent {
		row := report.Totals[name]
		fmt.Fprintf(&b, "  %s: ours empty %d, not derived %d of %d; pilot values %d of %d\n",
			name, row.Ours.Empty, row.Ours.NotDerived, row.Ours.Carriers, row.Pilot.Value, row.Pilot.Carriers)
	}
	return b.String()
}
