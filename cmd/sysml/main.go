// Command sysml is an interactive SysML v2 REPL (spec §13).
package main

import (
	"bytes"
	"flag"
	"fmt"
	_ "github.com/Open-MBEE/OpenSysML/internal/doc/queryexec/elementids" // queries report the elementId the conversion writes
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	engineset "github.com/Open-MBEE/OpenSysML/internal/exec/engines"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/buildinfo"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	_ "github.com/Open-MBEE/OpenSysML/internal/frontend/repl/replext/notation"   // registers the notation REPL commands
	_ "github.com/Open-MBEE/OpenSysML/internal/frontend/repl/replext/positional" // registers the positional REPL commands
	"github.com/Open-MBEE/OpenSysML/internal/frontend/usage"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// errPrefix names the tool in the messages it writes to stderr.
const errPrefix = "sysml:"

var (
	// Version information - set via ldflags during build
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"
	GoVersion = "unknown"
)

// build is what this binary reports about itself: the linker's stamps, or the
// module version and VCS metadata the toolchain recorded when none were passed.
func build() buildinfo.Info {
	return buildinfo.Resolve(buildinfo.Stamps{Version: Version, Commit: Commit, BuildTime: BuildTime, GoVersion: GoVersion})
}

// sessionCompleter completes prompt input from the session: meta commands,
// declared and library names, and file paths after %load and %save.
type sessionCompleter struct{ sess *repl.Session }

// Do answers a tab press with the remainder of each candidate, as readline's
// AutoCompleter expects, and how many runes of the word were already typed.
func (c *sessionCompleter) Do(line []rune, pos int) ([][]rune, int) {
	if pos < 0 || pos > len(line) {
		pos = len(line)
	}
	comp := c.sess.Complete(string(line), len(string(line[:pos])))
	out := make([][]rune, 0, len(comp.Candidates))
	for _, cand := range comp.Candidates {
		out = append(out, []rune(strings.TrimPrefix(cand, comp.Prefix)))
	}
	return out, utf8.RuneCountInString(comp.Prefix)
}

// historyPath returns the file the prompt keeps its history in:
// $XDG_STATE_HOME/sysml/history when that is set, and ~/.sysml_history
// otherwise. It returns "" when neither can be written, which leaves the
// history in memory for the session rather than failing the prompt.
func historyPath() string {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		if path, ok := writableFile(filepath.Join(dir, "sysml"), "history"); ok {
			return path
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	path, ok := writableFile(home, ".sysml_history")
	if !ok {
		return ""
	}
	return path
}

// writableFile returns the path of name in dir, creating dir and confirming the
// file can be appended to.
func writableFile(dir, name string) (string, bool) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false
	}
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", false
	}
	if f.Close() != nil {
		return "", false
	}
	return path, true
}

// CLI flags
var (
	evalExprs                   stringSlice
	helpAsked                   helpFlag
	showMan                     bool
	showVersion                 bool
	debugMode                   bool
	quietMode                   bool
	traceMode                   bool
	renderRuns                  stringSlice
	schedule                    schedulePolicy
	listEngines                 bool
	metaclassGraph              bool
	metamodelTable              bool
	explainCodes                codeNames
	probeEngines                bool
	engine                      engineSelection
	jobsFlag                    jobsSetting
	convertFormat               string
	libraryReferencesPath       string
	includeLibraryStubs         bool
	inheritedMembers            bool
	interchangeForm             bool
	includeImplied              bool
	rdfProfile                  rdfProfileSelection
	refuseUnverifiedImplied     bool
	keepLineBreaks              bool
	formatCheck                 bool
	conversionLibraryReferences []export.APIJSONLibraryReference
	conversionInclusionRecord   []byte
	// conversionInputs are the files a conversion reads, and libraryReferencesWritten whether its table was written with its output.
	conversionInputs         []string
	libraryReferencesWritten bool
	stdlibModel              bool
	migrateFormat            string
	bundleDir                string
	unbundleFile             string
	queryText                string
	asViewPath               string
	outputPath               string
	fromFormat               string
	idForm                   string
	migrationReport          string
	migrationResults         string
	layoutPath               string
	imageBaseURL             string
	renderView               string
	importDiagramPath        string
	importView               string
	dryRun                   bool
	importStructure          bool
	drawioLibrary            bool
	graphsSubject            string
	renderAllDir             string
	renderForm               string
	renderPalette            string
	renderLink               string
	renderLimit              int
	renderUnplaced           string
	renderCompartments       string
	renderRoles              string
	renderStyle              string
	renderPorts              string
	renderLines              string
	renderDirection          string
	renderShow               string
	renderDepth              int
	renderOverlay            string
	renderDoc                string
	listWhat                 string
	listKinds                string
	listForm                 string
	renderDocsDir            string
	docForm                  string
	diagramForm              string
	pdfEngine                string
	pdfTitlePage             bool
	pdfTOC                   bool
	pdfNumbering             bool
	docNumberFigures         bool
	htmlCSS                  stringSlice
	htmlNoCSS                bool
	htmlShowCSS              bool
	htmlFragment             bool
	htmlMermaid              string
	htmlMath                 string
	htmlTheme                string
	strictMode               bool
	portableMode             bool
	migrateProjectID         string
	disabledLints            lintList
	enabledLints             lintList
	libraryRoots             pathList
	noRecordCache            bool
	modelChecks              checks
	compileCalc              string
	compileTarget            string
	compileSource            bool

	syncDiffWith         string
	syncApplyTo          string
	syncBase             string
	syncState            string
	syncConfirmDeletes   bool
	syncConfirmViewExits bool
	syncMintIDs          bool
	syncAnnotate         string
)

// budgets holds the run bounds the environment resolves to, read once at startup.
var budgets = runtime.DefaultBudgets()

// engines holds the registry the environment resolves to: the build's engines, one
// `tool:<name>` per entry of OPENSYSML_TOOLS and one engine per entry of OPENSYSML_ENGINES.
var engines = engineset.Default()

// unitSystem is -unit-system: none unless the flag names a system.
var unitSystem unitSystemSelection

// resolveEngines reads the manifests into engines; a manifest that cannot be read, or
// that lies under the working directory the models are read from, is reported at startup
// like a bad run bound.
func resolveEngines() error {
	var workspaces []string
	if cwd, err := os.Getwd(); err == nil {
		workspaces = append(workspaces, cwd)
	}
	registry, err := engineset.DefaultFromEnv(workspaces...)
	if err != nil {
		return err
	}
	engines = registry
	return nil
}

// jobs is how many runs of one plan go concurrently: -jobs when given, else
// OPENSYSML_JOBS, else one per CPU the memory available allows; read once at startup.
var jobs = analysis.DefaultJobs()

