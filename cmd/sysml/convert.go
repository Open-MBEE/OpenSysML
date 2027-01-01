package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

// runConvert converts the model named on the command line to the format
// -convert asks for, writing to -o or to stdout.
//
// The input format is taken from -from when given and from the file extension
// otherwise; the model itself is a positional argument, as it is for every other
// mode of the command, and a lone "-" names standard input.
//
// A SysML v1 model (-from xmi, or a .xmi/.uml/.mdzip file) is refused: it is
// migrated, not converted, and -migrate is the verb for that (runMigrate).
//
// Either side may name a Flexo branch URL instead of a file: read as its RDF
// graph, or the place a Turtle conversion is pushed.
func runConvertExit(files []string) int {
	status, err := runConvert(files)
	if err != nil {
		return fail(err)
	}
	return status
}

func runConvert(files []string) (status int, err error) {
	conversionInputs, libraryReferencesWritten = files, false
	defer func() {
		// A conversion that wrote no output through writeProduced still writes the table it was asked for.
		if err == nil && !libraryReferencesWritten {
			err = writeLibraryReferences()
		}
	}()
	to, err := parseTargetFormat(convertFormat, "-convert")
	if err != nil {
		return 0, err
	}
	if err := checkLibraryReferencesPath(files); err != nil {
		return 0, err
	}
	if err := checkInclusionRecordPath(files, to); err != nil {
		return 0, err
	}
	if formatCheck {
		return checkFormat(files, to)
	}
	if stdlibModel {
		return convertLibrary(to)
	}
	if len(files) == 0 {
		return 0, errors.New("no model to convert; name the file to convert, as `sysml model.sysml -convert ttl`")
	}
	if len(files) > 1 && len(dataImports) > 0 {
		return 0, errors.New("-import sets values in one model file; name a single file to convert")
	}
	if len(files) > 1 {
		return convertModel(files, to)
	}
	input := files[0]

	// A run asked to record puts the records in the session's buffer rather than
	// in the file, so what is converted is that buffer's text, as %save writes it.
	if len(modelChecks.records) > 0 || len(dataImports) > 0 {
		if err := recordedConvertMisuse(input); err != nil {
			return 0, err
		}
		return convertRecorded(input, to)
	}

	if status, handled, err := convertBranch(input, to); handled {
		return status, err
	}
	if syncState != "" {
		return 0, fmt.Errorf("-sync-state records a repository branch's head; neither %s nor -o names a branch", input)
	}

	from, err := resolveFormat(fromFormat, input)
	if err != nil {
		return 0, err
	}
	if err := refuseV1(from, input, to); err != nil {
		return 0, err
	}
	name, data, err := project.ReadFile(input)
	if err != nil {
		return 0, err
	}
	// Reported before the conversion, so a refusal carries it too, and on stderr,
	// where it cannot land in the converted model written to stdout.
	for _, notice := range convert.Notices(from, to) {
		fmt.Fprintf(os.Stderr, "note: %s\n", notice)
	}
	reportImpliedOmitted(to)
	// A v2 model may be rewritten in place; an FMU's archive, read in place,
	// would be lost.
	if from == convert.FormatFMU && outputPath != "" && input != "-" && samePath(outputPath, input) {
		return 0, fmt.Errorf("-o names the FMU being imported, %s; the archive would be replaced by its import", input)
	}
	opts, err := convertOptions(from, to)
	if err != nil {
		return 0, err
	}
	if from == convert.FormatSysML && to == convert.FormatSysML {
		if err := applyEditorConfig(input, &opts); err != nil {
			return 0, err
		}
	}
	err = writeProduced(to, func(out io.Writer) error { return convert.ConvertTo(out, name, data, from, to, opts) })
	if err != nil {
		return 0, err
	}
	return exitHolds, nil
}

// requireV1 is why -migrate refuses input that is not a SysML v1 model: a v2
// model, an RDF graph or an FMU is converted, and -convert is the verb for that.
func requireV1(from convert.Format, input string, to convert.Format) error {
	if from == convert.FormatXMI {
		return nil
	}
	remedy := fmt.Sprintf("write `sysml %s -convert %s`", input, to)
	if fromFormat != "" {
		remedy = fmt.Sprintf("write `sysml %s -from %s -convert %s`", input, fromFormat, to)
	}
	return &convert.NotV1Error{Name: inputLabel(input), Format: from, Remedy: remedy}
}

