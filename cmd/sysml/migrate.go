//go:build !sysml_re && !sysml_nov1

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/simresults"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
	"github.com/Open-MBEE/OpenSysML/internal/translate/mtip"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

func init() {
	v1Feature.link(func(fs *flag.FlagSet) {
		fs.StringVar(&migrateFormat, "migrate", "", "Migrate the SysML v1 model (.xmi, .uml or .mdzip; -from names the format when the extension does not) to SysML v2, written in this format: sysml, kerml, ttl, turtle, rdf or api-json. Ledgered, not lossless: every element is mapped, approximated or left unmapped, and -migration-report says which (experimental)")
		fs.StringVar(&migrationReport, "migration-report", "", "With -migrate, write the element-by-element migration report to this file: JSON when it ends in .json in any letter case, text otherwise")
		fs.StringVar(&migrationResults, "migration-results", "", "With -migrate, write the run configurations and the result snapshots the simulation tool stored for them to this JSON file, for -compare-results to read against the migrated model")
		fs.StringVar(&layoutPath, "layout", "", "With -migrate, read this MTIP export (HUDS XML) and write the diagram geometry it records as DiagramLayout annotations in the migrated views")
		fs.StringVar(&imageBaseURL, "image-base-url", "", "With -migrate, the http(s) URL a comment's relative <img src> is resolved against, such as the View Editor server")
		fs.StringVar(&migrateProjectID, "project-id", "", "With -migrate, bind the migrated model to this repository project and write each v1 element's xmi:id as the identity of its v2 declaration, so a later migration of the edited v1 model identifies the same elements; -strict writes none")
		fs.BoolVar(&portableMode, "portable", false, "With -migrate, append the OpenSysML library packages the output refers to, so the one file loads in a tool that ships only the standard library; the report names them")
	})
}

// runMigrate migrates the SysML v1 model named on the command line to v2,
// written in the format -migrate asks for, to -o or to stdout. The migration
// is ledgered, not lossless: every v1 element is mapped, approximated or left
// unmapped, and the report (-migration-report, or its summary on stderr)
// says which. -o may name a Flexo branch URL, the place a Turtle migration is
// pushed.
func runMigrateExit(files []string) int {
	status, err := runMigrate(files)
	if err != nil {
		return fail(err)
	}
	return status
}

func runMigrate(files []string) (int, error) {
	to, err := parseTargetFormat(migrateFormat, "-migrate")
	if err != nil {
		return 0, err
	}
	if len(files) == 0 {
		return 0, errors.New("no model to migrate; name the SysML v1 model to migrate, as `sysml Model.mdzip -migrate sysml -o Model.sysml`")
	}
	if len(files) > 1 {
		return 0, fmt.Errorf("-migrate migrates one SysML v1 model per run, and %d files were named; a .mdzip or .xmi export holds the whole project", len(files))
	}
	input := files[0]
	if status, handled, err := migrateBranch(input, to, migrateInput); handled {
		return status, err
	}
	if syncState != "" {
		return 0, fmt.Errorf("-sync-state records a repository branch's head; -o %s does not name a branch", outputPath)
	}

	from, err := resolveFormat(fromFormat, input)
	if err != nil {
		return 0, err
	}
	if err := requireV1(from, input, to); err != nil {
		return 0, err
	}
	name, data, err := project.ReadFile(input)
	if err != nil {
		return 0, err
	}
	for _, notice := range convert.Notices(from, to) {
		fmt.Fprintf(os.Stderr, "note: %s\n", notice)
	}
	if err := migrateFlagsMisuse(input); err != nil {
		return 0, err
	}
	made, err := migrateInput(name, data, from, to)
	if err != nil {
		return 0, err
	}
	if err := writeConverted(input, to, made); err != nil {
		return 0, err
	}
	if made.empty != "" {
		return exitPartial, nil
	}
	return exitHolds, nil
}

// migrateFlagsMisuse refuses the flag combinations that would lose the v1
// model, its report, its results or its layout export: none may be written
// over another, and the migration may not replace the model it reads.
func migrateFlagsMisuse(input string) error {
	if migrationReport != "" && outputPath != "" && samePath(migrationReport, outputPath) {
		return fmt.Errorf("-migration-report and -o both name %s; the report would be replaced by the model", outputPath)
	}
	if migrationReport != "" && input != "-" && samePath(migrationReport, input) {
		return fmt.Errorf("-migration-report names the model being migrated, %s; the report would replace it", input)
	}
	if err := migrationResultsMisuse(input); err != nil {
		return err
	}
	if err := layoutMisuse(input); err != nil {
		return err
	}
	if outputPath != "" && input != "-" && samePath(outputPath, input) {
		return fmt.Errorf("-o names the model being migrated, %s; the v1 model would be replaced by its migration", input)
	}
	return nil
}

// withdrawnSidecarModes holds the permissions of the report and results the run removed, by the file removed.
var withdrawnSidecarModes map[string]os.FileMode

// withdrawMigrationSidecars removes an earlier run's report and results, so a failed run leaves
// none to be read as its own; only a regular file the run neither reads nor keeps goes.
func withdrawMigrationSidecars(inputs []string) error {
	withdrawnSidecarModes = map[string]os.FileMode{}
	kept := migrationKeptPaths(inputs)
	for _, pair := range [][2]string{{migrationReport, migrationResults}, {migrationResults, migrationReport}} {
		sidecar := pair[0]
		if sidecar == "" || pair[1] != "" && samePath(sidecar, pair[1]) {
			continue
		}
		target, info, err := export.Destination(sidecar)
		if err != nil || info == nil || !info.Mode().IsRegular() {
			continue
		}
		if slices.ContainsFunc(kept, func(other string) bool { return samePath(sidecar, other) }) || isStdinFile(inputs, info) {
			continue
		}
		err = os.Remove(target)
		if errors.Is(err, os.ErrPermission) {
			// A writable file in a directory that lets none be removed is emptied, as it is written in place.
			err = os.Truncate(target, 0)
		}
		if err != nil {
			return fmt.Errorf("removing the earlier %s: %w", sidecar, err)
		}
		withdrawnSidecarModes[target] = info.Mode().Perm()
	}
	return nil
}

