package apijson

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	oraclebaseline "github.com/Open-MBEE/OpenSysML/tools/oracle/baseline"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/exporter"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/repo"
	"github.com/Open-MBEE/OpenSysML/tools/referee/baseline"
	"github.com/Open-MBEE/OpenSysML/tools/referee/diff"
)

const toolName = "pilot-apijson-diff"

// options are the parsed command line.
type options struct {
	repo, launcher, out string
	// pilotRecord, when set, is the directory the pilot's export is recorded in and reused from.
	pilotRecord   string
	roots         []string
	timeout       time.Duration
	update, check bool
	reindex       bool
	lostAgainst   string
	libraries     string
	log           io.Writer
}

// chosenRoots names the corpus roots -roots keeps or -except-roots leaves: nil for all of them.
func chosenRoots(only, except string) ([]string, error) {
	if only == "" && except == "" {
		return nil, nil
	}
	if only != "" && except != "" {
		return nil, fmt.Errorf("-roots and -except-roots are alternatives; give one")
	}
	var known []string
	for _, root := range roots() {
		known = append(known, root.Name)
	}
	named := strings.Split(only+except, ",")
	for _, name := range named {
		if !slices.Contains(known, name) {
			return nil, fmt.Errorf("%q is not a corpus root; the roots are %s", name, strings.Join(known, ", "))
		}
	}
	if only != "" {
		return named, nil
	}
	kept := slices.DeleteFunc(known, func(name string) bool { return slices.Contains(named, name) })
	if len(kept) == 0 {
		return nil, fmt.Errorf("-except-roots leaves no corpus root to compare")
	}
	return kept, nil
}

// Main runs the referee with the command-line arguments and returns the exit code.
func Main(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet(toolName, flag.ContinueOnError)
	flags.SetOutput(stderr)
	repoFlag := flags.String("repo", "", "repository root (default: module root)")
	launcherFlag := flags.String("exporter", "", "pilot JSON exporter launcher (default: <repo>/build/pilot-json-exporter/export-json)")
	outFlag := flags.String("out", "", "output directory (default: <repo>/build/"+toolName+")")
	rootsFlag := flags.String("roots", "", "comma-separated subset of the corpus roots to compare (default: all)")
	exceptFlag := flags.String("except-roots", "", "comma-separated corpus roots to leave out, comparing every other one as -roots would")
	timeoutFlag := flags.Duration("timeout", 30*time.Minute, "time allowed for the pilot's export of one root (0 means no limit)")
	updateFlag := flags.Bool("update", false, "re-record "+committedBaseline+" from this run (with -roots, those roots' fragments only)")
	checkFlag := flags.Bool("check", false, "fail unless this run reproduces "+committedBaseline+" (with -roots, those roots' fragments and the index)")
	reindexFlag := flags.Bool("reindex", false, "rebuild "+committedBaseline+"/"+baseline.IndexFile+" from the committed fragments, without the pilot")
	recordFlag := flags.String("pilot-record", "", "directory recording the pilot's export per root: a root whose pin, JVM, bridge, errata, files and libraries are the record's is read from it, without the pilot, and any other is exported and recorded there")
	lostAgainstFlag := flags.String("lost-against", "", "an earlier run's "+toolName+"-matches.json; list the element matches this run lost and gained against it")
	siteBlocksFlag := flags.Bool("site-blocks", false, "print the blocks of "+recordPath+" rendered from "+committedBaseline+", as JSON by page and block, and run nothing")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	root, err := repo.Choose(*repoFlag)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", toolName, err)
		return 1
	}
	if *siteBlocksFlag {
		return printSiteBlocks(root, os.Stdout, stderr)
	}
	opts := options{repo: root, timeout: *timeoutFlag, update: *updateFlag, check: *checkFlag, reindex: *reindexFlag, lostAgainst: repo.Resolve(root, *lostAgainstFlag), log: os.Stdout}
	opts.launcher = repo.Resolve(root, *launcherFlag)
	if opts.launcher == "" {
		opts.launcher = filepath.Join(root, "build", "pilot-json-exporter", "export-json")
	}
	opts.pilotRecord = repo.Resolve(root, *recordFlag)
	opts.out = repo.Resolve(root, *outFlag)
	if opts.out == "" {
		opts.out = filepath.Join(root, "build", toolName)
	}
	if opts.roots, err = chosenRoots(*rootsFlag, *exceptFlag); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", toolName, err)
		return 2
	}
	if opts.libraries, err = diff.LibrariesHandedOver(root); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", toolName, err)
		return 1
	}
	if opts.reindex {
		if opts.update || opts.check || len(opts.roots) > 0 {
			fmt.Fprintf(stderr, "%s: -reindex rebuilds the index alone; drop -update, -check and -roots\n", toolName)
			return 2
		}
		if err := reindex(root, opts.libraries, opts.log); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", toolName, err)
			return 1
		}
		return 0
	}
	if _, err := os.Stat(opts.launcher); os.IsNotExist(err) {
		message := fmt.Sprintf("pilot JSON exporter is absent at %s; run %s to provision it", opts.launcher, exporter.ProvisionCommand)
		switch {
		case opts.pilotRecord != "":
			fmt.Fprintf(opts.log, "pilot JSON exporter is absent at %s; the pilot's side is the export recorded under %s\n", opts.launcher, opts.pilotRecord)
			opts.launcher = ""
		case opts.check:
			fmt.Fprintf(stderr, "%s: %s\n", toolName, message)
			return 1
		default:
			fmt.Fprintln(opts.log, message)
			return 0
		}
	} else if err != nil {
		fmt.Fprintf(stderr, "%s: inspect exporter: %v\n", toolName, err)
		return 1
	}
	if err := run(opts); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", toolName, err)
		return 1
	}
	return 0
}