// refuseV1 is why -convert refuses a SysML v1 model: it is migrated, not
// converted, and the remedy names the -migrate run that does it, its report
// beside the model. A build made without the migration has no such run to name.
func refuseV1(from convert.Format, input string, to convert.Format) error {
	if from != convert.FormatXMI {
		return nil
	}
	if !v1Feature.linked {
		return fmt.Errorf("%s is a SysML v1 model, which this build cannot migrate (built without v1)", inputLabel(input))
	}
	stem := "model"
	source := input
	named := ""
	if fromFormat != "" {
		named = " -from " + fromFormat
	}
	if !project.IsStdin(input) {
		stem = strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
		if stem == "" {
			stem = "model"
		}
	}
	remedy := fmt.Sprintf("write `sysml %s%s -migrate %s -o %s.%s -migration-report %s.report.txt`", source, named, to, stem, to, stem)
	return &convert.NotMigratedError{Name: inputLabel(input), Remedy: remedy}
}

// inputLabel names the input in a diagnostic: its path, or standard input.
func inputLabel(input string) string {
	if project.IsStdin(input) {
		return "standard input"
	}
	return input
}

// writeConverted writes the model to stdout or -o with a migration's images beside it, none replacing an input.
// The sidecars are staged first and land once the model has, so a failed run leaves none and the model as it was.
func writeConverted(input string, to convert.Format, made produced) error {
	if outputPath == "" {
		if len(made.files) > 0 {
			return fmt.Errorf("the migration wrote %d image file(s); -o a local file path is required to write them", len(made.files))
		}
		var beside besideOutput
		if err := made.stageSidecars(&beside); err != nil {
			beside.discard()
			return err
		}
		if _, err := os.Stdout.Write(made.out); err != nil {
			beside.discard()
			return err
		}
		return beside.commit()
	}
	target, info, err := export.Destination(outputPath)
	if err != nil {
		return err
	}
	if len(made.files) == 0 {
		return writeProducedBeside(to, func(out io.Writer) error {
			_, err := out.Write(made.out)
			return err
		}, made.stageSidecars)
	}
	if info != nil && !info.Mode().IsRegular() {
		return fmt.Errorf("-o names %s, which is not a file; the migration writes a model file and the images beside it", outputPath)
	}
	for _, name := range slices.Sorted(maps.Keys(made.files)) {
		dest := filepath.Join(filepath.Dir(target), filepath.FromSlash(name))
		for _, protected := range []string{target, input, migrationReport, migrationResults} {
			if protected != "" && protected != "-" && samePath(dest, protected) {
				return fmt.Errorf("the migration's image %s would replace %s", dest, protected)
			}
		}
	}
	var beside besideOutput
	if err := made.stageSidecars(&beside); err != nil {
		beside.discard()
		return err
	}
	if err := writeMigrationFiles(outputPath, made.out, to, info != nil, filepath.Dir(target), made.files); err != nil {
		beside.discard()
		return err
	}
	return beside.commit()
}

// produced is what a producer made of its input: the model in the to format, a migration's image files,
// and sidecars, which stages its report and results for the caller to commit after the model (both nil for a conversion).
type produced struct {
	out      []byte
	files    map[string][]byte
	sidecars func(*besideOutput) error
	// empty is a migration's statement that the model holds nothing of its input, "" when it holds some.
	empty string
}

// stageSidecars stages the migration's report and results, nothing for a conversion.
func (p produced) stageSidecars(beside *besideOutput) error {
	if p.sidecars == nil {
		return nil
	}
	return p.sidecars(beside)
}

// producer writes the input read as from in the to format: convertInput for
// -convert, migrateInput for -migrate.
type producer func(name string, data []byte, from, to convert.Format) (produced, error)

// convertInput runs the conversion -convert asks for. A SysML v1 model was
// refused before anything was read.
func convertInput(name string, data []byte, from, to convert.Format) (produced, error) {
	opts, err := convertOptions(from, to)
	if err != nil {
		return produced{}, err
	}
	out, err := convert.ConvertWith(name, data, from, to, opts)
	if err != nil {
		return produced{}, err
	}
	return produced{out: out}, nil
}