// jobsSetting is -jobs as written, rejected where it is parsed so a value below one is
// reported at startup rather than at the first check.
type jobsSetting struct {
	value int
	text  string
}

func (j *jobsSetting) String() string { return j.text }

func (j *jobsSetting) Set(value string) error {
	n, err := analysis.ParseJobs("-jobs", value)
	if err != nil {
		return err
	}
	j.value, j.text = n, value
	return nil
}

// schedulePolicy is -schedule as written: the policy every run resolves its
// choice points under, rejected where it is parsed so a misspelling is reported
// at startup rather than run under the default.
type schedulePolicy struct {
	value runtime.SchedulePolicy
	text  string
}

func (s *schedulePolicy) String() string { return s.text }

func (s *schedulePolicy) Set(value string) error {
	policy, err := runtime.ParseSchedulePolicy(value)
	if err != nil {
		return err
	}
	s.value, s.text = policy, value
	return nil
}

// unitSystemSelection is -unit-system as written: the unit system computed quantities are
// reported in, rejected where it is parsed so an unknown name is reported at startup.
type unitSystemSelection struct {
	system semantics.UnitSystem
}

func (u *unitSystemSelection) String() string { return string(u.system) }

func (u *unitSystemSelection) Set(value string) error {
	system, err := semantics.ParseUnitSystem(value)
	if err != nil {
		return err
	}
	if system == semantics.UnitSystemNone {
		return fmt.Errorf("name a unit system: %s or %s", semantics.UnitSystemSI, semantics.UnitSystemUSCustomary)
	}
	u.system = system
	return nil
}

// rdfProfileSelection is -rdf-profile as written: the convention Turtle output states properties in.
type rdfProfileSelection struct {
	profile convert.RDFProfile
}

func (r *rdfProfileSelection) String() string { return r.profile.String() }

func (r *rdfProfileSelection) Set(value string) error {
	profile, err := convert.ParseRDFProfile(value)
	if err != nil {
		return err
	}
	r.profile = profile
	return nil
}

// engineSelection is -engine as written: the engine every question is put to,
// rejected where it is parsed so a name no engine is registered under is
// reported at startup rather than at the first check.
type engineSelection struct {
	text string
}

func (e *engineSelection) String() string { return e.text }

func (e *engineSelection) Set(value string) error {
	if _, err := engines.Select(value); err != nil {
		return err
	}
	e.text = value
	return nil
}

// stringSlice is a custom flag type for multiple values
type stringSlice []string

func (s *stringSlice) String() string {
	return strings.Join(*s, ", ")
}

func (s *stringSlice) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func main() {
	stopping.onSignal()
	os.Exit(stopping.settle(runCLI()))
}

// resolveJobs is the jobs the run goes under: -jobs when given, else what
// OPENSYSML_JOBS holds, reported when that is not a positive integer.
func resolveJobs() (int, error) {
	if flagGiven("jobs") {
		return jobsFlag.value, nil
	}
	return analysis.JobsFromEnv()
}

// modelRunRequested reports whether the run asked for work over a model (a rendering,
// conversion, migration, sync, query, graph, evaluation, check or listing).
func modelRunRequested() bool {
	return renderDoc != "" || renderDocsDir != "" || renderView != "" || renderAllDir != "" ||
		convertFormat != "" || migrateFormat != "" || syncDiffWith != "" || syncApplyTo != "" ||
		queryText != "" || graphsSubject != "" || len(evalExprs) > 0 || modelChecks.requested() ||
		listWhat != "" || listKinds != "" || listForm != ""
}

// operations are the flags outside modelRunRequested and rewritesModel that each ask
// for work of their own, read by value: one switched off or given empty asks for
// none. A new one belongs here, so a mode that is the whole run refuses it.
var operations = map[string]func() bool{
	"html-default-css": func() bool { return htmlShowCSS },
	"metaclass-graph":  func() bool { return metaclassGraph },
	"metamodel-table":  func() bool { return metamodelTable },
	"bundle":           func() bool { return bundleDir != "" },
	"unbundle":         func() bool { return unbundleFile != "" },
	"compile":          func() bool { return compileCalc != "" },
	"import-diagram":   func() bool { return importDiagramPath != "" },
	"import":           func() bool { return slices.ContainsFunc(dataImports, func(path string) bool { return path != "" }) },
}

// anotherOperation reports whether the run asked for work beyond the flags named,
// which a mode that is the whole run would otherwise leave undone without a word.
func anotherOperation(own ...string) bool {
	if modelRunRequested() || rewritesModel() {
		return true
	}
	for name, asked := range operations {
		if !slices.Contains(own, name) && asked() {
			return true
		}
	}
	return false
}

// flagGiven reports whether the run named this flag, which an empty value
// cannot be told apart from otherwise.
func flagGiven(name string) bool {
	given := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			given = true
		}
	})
	return given
}

// printUsage writes the whole help for the flags of fs to w.
func printUsage(w io.Writer, fs *flag.FlagSet) {
	doc().WriteText(w, fs)
}

// printHelp writes the short help, or for a topic its options and notes, and
// returns the exit status: a name that is no topic is a misuse.
func printHelp(w io.Writer, fs *flag.FlagSet, asked helpFlag) int {
	if !asked.named {
		doc().WriteSummary(w, fs)
		return exitHolds
	}
	// The topic is written whole or not at all, so a misuse leaves stdout empty.
	var out bytes.Buffer
	if err := doc().WriteTopic(&out, fs, asked.topic); err != nil {
		fmt.Fprintln(os.Stderr, errPrefix, err)
		return 2
	}
	_, _ = w.Write(out.Bytes())
	return exitHolds
}

// printMan writes the command's manual page, rendered from the same description
// the help is, so the shipped page cannot document a different command.
func printMan(w io.Writer) {
	doc().WriteRoff(w, flag.CommandLine, usage.DefaultManMeta())
}