// migrationKeptPaths lists the files a migration of inputs reads or keeps: each input, the archive
// holding it, the output, the layout export and the sync state of a push.
func migrationKeptPaths(inputs []string) []string {
	kept := []string{outputPath, layoutPath}
	for _, input := range inputs {
		kept = append(kept, pushStatePath(input))
		if project.IsStdin(input) {
			continue
		}
		kept = append(kept, input)
		if archive, _, ok := project.SplitMemberPath(input); ok {
			kept = append(kept, archive)
		}
	}
	return slices.DeleteFunc(kept, func(path string) bool { return path == "" })
}

// isStdinFile reports whether info is the file standard input is redirected from, where an input is read from it.
func isStdinFile(inputs []string, info os.FileInfo) bool {
	if !slices.ContainsFunc(inputs, project.IsStdin) {
		return false
	}
	stdin, err := os.Stdin.Stat()
	return err == nil && os.SameFile(stdin, info)
}

// migrateInput runs the migration -migrate asks for. Its report and results
// are staged by the sidecars and land once the destination has taken the model.
func migrateInput(name string, data []byte, _, to convert.Format) (produced, error) {
	migOpts, err := migrationOptions()
	if err != nil {
		return produced{}, err
	}
	migrated, err := convert.Migrate(context.Background(), name, data, to, migOpts)
	if err != nil {
		return produced{}, err
	}
	return produced{
		out:   migrated.Output,
		files: migrated.Files,
		empty: migrated.Report.NothingWritten(),
		sidecars: func(beside *besideOutput) error {
			if err := stageMigrationReport(beside, migrated.Report); err != nil {
				return err
			}
			return stageMigrationResults(beside, migrated.Results)
		},
	}, nil
}

// migrationOptions reads the -layout MTIP export into the migration's
// options; none were given when the flag was not passed.
func migrationOptions() (convert.MigrateOptions, error) {
	if layoutPath == "" {
		return convert.MigrateOptions{ImageBaseURL: imageBaseURL, Strict: strictMode, Portable: portableMode, ProjectID: migrateProjectID}, nil
	}
	data, err := os.ReadFile(layoutPath)
	if err != nil {
		return convert.MigrateOptions{}, err
	}
	layout, err := mtip.Parse(data)
	if err != nil {
		return convert.MigrateOptions{}, fmt.Errorf("%s: %w", layoutPath, err)
	}
	return convert.MigrateOptions{Layout: layout, LayoutSource: layoutPath, ImageBaseURL: imageBaseURL, Strict: strictMode, Portable: portableMode, ProjectID: migrateProjectID}, nil
}

// stageMigrationReport stages the report for the -migration-report file (JSON
// when it ends in .json), or just its summary for stderr when the flag was not given.
func stageMigrationReport(beside *besideOutput, report *migrate.Report) error {
	if migrationReport == "" {
		beside.notices = append(beside.notices, fmt.Sprintf("migration: %s; pass -migration-report FILE for the element-by-element report", report.Summary()))
		return nil
	}
	var body bytes.Buffer
	write := report.WriteText
	if strings.EqualFold(filepath.Ext(migrationReport), ".json") {
		write = report.WriteJSON
	}
	if err := write(&body); err != nil {
		return err
	}
	return beside.stageSidecar(migrationReport, body.Bytes(), fmt.Sprintf("migration report: %s", report.Summary()))
}

// stageMigrationResults stages the result snapshots the migration indexed for the
// -migration-results file as JSON, for -compare-results to read against the migrated model.
func stageMigrationResults(beside *besideOutput, results *simresults.Results) error {
	if migrationResults == "" {
		return nil
	}
	body, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return beside.stageSidecar(migrationResults, append(body, '\n'), results.Summary())
}

// stageSidecar stages a migration's report or results for path, which may name what is not a file,
// a terminal or a pipe, as the model's -o may; one the run removed is written with the permissions it had.
func (b *besideOutput) stageSidecar(path string, data []byte, what string) error {
	target, info, err := export.Destination(path)
	mode, withdrawn := withdrawnSidecarModes[target]
	switch {
	case err == nil && info != nil && !info.IsDir() && !info.Mode().IsRegular():
		b.through = append(b.through, throughWrite{path, data})
	case err == nil && info == nil && withdrawn:
		s, err := export.StageMode(path, data, mode)
		if err != nil {
			return err
		}
		b.staged = append(b.staged, s)
	default:
		if err := b.stage(path, data); err != nil {
			return err
		}
	}
	b.notices = append(b.notices, fmt.Sprintf("wrote %s (%s)", path, what))
	return nil
}

// projectIDMisuse says what is wrong with the -project-id the run named, an empty one included.
func projectIDMisuse() string {
	if !flagGiven("project-id") {
		return ""
	}
	if err := migrate.CheckProjectID(migrateProjectID); err != nil {
		return fmt.Sprintf("-project-id %q names no project: %v", migrateProjectID, err)
	}
	return ""
}