// writeMigrationFiles writes a migration's model and its image files as one
// set: all are staged before any is committed, the model first.
func writeMigrationFiles(path string, out []byte, to convert.Format, replaced bool, dir string, files map[string][]byte) error {
	var staged []*export.Staged
	discard := func() {
		for _, s := range staged {
			s.Discard()
		}
	}
	model, err := export.Stage(path, out)
	if err != nil {
		return err
	}
	staged = append(staged, model)
	names := slices.Sorted(maps.Keys(files))
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(paths[i]), 0o750); err != nil {
			discard()
			return err
		}
		s, err := export.Stage(paths[i], files[name])
		if err != nil {
			discard()
			return err
		}
		staged = append(staged, s)
	}
	if err := model.Commit(); err != nil {
		discard()
		return err
	}
	what := ""
	if replaced {
		what = ", replaced the existing file"
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%s, %d bytes%s)\n", path, to, len(out), what)
	for i, name := range names {
		if err := staged[i+1].Commit(); err != nil {
			for _, s := range staged[i+2:] {
				s.Discard()
			}
			return err
		}
		fmt.Fprintf(os.Stderr, "wrote %s (image file, %d bytes)\n", paths[i], len(files[name]))
	}
	return nil
}

// sessionConverts names the flag that makes -convert write the session's buffer.
func sessionConverts() string {
	if len(modelChecks.records) > 0 {
		return "-record-run converts the recorded session model"
	}
	return "-import converts the imported session model"
}

// recordedConvertMisuse is why a flag cannot share the run -record-run
// converts: what is converted is the session the records join, not a branch
// read or pushed.
func recordedConvertMisuse(input string) error {
	inRef, inputIsURL, err := branchURL(input)
	if err != nil {
		return err
	}
	if inputIsURL {
		return fmt.Errorf("%s; a repository branch is not an input it reads (%s)", sessionConverts(), inRef)
	}
	if outputPath != "" {
		outRef, outputIsURL, err := branchURL(outputPath)
		if err != nil {
			return err
		}
		if outputIsURL {
			return fmt.Errorf("%s; -o cannot push it to a repository branch (%s)", sessionConverts(), outRef)
		}
	}
	if syncState != "" {
		return fmt.Errorf("%s; -sync-state does not apply", sessionConverts())
	}
	return nil
}

// convertRecorded loads the file, makes the runs -record-run names so the
// records join the session's buffer, and converts that text; a load that did
// not analyse or a run that failed converts nothing.
func convertRecorded(input string, to convert.Format) (int, error) {
	if fromFormat != "" && fromFormat != "sysml" {
		if len(modelChecks.records) == 0 {
			return 0, fmt.Errorf("-import writes into SysML notation; -from %s does not apply", fromFormat)
		}
		return 0, fmt.Errorf("-record-run records into SysML notation; -from %s does not apply", fromFormat)
	}
	sess := newSession()
	report, err := sess.LoadPathsReport([]string{input})
	if err != nil {
		return 0, err
	}
	writeLines(os.Stderr, report.Loaded)
	writeLines(os.Stderr, report.Found)
	writeLines(os.Stderr, report.Declared)
	if report.Errors {
		return 0, fmt.Errorf("%s did not analyse cleanly; nothing was converted", input)
	}
	// The objects -instantiate names are materialized first, so a run named on
	// one has it to record.
	for _, name := range modelChecks.instantiate {
		created, err := sess.InstantiateReport(name)
		if err != nil {
			return 0, err
		}
		writeLines(os.Stderr, created.Lines)
		if len(created.FeatureValueErrors) > 0 {
			writeLines(os.Stderr, created.FeatureValueErrors)
			return 0, fmt.Errorf("%s did not materialize cleanly; nothing was converted", name)
		}
	}
	if err := importInto(sess); err != nil {
		return 0, err
	}
	for _, invocation := range modelChecks.records {
		verdict := modelChecks.record(sess, invocation)
		writeLines(os.Stderr, verdict.Lines)
		if verdict.Status != repl.VerdictHolds {
			return 0, fmt.Errorf("%s: the run was not recorded; nothing was converted", invocation)
		}
	}
	opts, err := convertOptions(convert.FormatSysML, to)
	if err != nil {
		return 0, err
	}
	var tolerated *convert.SyntaxError
	err = writeProduced(to, func(out io.Writer) (err error) {
		tolerated, err = convert.ConvertTolerantTo(out, repl.SessionOrigin, []byte(sess.Text()), convert.FormatSysML, to, opts)
		return err
	})
	if err != nil {
		return 0, err
	}
	if tolerated != nil {
		for _, line := range strings.Split("warning: "+tolerated.Error(), "\n") {
			fmt.Fprintln(os.Stderr, line)
		}
	}
	reportImpliedOmitted(to)
	return exitHolds, nil
}

// errRDFProfileTarget refuses -rdf-profile, the default named included, on a target that is not Turtle.
var errRDFProfileTarget = errors.New("-rdf-profile applies to -convert ttl: it is the Turtle output whose properties it names")