// exportPilot is the pilot's export of one root: a fresh run, or the recorded one under -pilot-record.
func exportPilot(opts options, record oraclebaseline.Record, root, dir string, files []string) (*pilotExport, error) {
	libraries := []string{opts.libraries}
	if opts.pilotRecord == "" {
		return runPilot(opts.launcher, dir, libraries, files, opts.timeout)
	}
	// The record is keyed by the JVM that exports: the launcher's, or the declared one a replay asks for.
	java, err := oraclebaseline.ReadPilotJava(opts.repo)
	if err == nil && opts.launcher != "" {
		java, err = exporter.JVM(opts.launcher)
	}
	if err != nil {
		return nil, err
	}
	return recordedPilot(opts.pilotRecord, pilotLaunch{opts.launcher, java, opts.timeout, opts.log}, record, pilotRoot{root, dir, libraries, files})
}

func run(opts options) error {
	record, err := provenance(opts.repo, opts.libraries)
	if err != nil {
		return err
	}
	report := &Report{Provenance: record, Exporter: exporterDescription, Normalizations: normalizations, PilotNondeterministic: pilotNondeterminism}
	result := newComparison()
	var fragments []Fragment
	logs := make(map[string]string)
	unkeyed := map[string]map[string]int{"ours": {}, "pilot": {}}
	shared := make(map[string]map[string][]string)
	for _, root := range roots() {
		if len(opts.roots) > 0 && !slices.Contains(opts.roots, root.Name) {
			continue
		}
		files, err := diff.CollectFiles(opts.repo, root)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			continue
		}
		dir := filepath.Join(opts.repo, filepath.FromSlash(root.Dir))
		fmt.Fprintf(opts.log, "%s: %d files\n", root.Name, len(files))
		pilot, err := exportPilot(opts, record, root.Name, dir, files)
		if err != nil {
			return err
		}
		// A file the pilot failed on has nothing to compare against, so its
		// elements do not become ours-only.
		failed := make(map[string]bool, len(pilot.Failed))
		for _, rel := range pilot.Failed {
			failed[rel] = true
		}
		for id, key := range anonymousLibraryKeys(pilot.LibraryKeys) {
			if pilot.LibraryKeys == nil {
				pilot.LibraryKeys = make(idKeys)
			}
			pilot.LibraryKeys[id] = key
		}
		ours, err := exportOurs(dir, files, failed, pilot.LibraryKeys)
		if err != nil {
			return err
		}
		elements, buckets := result.compareRoot(root.Name, ours.Elements, pilot.Elements)
		rootFragments, err := fragmentsOf(root.Name, files, ours, pilot, result)
		if err != nil {
			return err
		}
		fragments = append(fragments, rootFragments...)
		report.Roots = append(report.Roots, RootReport{
			Name: root.Name, Dir: root.Dir, Files: len(files),
			OursRefused: ours.Refused, PilotFailed: len(pilot.Failed),
			OursSeparate: ours.Separate, OursUnconvertible: ours.Unconvertible, OursWithoutImplied: ours.WithoutImplied, OursColliding: ours.Colliding, PilotLibraryElements: pilot.Library,
			Elements: elements, Properties: buckets,
			DuplicateElements: Sides{Ours: ours.Duplicates, Pilot: pilot.Duplicates},
			AmbiguousKeys:     Sides{Ours: ours.Ambiguous, Pilot: pilot.Ambiguous},
			UnkeyableElements: Sides{Ours: ours.Unkeyable, Pilot: pilot.Unkeyable},
		})
		report.Totals.Files += len(files)
		report.Totals.OursRefused += ours.Refused
		report.Totals.OursUnconvertible += ours.Unconvertible
		report.Totals.OursWithoutImplied += ours.WithoutImplied
		report.Totals.OursColliding += ours.Colliding
		report.Totals.PilotFailed += len(pilot.Failed)
		report.Totals.PilotLibraryElements += pilot.Library
		report.Totals.DuplicateElements.Ours += ours.Duplicates
		report.Totals.DuplicateElements.Pilot += pilot.Duplicates
		report.Totals.AmbiguousKeys.Ours += ours.Ambiguous
		report.Totals.AmbiguousKeys.Pilot += pilot.Ambiguous
		report.Totals.UnkeyableElements.Ours += ours.Unkeyable
		report.Totals.UnkeyableElements.Pilot += pilot.Unkeyable
		logs[root.Name] = pilot.Log
		if len(ours.Shared)+len(pilot.Shared) > 0 {
			shared[root.Name] = map[string][]string{"ours": ours.Shared, "pilot": pilot.Shared}
		}
		for typ, count := range ours.Unkeyed {
			unkeyed["ours"][typ] += count
		}
		for typ, count := range pilot.Unkeyed {
			unkeyed["pilot"][typ] += count
		}
	}
	// A mistyped -repo or -roots would otherwise look like a clean run.
	if report.Totals.Files == 0 {
		return fmt.Errorf("no model files found under %s", opts.repo)
	}
	report.Totals.Elements = result.elements
	report.Totals.Properties = result.buckets
	report.Totals.UnkeyedReferences = result.unkeyedReferences
	report.Totals.ExtensionProperties = result.extensions
	rows := result.scorecard()
	report.setScorecard(rows)
	report.Totals.Rows = len(rows)
	if err := sameFigures(report, fragments); err != nil {
		return err
	}
	examples := Examples{Examples: result.exampleList(rows), Unmatched: result.unmatchedList(), Unkeyed: unkeyed, Shared: shared}
	if _, err := writeReports(opts.out, report, examples, logs, opts.log); err != nil {
		return err
	}
	if err := writeMatches(opts, Matches{Roots: result.matches}); err != nil {
		return err
	}
	if opts.update || opts.check {
		if err := refuseUnexportedRoots(fragments); err != nil {
			return err
		}
	}
	committed := committedDir(opts.repo)
	switch {
	case opts.update && len(opts.roots) > 0:
		return baseline.Rewrite(committed, opts.roots, fragments, record, fold, commands, opts.log)
	case opts.update:
		return baseline.Write(committed, Committed{Provenance: record, Summary: fold(fragments), Fragments: fragments}, opts.log)
	case opts.check && len(opts.roots) > 0:
		return baseline.CheckRoots(committed, fragments, record, opts.roots, fold, commands)
	case opts.check:
		// The provenance guard names what moved (a pin, the errata, a tool's source,
		// a root) and whose it is before the fragments are held to the baseline.
		return baseline.Check(committed, Committed{Provenance: record, Summary: fold(fragments), Fragments: fragments}, commands)
	}
	return nil
}