// runCLI carries out what the command line asked for and returns the exit
// status, so a profile started for the run is written before the process exits.
func runCLI() int {
	// A misuse is answered on the error's stream with the synopsis and where the
	// help is, not the help itself, which would bury the error.
	flag.Usage = func() { doc().WriteHint(flag.CommandLine.Output()) }

	// The tool manifest is read before the flags, since -engine is checked against its engines.
	if err := resolveEngines(); err != nil {
		fmt.Fprintln(os.Stderr, errPrefix, err)
		return 2
	}
	registerFlags(flag.CommandLine)
	if err := flag.CommandLine.Parse(permuteArgs(flag.CommandLine, os.Args[1:])); err != nil {
		// flag.CommandLine exits on error; unreachable unless that changes.
		return 2
	}
	if err := omittedUse(flag.CommandLine); err != nil {
		return fail(err)
	}

	// A reference question is asked alone, so it is refused here, before the help,
	// the manual or a trace check is given in its place.
	if status, refused := refuseBesideReference(); refused {
		return status
	}

	// Help that was asked for is the result of the run: it belongs on stdout, where
	// it can be piped, and the run did what was asked.
	if helpAsked.given {
		return printHelp(os.Stdout, flag.CommandLine, helpAsked)
	}

	// The page asked for is the result of the run, like the help.
	if showMan {
		printMan(os.Stdout)
		return exitHolds
	}

	if debugMode && quietMode {
		fmt.Fprintln(os.Stderr, "sysml: -debug and -quiet are mutually exclusive")
		return 2
	}

	// Conformance is a standalone check: do not let an unrelated mode
	// take precedence and leave the observations unchecked.
	if flagGiven(checkTraceFlag) {
		return conformCLI(flag.CommandLine, modelChecks)
	}

	stopProfiling, err := startProfiling()
	if err != nil {
		fmt.Fprintln(os.Stderr, errPrefix, err)
		return 2
	}
	defer stopProfiling()

	// The reference is carried by the build too, or fetched by a release's tag: it
	// is answered without a model, and the run ends there. It goes first of the
	// model-free answers so that none of them is given in its place.
	if status, asked := answerReference(flag.Args()); asked {
		return status
	}

	// Handle version flag
	if showVersion {
		fmt.Print(build().Report("sysml"))
		return 0
	}

	// The shape library is the build's too: the kinds its import declares, drawn as its export draws them.
	if drawioLibrary {
		fmt.Print(view.DrawioLibrary())
		return 0
	}

	// A diagnostic code is a property of the build too: it is explained without a
	// model, and the run ends there.
	if explainCodes.given {
		// An -explain run reads no model, so every positional word is a code too.
		return explainDiagnostics(os.Stdout, os.Stderr, append(explainCodes.codes, flag.Args()...))
	}

	// The engines a build knows are a property of the build, like its version, so
	// they are listed without a model and the run ends there.
	if listEngines {
		if probeEngines {
			writeLines(os.Stdout, analysis.Lines(engines.Probed()))
		} else {
			writeLines(os.Stdout, analysis.Lines(engines.Listings()))
		}
		return exitHolds
	}
	if probeEngines {
		fmt.Fprintln(os.Stderr, "sysml: -probe goes with -engines; it starts each external engine once to check it against its manifest")
		return 2
	}

	// A mode asked for with an empty value is a misuse, not an absent flag: it
	// would otherwise silently run the REPL instead of the query.
	if flagGiven("query") && queryText == "" {
		fmt.Fprintln(os.Stderr, `sysml: -query is empty; give it OSLC Query text, as -query 'sysml:name="battery"'`)
		return 2
	}
	if flagGiven("as-view") && (asViewPath == "" || queryText == "" && len(modelChecks.queries) == 0) {
		fmt.Fprintln(os.Stderr, "sysml: -as-view names the file the answer of -run-query, -run-inline-query or -query is written to as a QVTSView::QueryResult view, or - to print it in place of the rows, as -run-query Heavy -as-view heavy.sysml")
		return 2
	}
	if flagGiven("graphs") && graphsSubject == "" {
		fmt.Fprintln(os.Stderr, "sysml: -graphs is empty; name the action or state machine to export, as -graphs Pipeline::terrain")
		return 2
	}
	if flagGiven("html-theme") && htmlTheme == "" {
		fmt.Fprintln(os.Stderr, "sysml: -html-theme is empty; name one of the themes: "+strings.Join(docrender.Themes(), ", "))
		return 2
	}
	if flagGiven("html-mermaid") && htmlMermaid == "" {
		fmt.Fprintln(os.Stderr, "sysml: -html-mermaid is empty; give it cdn or the URL of a Mermaid script")
		return 2
	}
	if flagGiven("html-math") && htmlMath == "" {
		fmt.Fprintln(os.Stderr, "sysml: -html-math is empty; give it cdn or the URL of a MathJax script")
		return 2
	}

	// A rule package named empty asks for no package, which checks nothing; one
	// named asks for the self-check it is applied under.
	for _, name := range modelChecks.selfCheckPackages {
		if strings.TrimSpace(name) == "" {
			fmt.Fprintln(os.Stderr, "sysml: -self-check-package needs a package name; write `sysml model.sysml -self-check-package Acme::ModelingRules`")
			return 2
		}
	}
	if len(modelChecks.selfCheckPackages) > 0 {
		modelChecks.selfCheck = true
	}

	// Get positional arguments (files to load)
	args := flag.Args()

	if flagGiven("render-run") {
		if message := runRenderModeMisuse(); message != "" {
			fmt.Fprintln(os.Stderr, errPrefix, message)
			return 2
		}
		if _, err := runRenderTargetsFromFlags(); err != nil {
			fmt.Fprintln(os.Stderr, errPrefix, err)
			return 2
		}
	}

	if flagGiven("import-diagram") && importDiagramPath == "" {
		fmt.Fprintln(os.Stderr, "sysml: -import-diagram needs the draw.io file to import")
		return 2
	}
	if importView != "" && importDiagramPath == "" {
		fmt.Fprintln(os.Stderr, "sysml: -view names the page -import-diagram reads; name the file with -import-diagram")
		return 2
	}
	if rewritesModel() {
		if message := rewriteMisuse(); message != "" {
			fmt.Fprintln(os.Stderr, "sysml: "+message)
			return 2
		}
	}
	if dryRun && importDiagramPath == "" && !rewritesModel() {
		fmt.Fprintln(os.Stderr, "sysml: -dry-run shows what -import-diagram, -fix, -rename, -extract-definition or -inline-definition would write; give one of them")
		return 2
	}
	if importStructure && importDiagramPath == "" {
		fmt.Fprintln(os.Stderr, "sysml: -import-structure lets -import-diagram author the model; name the file with -import-diagram")
		return 2
	}
	if renderForm != "" && renderView == "" && renderAllDir == "" && len(renderRuns) == 0 {
		fmt.Fprintln(os.Stderr, "sysml: -render-form is the form -render or -render-all writes; name the view to render with -render or a directory with -render-all")
		return 2
	}
	if renderPalette != "" && renderView == "" && renderAllDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-palette is the palette -render or -render-all fills DOT, Mermaid, PlantUML, D2 or drawio with; name the view to render with -render or a directory with -render-all")
		return 2
	}
	if renderOverlay != "" && renderView == "" && renderAllDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-overlay is what -render or -render-all draws over a requirement rendering's structure; name the view to render with -render or a directory with -render-all")
		return 2
	}
	if renderLink != "" && renderView == "" && renderAllDir == "" && renderDoc == "" && renderDocsDir == "" && len(renderRuns) == 0 {
		fmt.Fprintln(os.Stderr, "sysml: -render-link links rendered elements to their source; name what to render with -render, -render-all, -render-document, -render-documents or -render-run")
		return 2
	}
	if renderPorts != "" && renderView == "" && renderAllDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-ports is how much of a part's ports -render or -render-all draws on an interconnection or mixed rendering; name the view to render with -render or a directory with -render-all")
		return 2
	}
	if renderLines != "" && renderView == "" && renderAllDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-lines is how the dot or plantuml form of -render or -render-all routes its edges; name the view to render with -render or a directory with -render-all")
		return 2
	}
	if renderDirection != "" && renderView == "" && renderAllDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-direction is the direction a graph-shaped form of -render or -render-all flows in; name the view to render with -render or a directory with -render-all")
		return 2
	}
	if renderCompartments != "" && renderView == "" && renderAllDir == "" && renderDoc == "" && renderDocsDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-compartments folds a tree's owned members into compartment rows; name what to render with -render, -render-all, -render-document or -render-documents")
		return 2
	}
	if renderRoles != "" && renderView == "" && renderAllDir == "" && renderDoc == "" && renderDocsDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-roles is how the actors and subjects cases share are drawn; name what to render with -render, -render-all, -render-document or -render-documents")
		return 2
	}
	if renderUnplaced != "" && renderView == "" && renderAllDir == "" && renderDoc == "" && renderDocsDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-unplaced places the unplaced nodes of a positioned DOT drawing; name what to render with -render, -render-all, -render-document or -render-documents")
		return 2
	}
	if renderStyle != "" && renderView == "" && renderAllDir == "" && renderDoc == "" && renderDocsDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-style is the drawing style of a DOT or Mermaid diagram; name what to render with -render, -render-all, -render-document or -render-documents")
		return 2
	}
	if renderShow != "" && renderView == "" && renderAllDir == "" && renderDoc == "" && renderDocsDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-show is the optional notation elements a diagram draws; name what to render with -render, -render-all, -render-document or -render-documents")
		return 2
	}
	if renderDepth != 0 && renderView == "" && renderAllDir == "" {
		fmt.Fprintln(os.Stderr, "sysml: -render-depth is how many levels of nested elements a diagram draws below each exposed element; name what to render with -render or -render-all")
		return 2
	}
	if renderLimit != 0 && len(renderRuns) == 0 {
		fmt.Fprintln(os.Stderr, "sysml: -render-limit bounds how many spans or messages a run rendering draws; name the rendering with -render-run")
		return 2
	}
	if renderLimit < 0 {
		fmt.Fprintf(os.Stderr, "sysml: -render-limit must be a positive count, not %d\n", renderLimit)
		return 2
	}
	if renderDepth < 0 {
		fmt.Fprintf(os.Stderr, "sysml: -render-depth: %v\n", &view.DepthError{Value: fmt.Sprint(renderDepth)})
		return 2
	}

	// The default stylesheet is asked for on its own; it needs no model, and
	// writing it is the whole run, so it cannot stand in for another.
	if htmlShowCSS {
		switch {
		case len(args) > 0:
			fmt.Fprintln(os.Stderr, "sysml: -html-default-css writes the default stylesheet, which no model shapes; ask for it without model files")
			return 2
		case anotherOperation("html-default-css"):
			fmt.Fprintln(os.Stderr, "sysml: -html-default-css writes the default stylesheet and nothing else; ask for it in its own run")
			return 2
		case docForm != "" || diagramForm != "" || pdfEngine != "" || pdfTitlePage || pdfTOC || pdfNumbering || docNumberFigures || htmlPageFlagsGiven():
			fmt.Fprintln(os.Stderr, "sysml: -html-default-css writes the default stylesheet itself; the document and stylesheet options shape a rendered document, not the sheet")
			return 2
		case fromFormat != "" || strictMode || syncBase != "" || syncState != "" ||
			syncConfirmDeletes || syncConfirmViewExits || syncMintIDs || syncAnnotate != "":
			fmt.Fprintln(os.Stderr, "sysml: -html-default-css writes the default stylesheet, which reads no input; the input and repository options do not apply")
			return 2
		}
		if err := runDefaultStylesheet(); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	// The metaclass hierarchy is a property of the pinned metamodel, not of any
	// model; writing it is the whole run, so it cannot stand in for another.
	if metaclassGraph {
		switch {
		case len(args) > 0:
			fmt.Fprintln(os.Stderr, "sysml: -metaclass-graph writes the metaclass hierarchy of the pinned metamodel, which no model shapes; ask for it without model files")
			return 2
		case anotherOperation("metaclass-graph"):
			fmt.Fprintln(os.Stderr, "sysml: -metaclass-graph writes the metaclass hierarchy and nothing else; ask for it in its own run")
			return 2
		case docForm != "" || diagramForm != "" || pdfEngine != "" || pdfTitlePage || pdfTOC || pdfNumbering || docNumberFigures || htmlPageFlagsGiven() ||
			fromFormat != "" || strictMode || syncBase != "" || syncState != "" ||
			syncConfirmDeletes || syncConfirmViewExits || syncMintIDs || syncAnnotate != "":
			fmt.Fprintln(os.Stderr, "sysml: -metaclass-graph writes the metaclass hierarchy, which reads no input; the input, repository and document options do not apply")
			return 2
		}
		if err := writeMetaclassGraph(); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	// The metamodel table is likewise a property of the pin: one JSON record of
	// every metaclass, property and enumeration, for generators outside this module.
	if metamodelTable {
		switch {
		case len(args) > 0:
			fmt.Fprintln(os.Stderr, "sysml: -metamodel-table writes the pinned metamodel's table, which no model shapes; ask for it without model files")
			return 2
		case anotherOperation("metamodel-table"):
			fmt.Fprintln(os.Stderr, "sysml: -metamodel-table writes the metamodel table and nothing else; ask for it in its own run")
			return 2
		case docForm != "" || diagramForm != "" || pdfEngine != "" || pdfTitlePage || pdfTOC || pdfNumbering || docNumberFigures || htmlPageFlagsGiven() ||
			fromFormat != "" || strictMode || syncBase != "" || syncState != "" ||
			syncConfirmDeletes || syncConfirmViewExits || syncMintIDs || syncAnnotate != "":
			fmt.Fprintln(os.Stderr, "sysml: -metamodel-table writes the metamodel table, which reads no input; the input, repository and document options do not apply")
			return 2
		}
		if err := writeMetamodelTable(); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if renderDoc == "" && renderDocsDir == "" &&
		(docForm != "" || diagramForm != "" || pdfEngine != "" || pdfTitlePage || pdfTOC || pdfNumbering || docNumberFigures || htmlFlagsGiven()) {
		fmt.Fprintln(os.Stderr, "sysml: -doc-form, -diagram-form, the document options and the stylesheet options apply to -render-document and -render-documents; name the document to render")
		return 2
	}

	if flagGiven("bundle") || flagGiven("unbundle") {
		switch {
		case bundleDir != "" && unbundleFile != "":
			fmt.Fprintln(os.Stderr, "sysml: -bundle writes an archive and -unbundle a directory; ask for one per run")
		case bundleDir == "" && unbundleFile == "":
			fmt.Fprintln(os.Stderr, "sysml: -bundle names the project directory to archive and -unbundle the archive to write out; neither may be empty")
		case len(args) > 0 || anotherOperation("bundle", "unbundle"):
			fmt.Fprintln(os.Stderr, "sysml: -bundle and -unbundle copy a project and load no model; run them on their own")
		default:
			if bundleDir != "" {
				if err := runBundle(bundleDir); err != nil {
					fmt.Fprintf(os.Stderr, "sysml: %v\n", err)
					return exitUnevaluable
				}
			} else if err := runUnbundle(unbundleFile); err != nil {
				fmt.Fprintf(os.Stderr, "sysml: %v\n", err)
				return exitUnevaluable
			}
			return exitHolds
		}
		return 2
	}

	if listWhat == "" && (flagGiven("list-kind") || flagGiven("list-form")) {
		fmt.Fprintln(os.Stderr, "sysml: -list-kind and -list-form shape what -list lists; name what to list, as -list views")
		return 2
	}
	if flagGiven("list") {
		if listWhat == "" {
			fmt.Fprintf(os.Stderr, "sysml: -list is empty; name what to list: %s\n", strings.Join(listTargets(), ", "))
			return 2
		}
		if message := listMisuse(); message != "" {
			fmt.Fprintln(os.Stderr, errPrefix, message)
			return 2
		}
		if modelChecks.requested() {
			return refuse(modelChecks,
				"-list names the model's documents and views and decides nothing about it; check it in its own run")
		}
		if err := runList(args); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if flagGiven("sync-diff") && syncDiffWith == "" {
		fmt.Fprintln(os.Stderr, "sysml: -sync-diff is empty; name the repository graph or endpoint to diff against")
		return 2
	}
	if flagGiven("sync-apply") && syncApplyTo == "" {
		fmt.Fprintln(os.Stderr, "sysml: -sync-apply is empty; name the SysML v2 API endpoint to apply to")
		return 2
	}
	if flagGiven("compile") && compileCalc == "" {
		fmt.Fprintln(os.Stderr, "sysml: -compile is empty; name the calc def to compile, as -compile Pkg::Fib")
		return 2
	}
	if compileCalc == "" && (flagGiven("target") || compileSource) {
		fmt.Fprintln(os.Stderr, "sysml: -target and -source apply to -compile; name the calc def to compile")
		return 2
	}
	if convertFormat != "" && migrateFormat != "" {
		fmt.Fprintln(os.Stderr, "sysml: -convert and -migrate are mutually exclusive: a SysML v1 model is migrated, a v2 model or an RDF graph converted; ask for one per run")
		return 2
	}
	if (flagGiven("library-references") || includeLibraryStubs || inheritedMembers || interchangeForm) && convertFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -library-references, -include-library-stubs, -inherited-members and -interchange require -convert api-json")
		return 2
	}
	if includeImplied && convertFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -include-implied requires -convert")
		return 2
	}
	if flagGiven("rdf-profile") && convertFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -rdf-profile requires -convert ttl")
		return 2
	}
	if refuseUnverifiedImplied && convertFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -refuse-unverified-implied requires -convert")
		return 2
	}
	if formatCheck && convertFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -check requires -convert sysml or kerml")
		return 2
	}
	if keepLineBreaks && convertFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -keep-line-breaks requires -convert sysml or kerml")
		return 2
	}
	if flagGiven("library-references") && libraryReferencesPath == "" {
		fmt.Fprintln(os.Stderr, "sysml: -library-references is empty; name a JSON side file")
		return 2
	}
	if migrationReport != "" && migrateFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -migration-report accompanies -migrate of a SysML v1 model; write `sysml Model.mdzip -migrate sysml -migration-report Model.report.txt`")
		return 2
	}
	if migrationResults != "" && migrateFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -migration-results accompanies -migrate of a SysML v1 model; write `sysml Model.mdzip -migrate sysml -migration-results Model.results.json`")
		return 2
	}
	if flagGiven("migration-results") && migrationResults == "" {
		fmt.Fprintln(os.Stderr, "sysml: -migration-results is empty; name the JSON file to write the run configurations and result snapshots to")
		return 2
	}
	if stdlibModel {
		switch {
		case convertFormat == "":
			fmt.Fprintln(os.Stderr, "sysml: -stdlib converts the bundled standard library with -convert ttl or api-json; write `sysml -stdlib -convert api-json -o stdlib.json`")
			return 2
		case len(args) > 0:
			fmt.Fprintln(os.Stderr, "sysml: -stdlib converts the bundled standard library, which no model file joins; name no file with it")
			return 2
		case fromFormat != "" || migrateFormat != "" || len(dataImports) > 0 || modelChecks.requested():
			fmt.Fprintln(os.Stderr, "sysml: -stdlib converts the bundled standard library as it is; -from, -migrate, -import and the checks do not apply to it")
			return 2
		}
	}
	if idForm != "" && convertFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -id accompanies -convert to an RDF form; write `sysml model.sysml -convert api-json -id uuid`")
		return 2
	}
	if layoutPath != "" && migrateFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -layout accompanies -migrate of a SysML v1 model; write `sysml Model.mdzip -migrate sysml -layout Model_mtip.xml`")
		return 2
	}
	if imageBaseURL != "" && migrateFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -image-base-url accompanies -migrate of a SysML v1 model; write `sysml Model.mdzip -migrate sysml -image-base-url https://ve.example.org`")
		return 2
	}
	if portableMode && migrateFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -portable accompanies -migrate of a SysML v1 model; write `sysml Model.mdzip -migrate sysml -portable -o Model.sysml`")
		return 2
	}
	if message := projectIDMisuse(); message != "" {
		fmt.Fprintf(os.Stderr, "sysml: %s\n", message)
		return 2
	}
	if migrateProjectID != "" && migrateFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -project-id accompanies -migrate of a SysML v1 model; write `sysml Model.mdzip -migrate sysml -project-id my-project -o Model.sysml`")
		return 2
	}
	if message := importMisuse(); message != "" {
		fmt.Fprintf(os.Stderr, "sysml: %s\n", message)
		return 2
	}
	if importDryRun {
		return runImportDryRun(args)
	}
	if flagGiven("record-into") && len(modelChecks.records) == 0 {
		fmt.Fprintln(os.Stderr, "sysml: -record-into accompanies -record-run; write `sysml model.sysml -record-run \"Pkg::Case\" -record-into Pkg::Log`")
		return 2
	}
	if flagGiven("record-into") && modelChecks.recordInto == "" {
		fmt.Fprintln(os.Stderr, "sysml: -record-into needs a package name; write `sysml model.sysml -record-run \"Pkg::Case\" -record-into Pkg::Log`")
		return 2
	}
	if flagGiven("layout") && layoutPath == "" {
		fmt.Fprintln(os.Stderr, "sysml: -layout is empty; name the MTIP export to lay the migrated views out from")
		return 2
	}
	if flagGiven("compare-results") && modelChecks.compare == "" {
		fmt.Fprintln(os.Stderr, "sysml: -compare-results is empty; name the JSON file -migration-results wrote")
		return 2
	}
	if modelChecks.compare != "" && (convertFormat != "" || migrateFormat != "" || renderView != "" || renderAllDir != "" || renderDoc != "" || renderDocsDir != "" || queryText != "" || graphsSubject != "" || len(evalExprs) > 0 || compileCalc != "" || syncDiffWith != "" || syncApplyTo != "") {
		fmt.Fprintln(os.Stderr, "sysml: -compare-results runs the migrated model against the tool's results; it cannot be combined with -convert, -migrate, -render, -render-all, -render-document, -render-documents, -query, -graphs, -eval, -compile, -sync-diff or -sync-apply")
		return 2
	}

	if compileCalc != "" {
		switch {
		case convertFormat != "" || migrateFormat != "" || renderView != "" || renderAllDir != "" || renderDoc != "" || renderDocsDir != "" || queryText != "" || graphsSubject != "" || len(evalExprs) > 0 || fromFormat != "" || syncDiffWith != "" || syncApplyTo != "":
			fmt.Fprintln(os.Stderr, "sysml: -compile builds an executable; it cannot be combined with -convert, -migrate, -render, -render-all, -render-document, -render-documents, -query, -graphs, -eval, -from, -sync-diff or -sync-apply")
			return 2
		case syncBase != "" || syncState != "" || syncConfirmDeletes || syncConfirmViewExits || syncMintIDs || syncAnnotate != "":
			fmt.Fprintln(os.Stderr, "sysml: -sync-base, -sync-state, -sync-confirm-deletes, -sync-confirm-view-exits, -sync-mint-ids and -sync-annotate apply to -sync-diff or -sync-apply, not to -compile")
			return 2
		case modelChecks.requested():
			return refuse(modelChecks,
				"-compile builds an executable and decides nothing about the model; check it in its own run")
		case outputPath == "":
			fmt.Fprintln(os.Stderr, "sysml: -compile needs -o to name the executable (or the source file, with -source)")
			return 2
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		if err := runCompile(args); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if syncDiffWith != "" && syncApplyTo != "" {
		fmt.Fprintln(os.Stderr, "sysml: -sync-diff shows a change set without writing and -sync-apply writes one; ask for one per run")
		return 2
	}
	if syncDiffWith != "" || syncApplyTo != "" {
		mode := "-sync-diff"
		if syncApplyTo != "" {
			mode = "-sync-apply"
		}
		switch {
		case convertFormat != "" || migrateFormat != "" || renderView != "" || renderDoc != "" || renderAllDir != "" || renderDocsDir != "" || queryText != "" || graphsSubject != "" || len(evalExprs) > 0:
			fmt.Fprintf(os.Stderr, "sysml: %s syncs a change set; it cannot be combined with -convert, -migrate, -render, -render-all, -render-document, -render-documents, -query, -graphs or -eval\n", mode)
			return 2
		case outputPath != "" || fromFormat != "" || renderForm != "" || renderPalette != "" || renderLink != "" || renderUnplaced != "" || renderCompartments != "" || renderRoles != "" || renderStyle != "" || renderPorts != "" || renderLines != "" || renderDirection != "" || renderShow != "" || renderDepth != 0 || docForm != "" || diagramForm != "" || pdfEngine != "" || pdfTitlePage || pdfTOC || pdfNumbering || docNumberFigures:
			fmt.Fprintf(os.Stderr, "sysml: %s reads SysML or Turtle inputs and reports the change set; -output, -from and the render options do not apply\n", mode)
			return 2
		case modelChecks.requested():
			return refuse(modelChecks,
				mode+" syncs a change set and decides nothing else about the model; check it in its own run")
		}
		if syncApplyTo != "" {
			return runSyncApply(args)
		}
		return runSyncDiff(args)
	}
	if syncBase != "" || syncConfirmDeletes || syncConfirmViewExits || syncMintIDs || syncAnnotate != "" {
		fmt.Fprintln(os.Stderr, "sysml: -sync-base, -sync-confirm-deletes, -sync-confirm-view-exits, -sync-mint-ids and -sync-annotate apply to -sync-diff or -sync-apply; name the repository to sync against")
		return 2
	}
	if syncState != "" && convertFormat == "" && migrateFormat == "" {
		fmt.Fprintln(os.Stderr, "sysml: -sync-state applies to -sync-diff, -sync-apply, a -convert that reads or pushes a repository branch, or a -migrate that pushes one")
		return 2
	}

	if renderDocsDir != "" {
		switch {
		case htmlFragment:
			fmt.Fprintln(os.Stderr, "sysml: -render-documents writes whole pages linking to one another; -html-fragment writes one document element to embed, so it applies to -render-document")
			return 2
		case renderDoc != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-documents renders every document; -render-document renders one; ask for one per run")
			return 2
		case renderView != "" || renderAllDir != "" || convertFormat != "" || migrateFormat != "" || graphsSubject != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-documents, -render, -render-all, -convert, -migrate and -graphs each write documents out; ask for one per run")
			return 2
		case outputPath != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-documents writes into its directory and cannot be combined with -output")
			return 2
		case queryText != "" || len(evalExprs) > 0 || fromFormat != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-documents cannot be combined with -query, -eval or -from")
			return 2
		case modelChecks.requested() && !modelChecks.instantiatesOnly():
			return refuse(modelChecks,
				"-render-documents writes documents out and decides nothing about the model; check it in its own run")
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		status, err := runRenderDocuments(args)
		if err != nil {
			return fail(err)
		}
		return status
	}

	if rewritesModel() {
		if modelChecks.requested() {
			return refuse(modelChecks,
				rewriteFlags()+" writes the model and decides nothing about it; check it in its own run")
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		if err := runRewrite(args); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if importDiagramPath != "" {
		switch {
		case renderView != "" || renderAllDir != "" || convertFormat != "" || migrateFormat != "" || graphsSubject != "" || renderDoc != "" || renderDocsDir != "":
			fmt.Fprintln(os.Stderr, "sysml: -import-diagram writes the model; -render, -render-all, -render-document, -render-documents, -convert, -migrate and -graphs each write documents out; ask for one per run")
			return 2
		case outputPath != "":
			fmt.Fprintln(os.Stderr, "sysml: -import-diagram writes the model files in place and cannot be combined with -output")
			return 2
		case queryText != "" || len(evalExprs) > 0 || fromFormat != "":
			fmt.Fprintln(os.Stderr, "sysml: -import-diagram cannot be combined with -query, -eval or -from")
			return 2
		case modelChecks.requested():
			return refuse(modelChecks,
				"-import-diagram writes the model and decides nothing about it; check it in its own run")
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		if err := runImportDiagram(args); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if renderAllDir != "" {
		switch {
		case renderView != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-all and -render are mutually exclusive")
			return 2
		case outputPath != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-all writes into its directory and cannot be combined with -output")
			return 2
		case convertFormat != "" || migrateFormat != "" || graphsSubject != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-all, -convert, -migrate and -graphs each write documents out; ask for one per run")
			return 2
		case queryText != "" || len(evalExprs) > 0 || fromFormat != "" || renderDoc != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-all cannot be combined with -query, -eval, -from or -render-document")
			return 2
		case modelChecks.requested():
			return refuse(modelChecks,
				"-render-all writes views out and decides nothing about the model; check it in its own run")
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		if err := runRenderAll(args); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if migrateFormat != "" {
		if err := withdrawMigrationSidecars(args); err != nil {
			return fail(err)
		}
		if queryText != "" {
			fmt.Fprintln(os.Stderr, "sysml: -migrate and -query are mutually exclusive")
			return 2
		}
		if graphsSubject != "" {
			fmt.Fprintln(os.Stderr, "sysml: -migrate and -graphs are mutually exclusive")
			return 2
		}
		if modelChecks.requested() {
			return refuse(modelChecks,
				"-migrate writes the migrated model out and decides nothing about it; check the migrated model in its own run")
		}
		if renderView != "" || renderDoc != "" {
			fmt.Fprintln(os.Stderr, "sysml: -migrate, -render and -render-document each write a document out; ask for one per run")
			return 2
		}
		return runMigrateExit(args)
	}

	if convertFormat != "" {
		if graphsSubject != "" {
			fmt.Fprintln(os.Stderr, "sysml: -convert writes the model in another format and -graphs one behavior's lowered graph; ask for one per run")
			return 2
		}
		if queryText != "" {
			fmt.Fprintln(os.Stderr, "sysml: -convert and -query are mutually exclusive")
			return 2
		}
		if modelChecks.requested() && !modelChecks.recordsOnly() {
			return refuse(modelChecks,
				"-convert writes the model out and decides nothing about it; check it in its own run")
		}
		if renderView != "" || renderDoc != "" {
			fmt.Fprintln(os.Stderr, "sysml: -convert, -render and -render-document each write a document out; ask for one per run")
			return 2
		}
		if modelChecks.recordsOnly() {
			if message := modelChecks.boundsMisuse(); message != "" {
				fmt.Fprintf(os.Stderr, "sysml: %s\n", message)
				return 2
			}
			if status := resolveRunBounds(); status != 0 {
				return status
			}
		}
		return runConvertExit(args)
	}

	for _, path := range args {
		if f, err := convert.FormatOfPath(path); err == nil && f == convert.FormatXMI {
			if !v1Feature.linked {
				fmt.Fprintf(os.Stderr, "sysml: %s is a SysML v1 model, which this build cannot migrate (built without v1)\n", path)
				return 2
			}
			fmt.Fprintf(os.Stderr, "sysml: %s is a SysML v1 model; migrate it first with `sysml %s -migrate sysml -output model.sysml`, then load model.sysml\n", path, path)
			return 2
		}
	}

	if queryText != "" {
		if modelChecks.requested() || renderView != "" || renderDoc != "" || graphsSubject != "" || len(evalExprs) > 0 || outputPath != "" || fromFormat != "" {
			fmt.Fprintln(os.Stderr, "sysml: -query cannot be combined with checks, -eval, -render, -render-document, -graphs, -output or -from")
			return 2
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		return runQuery(args, queryText)
	}

	if graphsSubject != "" {
		if modelChecks.requested() {
			return refuse(modelChecks,
				"-graphs writes a behavior's lowered graph out and decides nothing about the model; check it in its own run")
		}
		if renderView != "" || renderAllDir != "" || renderDoc != "" || renderDocsDir != "" || convertFormat != "" || migrateFormat != "" || len(evalExprs) > 0 || fromFormat != "" {
			fmt.Fprintln(os.Stderr, "sysml: -graphs writes one behavior's lowered graph out; it cannot be combined with -render, -render-all, -render-document, -render-documents, -convert, -migrate, -eval or -from")
			return 2
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		if err := runGraphs(args); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if renderView != "" {
		if modelChecks.requested() {
			return refuse(modelChecks,
				"-render writes a view out and decides nothing about the model; check it in its own run")
		}
		if renderDoc != "" {
			fmt.Fprintln(os.Stderr, "sysml: -render and -render-document each write a document out; ask for one per run")
			return 2
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		if err := runRender(args); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if renderDoc != "" {
		switch {
		case modelChecks.jsonOut && !modelChecks.checksOnly():
			fmt.Fprintln(os.Stderr, "sysml: -render-document writes a document, not JSON; -json reports checks")
			return 2
		case modelChecks.requested() && !modelChecks.instantiatesOnly() && !modelChecks.recordsOnly():
			return refuse(modelChecks,
				"-render-document writes a document out and decides nothing about the model; check it in its own run")
		case len(evalExprs) > 0 || fromFormat != "":
			fmt.Fprintln(os.Stderr, "sysml: -render-document cannot be combined with -eval or -from")
			return 2
		case modelChecks.recordsOnly() && modelChecks.boundsMisuse() != "":
			fmt.Fprintf(os.Stderr, "sysml: %s\n", modelChecks.boundsMisuse())
			return 2
		}
		if status := resolveRunBounds(); status != 0 {
			return status
		}
		if err := runRenderDocument(args); err != nil {
			return fail(err)
		}
		return exitHolds
	}

	if status := resolveRunBounds(); status != 0 {
		return status
	}

	// Checking mode: load, check what was named, and exit on the verdict.
	if modelChecks.requested() {
		modelChecks.output = outputPath
		return runChecks(args, evalExprs, modelChecks)
	}

	// Non-interactive mode: evaluate the expressions against the model and exit.
	if len(evalExprs) > 0 {
		return runNonInteractive(args, evalExprs)
	}

	// No expression to evaluate: load whatever was named and take lines.
	return runInteractiveWithFiles(args)
}

// resolveRunBounds reads the run bounds before any model runs, so a bad value is
// reported at startup (status 2) rather than mistaken for the default; 0 when read.
func resolveRunBounds() int {
	var err error
	if budgets, err = runtime.BudgetsFromEnv(); err != nil {
		fmt.Fprintln(os.Stderr, errPrefix, err)
		return 2
	}
	if jobs, err = resolveJobs(); err != nil {
		fmt.Fprintln(os.Stderr, errPrefix, err)
		return 2
	}
	return 0
}

// newSession returns a session in the output modes the flags asked for, under
// the run bounds resolved at startup.
func newSession() *repl.Session {
	sess := repl.NewSessionWithSourceConverter(convert.ModelSource)
	sess.SetToolVersion("sysml " + build().Version)
	if err := sess.SetBudgets(budgets); err != nil {
		// Unreachable: budgets are validated in main before any session exists.
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	if err := sess.SetUnitSystem(unitSystem.system); err != nil {
		// Unreachable: -unit-system accepts only a known name.
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	if err := sess.SetEngines(engines); err != nil {
		// Unreachable: the manifest was read in main before any session exists.
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	switch {
	case debugMode:
		sess.SetVerbosity(repl.VerbosityDebug)
	case quietMode:
		sess.SetVerbosity(repl.VerbosityQuiet)
	}
	sess.SetTracing(traceMode)
	if !quietMode {
		sess.SetProgress(os.Stderr)
	}
	if err := sess.SetSchedule(schedule.value); err != nil {
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	if modelChecks.seed.given {
		sess.SetModelSeed(modelChecks.seed.value)
	}
	sess.SetDraws(modelChecks.draws.value)
	if err := sess.SetClockStep(modelChecks.clockStep.value); err != nil {
		// Unreachable: -clock-step was validated when parsed.
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	if err := sess.SetEngine(engine.text); err != nil {
		// Unreachable: the selection was validated against the same engines when parsed.
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	if err := sess.SetJobs(jobs); err != nil {
		// Unreachable: jobs were validated in main before any session exists.
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	sess.SetConformanceMode(diag.ConformanceModeOf(strictMode))
	if err := sess.SetDisabledLints(disabledLints); err != nil {
		// Unreachable: the codes were validated as the flag was parsed.
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	if err := sess.SetEnabledLints(enabledLints); err != nil {
		// Unreachable: the codes were validated as the flag was parsed.
		fmt.Fprintln(os.Stderr, errPrefix, err)
		os.Exit(2)
	}
	sess.SetLibraryRoots(append(sess.LibraryRoots(), libraryRoots...))
	cache, err := libs.OpenRecordCache(noRecordCache)
	if err != nil && !quietMode {
		fmt.Fprintf(os.Stderr, "%s record cache unavailable, holding every file loaded: %v\n", errPrefix, err)
	}
	sess.SetRecordCache(cache)
	sess.SetRenderWidth(terminalWidth())
	stopping.hold(sess)
	return sess
}

// runInteractiveWithFiles loads what was named and takes lines from the prompt.
// A model that did not analyse, or a feature value a command could not materialize, leaves
// the status of a run that decided nothing, except at a terminal, where the
// prompt that opens is where it gets fixed.
func runInteractiveWithFiles(files []string) int {
	sess := newSession()
	input, closeInput, err := newLineInput(sess)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = closeInput() }()

	loaded, err := loadFiles(sess, files)
	if err != nil {
		return fail(err)
	}
	// A root namespace typed at the prompt that nothing declares is looked for
	// in the model files under the working directory.
	if cwd, err := os.Getwd(); err == nil {
		if err := sess.SetWorkspaceRoot(cwd); err != nil {
			return fail(err)
		}
	}
	terminal := atTerminal()

	fmt.Println("SysML v2 REPL — %help for commands, Ctrl-D to exit")
	if err := repl.Loop(input, os.Stdout, sess); err != nil {
		return fail(err)
	}
	return sessionStatus(loaded, terminal, sess.MaterializationFailures())
}

// sessionStatus is the status a prompt session leaves: at a terminal the session
// is where an unusable model gets fixed, so it decides nothing, and otherwise the
// run is undecided if the model did not analyse or a command reported a feature value it
// could not materialize.
func sessionStatus(loaded int, terminal bool, materializeFailures []error) int {
	if terminal {
		return exitHolds
	}
	if len(materializeFailures) > 0 {
		return exitUnevaluable
	}
	return loaded
}

// loadFiles submits every positional path — a file, a directory to walk or a
// glob — as a single load, so a declaration in one file resolves against the
// others whichever order they were named in. What the load declared is reported
// on stdout and what the analysis found on stderr; the status is that of a run
// that decided nothing when the model did not analyse cleanly.
func loadFiles(sess *repl.Session, files []string) (int, error) {
	if len(files) == 0 {
		return exitHolds, nil
	}
	report, err := sess.LoadPathsReport(files)
	if err != nil {
		// Returned unwrapped: the caller reports it, so the operation and the
		// path are named once.
		return exitUnevaluable, err
	}
	writeLines(os.Stdout, report.Loaded)
	writeLines(os.Stderr, report.Found)
	if report.Errors {
		fmt.Fprintf(os.Stderr, "sysml: %s did not analyse cleanly\n", namedModels(files))
		return exitUnevaluable, nil
	}
	writeLines(os.Stdout, report.Declared)
	return exitHolds, nil
}

// runNonInteractive loads the model and evaluates every expression asked for,
// reporting the values on stdout and anything that stopped it on stderr.
func runNonInteractive(files, exprs []string) int {
	sess := newSession()
	status, err := loadFiles(sess, files)
	if err != nil {
		return fail(err)
	}
	if status != exitHolds {
		return status
	}

	for _, expr := range exprs {
		output, err := sess.EvalExpr(expr)
		if err != nil {
			return fail(err)
		}
		writeLines(os.Stdout, output)
	}
	return exitHolds
}