// errOntologyProfileBranch refuses the ontology profile as what a repository branch holds.
var errOntologyProfileBranch = errors.New("-rdf-profile ontology does not apply to a repository branch: a branch holds the graph in the profile it is read back in")

// convertOptions are the conversion settings -id asks for, refusing it for a
// direction it does not apply to.
func convertOptions(from, to convert.Format) (convert.Options, error) {
	opts := convert.Options{Warn: func(message string) {
		fmt.Fprintf(os.Stderr, "warning: %s\n", message)
	}}
	if (libraryReferencesPath != "" || includeLibraryStubs || inheritedMembers || interchangeForm) && to != convert.FormatAPIJSON {
		return opts, errors.New("-library-references, -include-library-stubs, -inherited-members and -interchange require -convert api-json")
	}
	opts.IncludeLibraryStubs = includeLibraryStubs
	opts.InheritedMembers = inheritedMembers
	opts.Interchange = interchangeForm
	if includeImplied && from != convert.FormatSysML {
		return opts, errors.New("-include-implied applies to a model in the textual notation: the implied relationships are those of the model as analyzed")
	}
	if includeImplied && interchangeForm {
		return opts, convert.ErrInterchangeIncludesImplied
	}
	opts.IncludeImplied = includeImplied
	if flagGiven("rdf-profile") && to != convert.FormatTurtle {
		return opts, errRDFProfileTarget
	}
	if rdfProfile.profile != convert.ProfileFlexo && includeImplied {
		return opts, convert.ErrOntologyProfileIncludesImplied
	}
	opts.Profile = rdfProfile.profile
	conversionInclusionRecord = nil
	opts.Tool, opts.ToolVersion = "sysml", build().Version
	if from == convert.FormatTurtle || from == convert.FormatAPIJSON {
		opts.Inclusion = inclusionInput()
	} else if refuseUnverifiedImplied {
		return opts, errors.New("-refuse-unverified-implied applies to a ttl or api-json input: it is the input whose implied relationships are checked against its record")
	}
	if includeImplied && (to == convert.FormatTurtle || to == convert.FormatAPIJSON) {
		opts.InclusionRecord = func(record []byte) error {
			conversionInclusionRecord = record
			return nil
		}
	}
	if keepLineBreaks && (from != convert.FormatSysML || to != convert.FormatSysML) {
		return opts, errors.New("-keep-line-breaks applies to -convert sysml or kerml of a model in that notation")
	}
	opts.KeepLineBreaks = keepLineBreaks
	conversionLibraryReferences = nil
	if libraryReferencesPath != "" {
		opts.LibraryReferences = func(refs []export.APIJSONLibraryReference) { conversionLibraryReferences = refs }
	}
	if idForm == "" {
		// The normative schema's "@id" is a uuid; an FMU is converted through the notation.
		if interchangeForm && (from == convert.FormatSysML || from == convert.FormatFMU) {
			opts.ID = export.IDUUID
		}
		return opts, nil
	}
	if from != convert.FormatSysML || (to != convert.FormatTurtle && to != convert.FormatAPIJSON) {
		return opts, fmt.Errorf("-id applies to -convert ttl or api-json from SysML notation")
	}
	form, ok := export.ParseIDForm(idForm)
	if !ok {
		return opts, fmt.Errorf("-id wants qualified or uuid, not %q", idForm)
	}
	opts.ID = form
	return opts, nil
}

// writeProduced writes what write produces to stdout or the -o file and reports the
// file. The file is staged from the stream, so a large output is never held whole.
func writeProduced(to convert.Format, write func(io.Writer) error) error {
	return writeProducedBeside(to, write, func(*besideOutput) error { return nil })
}

// writeProducedBeside is writeProduced for an output with more to write beside
// it, which stage stages: it lands with the rest once the output has.
func writeProducedBeside(to convert.Format, write func(io.Writer) error, stage func(*besideOutput) error) error {
	replacedRecord, err := replacedInclusionRecord(to)
	if err != nil {
		return err
	}
	// What is written beside the output is staged while the output is, and lands once the output
	// has: a conversion that cannot write one of them changes none of them.
	var beside besideOutput
	complete := func(out io.Writer) error {
		beside.discard()
		// Staged ahead of the output, so an output written in place is not written when this cannot be.
		if err := stage(&beside); err != nil {
			return err
		}
		var produced bytes.Buffer
		if replacedRecord != nil {
			out = io.MultiWriter(out, &produced)
		}
		if err := write(out); err != nil {
			return err
		}
		if err := beside.stageLibraryReferences(); err != nil {
			return err
		}
		return beside.stageInclusionRecord(replacedRecord, produced.Bytes())
	}
	if outputPath == "" {
		// Buffered whole, so a conversion that fails writes nothing to the stream.
		var out bytes.Buffer
		if err := complete(&out); err != nil {
			beside.discard()
			return err
		}
		if _, err := os.Stdout.Write(out.Bytes()); err != nil {
			beside.discard()
			return err
		}
		return beside.commit()
	}
	replaced, written, err := export.WriteFileFrom(outputPath, complete)
	if err != nil {
		beside.discard()
		return err
	}
	if err := beside.commit(); err != nil {
		return err
	}
	reportConversion(outputPath, to, written, replaced)
	return nil
}

// besideOutput is what a conversion writes beside its output, staged until the output is written.
type besideOutput struct {
	staged  []*export.Staged
	notices []string
	// remove is the record of the output this one replaces, where this output is not what it describes.
	remove string
	// through is what is written into its destination as it stands: one that is not a file, or a
	// writable file in a directory that takes no file beside it.
	through []throughWrite
}

type throughWrite struct {
	path string
	data []byte
}

// stage stages data for path, or holds it to write in place where path is a writable file whose
// directory refuses the staged one, as the output itself is written there (export.WriteFileFrom).
func (b *besideOutput) stage(path string, data []byte) error {
	s, err := export.Stage(path, data)
	if err == nil {
		b.staged = append(b.staged, s)
		return nil
	}
	if info, statErr := os.Stat(path); errors.Is(err, os.ErrPermission) && statErr == nil && info.Mode().IsRegular() {
		b.through = append(b.through, throughWrite{path, data})
		return nil
	}
	return err
}

func (b *besideOutput) discard() {
	for _, s := range b.staged {
		s.Discard()
	}
	*b = besideOutput{}
}

func (b *besideOutput) commit() error {
	staged, notices, remove, through := b.staged, b.notices, b.remove, b.through
	*b = besideOutput{}
	for _, w := range through {
		if _, err := export.WriteFile(w.path, w.data); err != nil {
			for _, s := range staged {
				s.Discard()
			}
			return err
		}
	}
	for i, s := range staged {
		if err := s.Commit(); err != nil {
			for _, rest := range staged[i+1:] {
				rest.Discard()
			}
			return err
		}
	}
	if remove != "" {
		if err := os.Remove(remove); err != nil {
			return fmt.Errorf("removing the inclusion record of the output %s replaces: %w", outputPath, err)
		}
		notices = append(notices, fmt.Sprintf("removed %s: the record of an earlier output that included implied relationships", remove))
	}
	for _, notice := range notices {
		fmt.Fprintln(os.Stderr, notice)
	}
	return nil
}

// inclusionRecordPath is where the provenance record of the -o file is written: beside the
// regular file the output lands on; empty for output that is not one.
func inclusionRecordPath() string {
	if outputPath == "" {
		return ""
	}
	target, info, err := export.Destination(outputPath)
	if err != nil || (info != nil && !info.Mode().IsRegular()) {
		return ""
	}
	return target + export.InclusionRecordSuffix
}

// checkInclusionRecordPath refuses a conversion whose provenance record would replace a model input, the output or the -library-references table.
func checkInclusionRecordPath(inputs []string, to convert.Format) error {
	if !includeImplied || (to != convert.FormatTurtle && to != convert.FormatAPIJSON) {
		return nil
	}
	record := inclusionRecordPath()
	if record == "" {
		return nil
	}
	for _, path := range append(slices.Clone(inputs), outputPath, libraryReferencesPath) {
		if path != "" && path != "-" && samePath(record, path) {
			return fmt.Errorf("-include-implied writes its record to %s, which names %s; the record must not replace a model input, the output or the -library-references table", record, path)
		}
	}
	return nil
}

// stageInclusionRecord stages the provenance record of an output including implied relationships
// beside the -o file; output that is not a file has nothing to write it beside, which a notice says.
// An output with no record of its own keeps the one beside it only while it is the model and the
// implied relationships that record describes.
func (b *besideOutput) stageInclusionRecord(replaced *export.InclusionRecord, produced []byte) error {
	record := conversionInclusionRecord
	conversionInclusionRecord = nil
	path := inclusionRecordPath()
	switch {
	case record == nil:
		if replaced != nil && replaced.VerifyModel(produced) != nil {
			b.remove = path
		}
	case path == "":
		b.notices = append(b.notices, "note: "+convert.InclusionRecordOmittedNotice)
	default:
		if err := b.stage(path, record); err != nil {
			return fmt.Errorf("writing the inclusion record of %s: %w", outputPath, err)
		}
		b.notices = append(b.notices, fmt.Sprintf("wrote %s: what requires each included implied relationship", path))
	}
	return nil
}

func reportConversion(path string, to convert.Format, written int64, replaced bool) {
	what := ""
	if replaced {
		what = ", replaced the existing file"
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%s, %d bytes%s)\n", path, to, written, what)
}

// layoutMisuse reports why -layout would be lost: the export must not name a
// file the run rewrites.
func layoutMisuse(input string) error {
	switch {
	case layoutPath == "":
		return nil
	case outputPath != "" && samePath(layoutPath, outputPath):
		return fmt.Errorf("-layout and -o both name %s; the model would replace the layout export", outputPath)
	case migrationReport != "" && samePath(layoutPath, migrationReport):
		return fmt.Errorf("-layout and -migration-report both name %s; the report would replace the layout export", migrationReport)
	case migrationResults != "" && samePath(layoutPath, migrationResults):
		return fmt.Errorf("-layout and -migration-results both name %s; the results would replace the layout export", migrationResults)
	case input != "-" && samePath(layoutPath, input):
		return fmt.Errorf("-layout names the model being migrated, %s; the migration would replace it", input)
	}
	return nil
}

// migrationResultsMisuse reports why -migration-results would be lost: the
// sidecar must not replace the model or the report.
func migrationResultsMisuse(input string) error {
	switch {
	case migrationResults == "":
		return nil
	case outputPath != "" && samePath(migrationResults, outputPath):
		return fmt.Errorf("-migration-results and -o both name %s; the results would be replaced by the model", outputPath)
	case migrationReport != "" && samePath(migrationResults, migrationReport):
		return fmt.Errorf("-migration-results and -migration-report both name %s; the results would be replaced by the report", migrationReport)
	case input != "-" && samePath(migrationResults, input):
		return fmt.Errorf("-migration-results names the model being migrated, %s; the results would replace it", input)
	}
	return nil
}

// samePath reports whether a and b name one file, following symbolic links,
// including a dangling link to a file neither has written yet.
func samePath(a, b string) bool {
	if fa, err := os.Stat(a); err == nil {
		if fb, err := os.Stat(b); err == nil {
			return os.SameFile(fa, fb)
		}
	}
	ra, errA := resolvePath(a)
	rb, errB := resolvePath(b)
	return errA == nil && errB == nil && ra == rb
}

// resolvePath returns the absolute path a write to path lands on: every
// symbolic link on the way is followed, whether or not its target exists.
func resolvePath(path string) (string, error) {
	for range 64 {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return filepath.Abs(resolved)
		}
		dir, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return "", err
		}
		path = filepath.Join(dir, filepath.Base(path))
		fi, err := os.Lstat(path)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			return filepath.Abs(path)
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		path = target
	}
	return "", fmt.Errorf("%s: too many levels of symbolic links", path)
}

// parseTargetFormat resolves the value of flag (-convert or -migrate),
// explaining the flag when a file name was passed where a format belongs — the
// spelling -convert used to take.
func parseTargetFormat(value, flag string) (convert.Format, error) {
	f, err := convert.ParseFormat(value)
	if err != nil && namesAFile(value) {
		return 0, fmt.Errorf("%w; %s names the format to write, so write `sysml %s %s ttl`", err, flag, value, flag)
	}
	if err == nil && !f.Writable() {
		return 0, &convert.NotWritableError{Format: f, Migrating: flag == "-migrate"}
	}
	return f, err
}

// namesAFile reports whether the value looks like a path rather than a format
// name: it exists on disk, or is written with a directory or an extension.
func namesAFile(value string) bool {
	if _, err := os.Stat(value); err == nil {
		return true
	}
	return filepath.Ext(value) != "" || filepath.Dir(value) != "."
}

// resolveFormat returns the format named by the flag, or the one the path's
// extension implies. Standard input carries no extension to read it from, so
// -from is the only thing that can name its format.
func resolveFormat(flagValue, path string) (convert.Format, error) {
	if flagValue != "" {
		return convert.ParseFormat(flagValue)
	}
	if project.IsStdin(path) {
		return 0, errors.New("standard input carries no file name to take the format from; name it with -from, as `-from sysml`")
	}
	f, err := convert.FormatOfPath(path)
	return f, convert.Advise(err, "pass -from, or "+convert.ExtensionAdvice)
}

// convertModel converts several notation files as one model, each reference
// from one file to an element another declares linked to that element
// (convert.ConvertModel), to Turtle or the API's JSON element form. The
// options of a single conversion that read or write a branch, migrate a v1
// model or write its images do not apply to it.
// maxInclusionRecordBytes caps the file beside an output that is read to see whether it is its record.
const maxInclusionRecordBytes = 64 << 20

// maxInclusionDifferences caps the differing elements a warning lists; the rest are counted.
const maxInclusionDifferences = 20

// inclusionInput is how a ttl or api-json input including implied relationships is read: against the
// record beside the input file, <input>.prov.ttl, and refused or analyzed again where that does not vouch for it.
func inclusionInput() *convert.InclusionInput {
	in := &convert.InclusionInput{Refuse: refuseUnverifiedImplied, Report: reportInclusion}
	if len(conversionInputs) != 1 || project.IsStdin(conversionInputs[0]) {
		return in
	}
	// The record is beside the file a link leads to, where the conversion that wrote it put it.
	target, info, err := export.Destination(conversionInputs[0])
	if err != nil || info == nil || !info.Mode().IsRegular() {
		return in
	}
	path := target + export.InclusionRecordSuffix
	if info, err = os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return in
	}
	// A record that cannot be read vouches for nothing; an input that includes nothing never asks.
	tooLarge := fmt.Errorf("%s is larger than %d MiB, too large to read as an inclusion record", path, maxInclusionRecordBytes>>20)
	if info.Size() > maxInclusionRecordBytes {
		in.Unread = tooLarge
		return in
	}
	file, err := os.Open(path) // #nosec G304 -- the record is beside the input the command line names
	if err != nil {
		in.Unread = fmt.Errorf("its inclusion record does not read: %w", err)
		return in
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxInclusionRecordBytes+1))
	switch {
	case err != nil:
		in.Unread = fmt.Errorf("its inclusion record does not read: %w", err)
	case len(data) > maxInclusionRecordBytes:
		in.Unread = tooLarge
	default:
		// An empty file is still a record that came with the input, and one that does not read.
		in.Record = append([]byte{}, data...)
	}
	return in
}

// reportInclusion warns of an input whose implied relationships its record does not vouch for, and
// of how they differ from those the model implies when analyzed again.
func reportInclusion(report convert.InclusionReport) {
	input := "the input"
	if len(conversionInputs) == 1 {
		input = inputLabel(conversionInputs[0])
	}
	lead := fmt.Sprintf("warning: %s includes implied relationships that are not verified: %v", input, report.Unverified)
	switch {
	case report.Unrecomputed != nil:
		fmt.Fprintf(os.Stderr, "%s; they could not be compared with those the model implies: %v\n", lead, report.Unrecomputed)
	case report.Differences.Empty():
		fmt.Fprintf(os.Stderr, "%s; analyzed again, the model implies the same ones\n", lead)
	default:
		lines := report.Differences.Lines()
		fmt.Fprintf(os.Stderr, "%s; analyzed again, the model implies others, and the output keeps what the input states; elements that differ: %d\n", lead, len(lines))
		for i, line := range lines {
			if i == maxInclusionDifferences {
				fmt.Fprintf(os.Stderr, "  and %d more\n", len(lines)-i)
				break
			}
			fmt.Fprintf(os.Stderr, "  %s\n", line)
		}
	}
}

// replacedInclusionRecord reads the record an earlier conversion wrote beside the -o file; nil where
// the file there is another's, or the output writes its own record over it. A file too large to read
// is refused either way rather than left as a record or taken for one.
func replacedInclusionRecord(to convert.Format) (*export.InclusionRecord, error) {
	path := inclusionRecordPath()
	if path == "" {
		return nil, nil
	}
	writes := includeImplied && (to == convert.FormatTurtle || to == convert.FormatAPIJSON)
	// The size is that of the file a link there leads to, which is the one a record is written to.
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	for _, other := range append(slices.Clone(conversionInputs), libraryReferencesPath) {
		if other != "" && other != "-" && samePath(path, other) {
			return nil, nil
		}
	}
	tooLarge := fmt.Errorf("%s is larger than %d MiB, too large to read as the inclusion record of the output %s replaces; remove it or write the output elsewhere", path, maxInclusionRecordBytes>>20, outputPath)
	if info.Size() > maxInclusionRecordBytes {
		return nil, tooLarge
	}
	if writes {
		// The output's own record is written over the one there.
		return nil, nil
	}
	if link, err := os.Lstat(path); err != nil || !link.Mode().IsRegular() {
		// A link is not a record an earlier conversion wrote here.
		return nil, nil
	}
	file, err := os.Open(path) // #nosec G304 -- the record is beside the output the command line names
	if err != nil {
		return nil, fmt.Errorf("reading %s, which may be the inclusion record of the output %s replaces: %w", path, outputPath, err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxInclusionRecordBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s, which may be the inclusion record of the output %s replaces: %w", path, outputPath, err)
	}
	if len(data) > maxInclusionRecordBytes {
		return nil, tooLarge
	}
	record, err := export.ParseInclusionRecord(data)
	if err != nil {
		// Not a record of this tool's: nothing an earlier conversion left here.
		return nil, nil
	}
	return record, nil
}

func convertModel(files []string, to convert.Format) (int, error) {
	if len(modelChecks.records) > 0 || migrationReport != "" || migrationResults != "" || syncState != "" {
		return 0, errors.New("a model of several files converts on its own: -record, -migration-report, -migration-results and -sync-state take one file")
	}
	if outputPath != "" {
		if _, isURL, err := branchURL(outputPath); err != nil {
			return 0, err
		} else if isURL {
			return 0, fmt.Errorf("-o %s: a model of several files is written to a file; a repository branch is pushed from one file", outputPath)
		}
	}
	for _, file := range files {
		if _, isURL, err := branchURL(file); err != nil || isURL {
			return 0, fmt.Errorf("%s: a model of several files converts files, not a repository branch", file)
		}
		from, err := resolveFormat(fromFormat, file)
		if err != nil {
			return 0, err
		}
		if from != convert.FormatSysML {
			return 0, fmt.Errorf("%s: a model of several files converts SysML or KerML notation, not %s", file, from)
		}
		if outputPath != "" && samePath(outputPath, file) {
			return 0, fmt.Errorf("-o names one of the model's files, %s; the %s would replace it", file, to)
		}
	}
	inputs := make([]convert.Input, 0, len(files))
	for _, file := range files {
		name, data, err := project.ReadFile(file)
		if err != nil {
			return 0, err
		}
		inputs = append(inputs, convert.Input{Name: name, Data: data})
	}
	for _, notice := range convert.Notices(convert.FormatSysML, to) {
		fmt.Fprintf(os.Stderr, "note: %s\n", notice)
	}
	reportImpliedOmitted(to)
	opts, err := convertOptions(convert.FormatSysML, to)
	if err != nil {
		return 0, err
	}
	err = writeProduced(to, func(out io.Writer) error { return convert.ConvertModelTo(out, inputs, to, opts) })
	if err != nil {
		return 0, err
	}
	return exitHolds, nil
}

func checkLibraryReferencesPath(inputs []string) error {
	if libraryReferencesPath == "" {
		return nil
	}
	for _, path := range append(slices.Clone(inputs), outputPath) {
		if path != "" && path != "-" && samePath(libraryReferencesPath, path) {
			return fmt.Errorf("-library-references names %s; the table must not replace a model input or output", path)
		}
	}
	return nil
}

func (b *besideOutput) stageLibraryReferences() error {
	if libraryReferencesPath == "" {
		return nil
	}
	libraryReferencesWritten = true
	refs := conversionLibraryReferences
	if refs == nil {
		refs = []export.APIJSONLibraryReference{}
	}
	data, err := json.MarshalIndent(refs, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if _, info, err := export.Destination(libraryReferencesPath); err == nil && info != nil && !info.IsDir() && !info.Mode().IsRegular() {
		// A pipe or device has nothing to stage beside: it is written once the output is.
		b.through = append(b.through, throughWrite{libraryReferencesPath, data})
		return nil
	}
	return b.stage(libraryReferencesPath, data)
}

// writeLibraryReferences writes the table of a conversion that wrote no output through writeProduced.
func writeLibraryReferences() error {
	var beside besideOutput
	if err := beside.stageLibraryReferences(); err != nil {
		return err
	}
	return beside.commit()
}

// reportImpliedOmitted says, where -include-implied asks for output in the notation, that it holds no implied relationship.
func reportImpliedOmitted(to convert.Format) {
	if includeImplied && to == convert.FormatSysML {
		fmt.Fprintf(os.Stderr, "note: %s\n", convert.ImpliedOmittedNotice)
	}
}
