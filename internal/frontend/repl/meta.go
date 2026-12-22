package repl

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/objref"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl/replext"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/usage"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

const (
	constraintCommand  = "%constraint"
	requirementCommand = "%requirement"
	depthOption        = "depth="
	compartmentsOption = "compartments="
	rolesOption        = "roles="
)

// renderUsage is how %render is written: a view, the form to write it in, text
// when none is named, then a palette, style and port display the form draws.
const (
	renderUsage    = "usage: %render <name> [text|mermaid|markdown|dot|plantuml|d2|drawio|csv|tsv] [palette] [blueprint|editorial|pilot|cameo] [minimal|full] [splines|ortho|polyline] [verdicts] [compartments=<folding>] [roles=<drawing>] [show=<elements>] [depth=<levels>] [link=<template>]"
	renderRunUsage = "usage: %render-run <timeline|sequence> [text|mermaid|plantuml|svg|svg-animated|dot] [link=<template>] [limit=<count>]"
)

// parseArgs splits a command line into arguments: "…" is one argument without its quotes, a
// quoted name ('My Pkg'::Car) one with them; a backslash escapes only a following space or quote.
func parseArgs(line string) []string {
	var args []string
	var current strings.Builder
	inQuote := false // inside a "…" string
	inName := false  // inside a '…' unrestricted name
	escaped := false

	runes := []rune(line)
	for i, r := range runes {
		switch {
		case escaped:
			// Previous char was backslash - add this char literally
			current.WriteRune(r)
			escaped = false
		case r == '\\' && inName:
			// Inside a name the backslash is the notation's own escape, so it stays
			// with the character it escapes.
			current.WriteRune(r)
			escaped = true
		case r == '\\' && escapesNext(runes[i+1:]):
			escaped = true
		case r == '"' && !inName:
			// Toggle quote mode
			inQuote = !inQuote
		case r == '\'' && !inQuote && inName:
			inName = false
			current.WriteRune(r)
		case r == '\'' && !inQuote && opensName(current.String(), runes[i+1:]):
			inName = true
			current.WriteRune(r)
		case (r == ' ' || r == '\t') && !inQuote && !inName:
			// Whitespace outside quotes - end current arg
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			// Regular character - add to current arg
			current.WriteRune(r)
		}
	}

	// Add final argument if any
	if current.Len() > 0 {
		args = append(args, current.String())
	}

	return args
}

// escapesNext reports whether a backslash before rest escapes its first character: a
// space or a quote. Any other backslash is text, as in a Windows path (`C:\models`, `\\host\share`).
func escapesNext(rest []rune) bool {
	if len(rest) == 0 {
		return false
	}
	switch rest[0] {
	case ' ', '\t', '"', '\'':
		return true
	}
	return false
}

// SplitBehavior splits a behavior spec as `%action` and `-action` take it: the name,
// then the words naming the performing object, a quoted name with spaces kept whole.
func SplitBehavior(spec string) (name string, performer []string) {
	fields := parseArgs(spec)
	if len(fields) == 0 {
		return "", nil
	}
	return fields[0], fields[1:]
}

// opensName reports whether a single quote begins an unrestricted name rather
// than being an apostrophe in ordinary text. A name starts an argument or follows
// a `::` qualifier or a `.` in an object path, and is closed later on the line;
// anything else — a path like o'brien/model.sysml — leaves the rest of the line
// split as it was.
func opensName(sofar string, rest []rune) bool {
	if sofar != "" && !strings.HasSuffix(sofar, "::") && !strings.HasSuffix(sofar, ".") {
		return false
	}
	for i, r := range rest {
		if r == '\'' && (i == 0 || rest[i-1] != '\\') {
			return true
		}
	}
	return false
}

// Literals the command table, its dispatch and the help headings share.
const (
	cmdQuery          = "%query"
	cmdAnalysis       = "%analysis"
	cmdRecord         = "%record"
	cmdImport         = "%import"
	cmdImportDiagram  = "%import-diagram"
	cmdRefactor       = "%refactor"
	cmdInvoke         = "%invoke"
	cmdSweep          = "%sweep"
	cmdSamples        = "%samples"
	cmdRuns           = "%runs"
	cmdRunQuery       = "%run-query"
	cmdRenderDocument = "%render-document"
	argName           = "<name>"
	argInvocation     = "<name>[(<args>)] [<object>]"
	timeLabel         = "  Time: "

	groupSession    = "Session:"
	groupRepository = "Repository:"
	groupSettings   = "Settings:"
	groupEngines    = "Analysis engines:"
	groupChecks     = "Checking every schedule:"
	groupLibrary    = "Library discovery:"
	groupRuntime    = "Runtime commands:"
	groupBehavioral = "Behavioral commands:"
	groupAction     = "Action debugging:"
	groupState      = "State machine debugging:"
)

// Effect is what a meta command does beyond printing, so that a host serving
// the prompt to callers of different rights knows which to let a caller run.
type Effect int

// The effects, from the least to the most consequential; the zero value is
// no classification, which the table test refuses.
const (
	// Reads prints or inspects: the session, the model, the library, a run's
	// state, what a command would do. Nothing changes.
	Reads Effect = iota + 1
	// Shapes changes the session itself: its model and its settings. Nothing
	// outside the session changes.
	Shapes
	// Writes writes beyond the session: a file, the repository.
	Writes
	// Executes runs the model: instantiation, evaluation, invocation,
	// behaviors, analyses, solving, debugging.
	Executes
	// Redirects names the server the repository commands address, which the
	// bearer token the environment holds follows: the right of whoever holds
	// that token, not of a caller the host serves the prompt to.
	Redirects
)

// metaCommand is one prompt command. The table below is what the help text,
// tab completion and the unknown-command suggestion all read.
type metaCommand struct {
	name   string
	effect Effect
	args   string // the arguments help shows after the name
	desc   string
	group  string // help heading this command is listed under
	alias  bool   // an alternative spelling, dispatched but not listed
	// linked reports whether the build links the feature serving the command;
	// nil for one the core serves.
	linked func() bool
	// part reports whether the build links an optional part of the command;
	// when it does not, help shows partArgs and partDesc instead.
	part               func() bool
	partArgs, partDesc string
}

// shown is c as help lists it in this build.
func (c metaCommand) shown() (args, desc string) {
	if c.part != nil && !c.part() {
		return c.partArgs, c.partDesc
	}
	return c.args, c.desc
}

// served reports whether the build serves c.
func (c metaCommand) served() bool { return c.linked == nil || c.linked() }

func notationLinked() bool   { return replext.Notation() != nil }
func positionalLinked() bool { return replext.Positional() != nil }
func graphLinked() bool      { return replext.Graph() != nil }

var metaCommandTable = []metaCommand{
	{name: "%help", effect: Reads, group: groupSession, desc: "show this help"},
	{name: "%list", effect: Reads, group: groupSession, desc: "list current session declarations"},
	{name: "%documents", effect: Reads, group: groupSession, desc: "list the model's documents by the names %render-document reads"},
	{name: "%views", effect: Reads, group: groupSession, args: "[diagrams] [<kind>...]", desc: "list the model's views and their kinds by the names %render reads; diagrams keeps the graph-shaped ones"},
	{name: "%clear", effect: Shapes, group: groupSession, desc: "reset the session"},
	{name: "%workspace", effect: Reads, group: groupSession, desc: "show the directory a root namespace a submission leaves unresolved is looked for under: the model file there declaring it loads as %load would"},
	{name: "%load", effect: Shapes, group: groupSession, args: "[--cells <sel>] <path>... | [--id=<project id>] [--name=<name>] [--branch=<branch>] [<name>]", desc: "submit the contents of files, directories or globs (a .ipynb notebook's code cells declare, --cells 1,3-5 or tag:<tag> picking cells), or load a repository project's model: named, by --id or by --name, at a branch or its default; a name that is a path on disk loads the files",
		part: repositoryLinked, partArgs: "[--cells <sel>] <path>...", partDesc: "submit the contents of files, directories or globs; a .ipynb notebook's code cells declare, its % commands and expressions skipped, --cells 1,3-5 or tag:<tag> picking cells"},
	{name: "%print", effect: Reads, group: groupSession, args: "[name]", desc: "print the session model as SysML notation, or just the named element", linked: notationLinked},
	{name: "%save", effect: Writes, group: groupSession, args: "<file>", desc: "write the session model to a file (.sysml notation, or .ttl/.json RDF — experimental)", linked: notationLinked},
	{name: cmdQuery, effect: Reads, group: groupSession, args: "<oslc-query>", desc: "identify model elements using OSLC Query text", linked: positionalLinked},
	{name: "%quit", effect: Reads, group: groupSession, desc: "exit the REPL (also %exit)"},
	{name: "%exit", effect: Reads, group: groupSession, desc: "exit the REPL", alias: true},

	{name: "%repo", effect: Redirects, group: groupRepository, args: "[<base path>]", desc: "show or set the base URL of the SysML v2 API server the repository commands address, seeded from FLEXO_SYSMLV2_URL; a bearer token, when the server wants one, is read from FLEXO_INTEROP_TOKEN", linked: repositoryLinked},
	{name: "%projects", effect: Reads, group: groupRepository, desc: "list the repository's projects, name and id", linked: repositoryLinked},
	{name: "%publish", effect: Writes, group: groupRepository, args: "[-d] [--project=<project name>] [--branch=<branch name>] <name>", desc: "publish the elements rooted in <name> to the repository: a new project named after it (or --project) when none is, else a new commit on the branch holding what changed; -d includes the derived properties", linked: repositoryLinked},

	{name: "%verbosity", effect: Shapes, group: groupSettings, args: "[level]", desc: "show or set output level: quiet, normal or debug"},
	{name: "%trace", effect: Shapes, group: groupSettings, args: "[on|off|record]", desc: "show or set execution tracing (evaluation, calc, action and state steps); record keeps the trace for %render-run without printing it"},
	{name: "%strict", effect: Shapes, group: groupSettings, args: "[on|off]", desc: "show or set strict conformance: report notation no SysML v2 production admits as an error"},
	{name: "%explain-code", effect: Reads, group: groupSettings, args: "[<code>...]", desc: "explain a diagnostic code — what it means, how to resolve it and the clause or constraint behind it — or, bare, list every code with a one-line summary"},
	{name: "%lint", effect: Shapes, group: groupSettings, args: "[<code> on|off]", desc: "list the lints — warnings about models the specification accepts — each on or off, or switch one by its code: undeclared-signal, deferred-keeper-unmarked, and the opt-in ones, off by default: rounded-real-literal, unused-definition, missing-doc, naming-convention, empty-enum, untyped-usage, unused-parameter, redefinition-outside-inheritance or unit-precedence"},
	{name: "%schedule", effect: Shapes, group: groupSettings, args: "[<policy>]", desc: "show or set the scheduling policy runs started from here on resolve choice points under: declared, reverse or seed:<n>"},
	{name: "%seed", effect: Shapes, group: groupSettings, args: "[<n>|off]", desc: "show or set the seed runs started from here on draw their modeled randomness from — Probability-weighted decisions, RandomFunctions — whatever the schedule; off leaves it to the schedule's seed:<n>"},
	{name: "%draws", effect: Shapes, group: groupSettings, args: "[<policy>]", desc: "show or set how runs started from here on resolve RandomFunctions draws: random (from the seed), min, max or average of each call's distribution; min, max and average need no seed"},
	{name: "%clock-step", effect: Shapes, group: groupSettings, args: "[<seconds>]", desc: "show or set the step the clock of runs started from here on ticks by: a wait comes due at the first multiple of it not before the wait ends; 0 (the default) is a continuous clock"},
	{name: "%unit-system", effect: Shapes, group: groupSettings, args: "[si|us-customary|off]", desc: "show or set the unit system computed quantities are reported in from here on; off leaves each result in the unit its operation gives"},
	{name: "%budget", effect: Reads, group: groupSettings, desc: "show the bounds one run may spend, and the variable raising each"},
	{name: "%jobs", effect: Shapes, group: groupSettings, args: "[<n>]", desc: "show or set how many runs of one check go concurrently: an exploration's linearizations, the engines all consults"},

	{name: "%engines", effect: Reads, group: groupEngines, args: "[probe]", desc: "list the analysis engines, with the kind, protocol and authority of each, the questions it answers and whether it can run; probe also starts each external engine once and checks it against its manifest"},
	{name: "%engine", effect: Shapes, group: groupEngines, args: "[<name>|auto|all]", desc: "show or set the engine questions asked from here on are put to: one by name, auto for the strongest covering one, or all for every covering one"},
	{name: "%tool", effect: Reads, group: groupEngines, args: "<case|action>[(<args>)] [<object>]", desc: "show what the external tool a case's or action's ToolExecution names would be given — manifest, executable, argv, environment, cwd, standard input, input file and reply mapping — with the model's current values, without starting the process; what the preview performed is discarded"},

	{name: "%check-diverge", effect: Shapes, group: groupChecks, args: "[<feature>...|off]", desc: "show or set the features the check engine compares final values of across schedules; off compares every attribute of the action and of its performing object, or of the action alone when it has none"},
	{name: "%check-property", effect: Shapes, group: groupChecks, args: "[<name>...|off]", desc: "show or set the constraints and requirements the check engine evaluates at every stable state of an action"},
	{name: "%check-input", effect: Shapes, group: groupChecks, args: "[<feature>...|off]", desc: "show or set the features the smt engine leaves free in their declared domains although the model binds them; off frees only the inputs the model leaves unbound"},
	{name: "%check-assume", effect: Shapes, group: groupChecks, args: "[<name>...|off]", desc: "show or set the constraints and requirements the smt engine assumes over the initial state of an action"},
	{name: "%check-witness", effect: Writes, group: groupChecks, args: "[<dir>|off]", desc: "show or set the directory the check and smt engines write a witness to for each violation and divergent value"},
	{name: "%check-bounds", effect: Shapes, group: groupChecks, args: "[depth=<n>] [states=<n>] [unroll=<n>] [timeout=<duration>] | off", desc: "show or set the bounds the check and smt engines search within: the moves of one schedule, the distinct states, the iterations of a loop the smt engine unrolls, and the clock; off restores their defaults"},
	{name: "%replay", effect: Shapes, group: groupChecks, args: "<witness>", desc: "install the schedule a witness file fixes, so the next %action or %state steps the run it records"},

	{name: "%search", effect: Reads, group: groupLibrary, args: "<substring>", desc: "list the declared and library symbols whose qualified name contains <substring>"},
	{name: "%builtins", effect: Reads, group: groupLibrary, desc: "list the library functions this build implements directly"},
	{name: "%view", effect: Reads, group: groupLibrary, args: argName, desc: "show what a view exposes, and the views nested in it"},
	{name: "%graphs", effect: Reads, group: groupLibrary, args: argName, desc: "export the lowered graph of an action or state machine, and of every behavior it performs, as the canonical graphs:1 JSON an external engine is sent"},
	{name: "%render", effect: Reads, group: groupLibrary, args: "<name> [form [palette] [style] [ports] [lines] [verdicts] [compartments=<folding>] [roles=<drawing>] [show=<elements>] [depth=<levels>] [link=<template>]]", desc: "render a view as the rendering it states — as text, as a Mermaid diagram, a Markdown table or relationship matrix, or as Graphviz DOT, PlantUML or D2, coloured from a named palette and drawn in a supported style, with its lines routed as splines, ortho or polyline, overlaid with verdicts, a tree's owned members folded into compartment rows as compartments= says (positioned, most or ports), limited to the elements show= names and the depth= levels, and optionally linking elements to their source with a link template. " + diagramStyleHelp},
	{name: "%viz", effect: Reads, group: groupLibrary, args: "[--view=<VIEW>] [--style=<STYLE>...] [form] <name> [<name>...]", desc: "draw the named elements on demand, with no view declared, as the pilot kernel's %viz does: VIEW is DEFAULT, TREE, INTERCONNECTION, STATE, ACTION, SEQUENCE, MIXED or CASE in any letter case, DEFAULT (the view when none is named) choosing the kind from what the names resolve to; each --style is a direction (TB, LR, RL, BT), a drawing style, a palette, a port display, or a pilot style that is accepted and noted as not drawn; the form is any %render form, text when none is named. " + diagramStyleHelp},

	{name: "%instantiate", effect: Executes, group: groupRuntime, args: argName, desc: "create an instance of a part def"},
	{name: "%eval", effect: Executes, group: groupRuntime, args: "[in <name>|<path>|#<id> :] <expr>", desc: "evaluate an expression, in the named element or object when one is named"},
	{name: "%features", effect: Reads, group: groupRuntime, args: "<object> [all|depth <n>] [json]", desc: "show an object's feature values and what its behaviors are doing, bounded unless all or a depth is asked for; json writes the object graph as the API does; an object is named, #<id>, or a path such as car.fl or #1.wheels[2]",
		part: graphLinked, partArgs: "<object> [all|depth <n>]", partDesc: "show an object's feature values and what its behaviors are doing, bounded unless all or a depth is asked for; an object is named, #<id>, or a path such as car.fl or #1.wheels[2]"},
	{name: "%metadata", effect: Executes, group: groupRuntime, args: "<element-or-object>", desc: "list the metadata annotating a definition or usage, `about` annotations included, with the values each binds or defaults; for an object (named, #<id>, or a path such as car.fl), the annotations of its usage and of the types that usage specializes, each under the element it annotates"},
	{name: "%instances", effect: Reads, group: groupRuntime, desc: "list all instantiated objects"},
	{name: cmdInvoke, effect: Executes, group: groupRuntime, args: "<object> <op> [<expr>... | <p>=<expr>...]", desc: "invoke an operation of an object's type, performed by that object, with arguments by position or by name; an object is named, #<id>, or a path such as car.fl"},

	{name: "%calc", effect: Executes, group: groupBehavioral, args: "<name> <args>", desc: "invoke a calculation with arguments"},
	{name: cmdAnalysis, effect: Executes, group: groupBehavioral, args: argInvocation, desc: "run an analysis case and report its outputs and the verdict of its objective; arguments bind its inputs and an object is its subject"},
	{name: cmdRecord, effect: Executes, group: groupBehavioral, args: "<name>[(<args>)] [<object>] [into <package>]", desc: "run an analysis case as %analysis does and record the run into the model as AnalysisRecords elements, into the package named or a Records package beside the case's"},
	{name: cmdImport, effect: Shapes, group: groupBehavioral, args: "<file> [map <file>] [format csv|tsv|json|jsonl] [dry-run]", desc: "set feature values from a CSV, TSV, JSON or JSON Lines file, one row per element: an element column names it and each other column a feature, `mass [kg]` with its unit; a feature the element inherits is redefined in its body, and a value the model refuses imports nothing"},
	{name: cmdImportDiagram, effect: Shapes, group: groupBehavioral, args: "<file> [view <name>] [inline] [dry-run]", desc: "write the edits of a draw.io file back into the model: a file `%render <view> drawio` wrote and draw.io edited, whose moved, resized, restyled, rerouted and renamed cells become the view's layout metadata and the elements' names; `view` picks the page of a file with several, `inline` puts each placement on its element, and `dry-run` lists the edits and leaves the model as it was"},
	{name: cmdRefactor, effect: Shapes, group: groupBehavioral, args: "rename <element> <name> | extract <usage> [as <name>] | inline <definition> [dry-run]", desc: "rewrite the model by one refactoring and show what changed: `rename` an element and every reference to it; `extract` a usage into a definition of its kind that carries its types and body, followed by the usage defined by it, named `as` given or as the usage with its initial in upper case; `inline` a definition into the one usage it defines, the inverse; each is refused when a reference would no longer reach what it does, and `dry-run` shows the change and leaves the model as it was", linked: refactorLinked},
	{name: cmdSweep, effect: Executes, group: groupBehavioral, args: "<name>[(<args>)] [<object>] <p>=<from>..<to>[:<step>]...", desc: "run an analysis case or calc once per value of each range, one run per row of the cartesian product, and print the table"},
	{name: cmdSamples, effect: Executes, group: groupBehavioral, args: "<n> <seed> <name>[(<args>)] [<object>] <p>=<from>..<to>...", desc: "run an analysis case or calc over <n> values drawn uniformly from each range with the given seed, and print the table"},
	{name: cmdRuns, effect: Executes, group: groupBehavioral, args: "<n> [<seed>] <action> [<observable>...]", desc: "run an action <n> times, each run's modeled randomness seeded from the given seed — left out under %draws min, max or average — and print the table of the observables with each one's distribution"},
	{name: cmdRunQuery, effect: Reads, group: groupBehavioral, args: "<name> [<p>=<expr>...] | inline <expr>", desc: "execute a document query and print its rows, with each binding written as <parameter>=<expression>; inline runs a query expression written in place of a name (a query named inline is run by its qualified name, or with its bindings)"},
	{name: "%render-run", effect: Reads, group: groupBehavioral, args: "<timeline|sequence> [form] [link=<template>] [limit=<count>]", desc: "render the recorded run as a state timeline or message sequence, optionally linking declarations to their source and bounding how many spans or messages are drawn (200 by default)"},
	{name: cmdRenderDocument, effect: Reads, group: groupBehavioral, args: "<name> [mermaid|dot|plantuml|d2 [blueprint|editorial|pilot|cameo]]", desc: "compile a document definition, run its queries and print the rendered Markdown, its graph-shaped diagrams as Mermaid, Graphviz DOT, PlantUML or D2"},
	{name: constraintCommand, effect: Executes, group: groupBehavioral, args: argInvocation, desc: "evaluate a constraint definition, with arguments for its parameters and an object as its subject"},
	{name: requirementCommand, effect: Executes, group: groupBehavioral, args: argInvocation, desc: "evaluate a requirement definition, with arguments for its parameters and an object as its subject"},
	{name: "%satisfy", effect: Executes, group: groupBehavioral, args: "[name]", desc: "evaluate the satisfaction assertions of the model, or of one element"},
	{name: "%eval-all", effect: Executes, group: groupBehavioral, args: "[name]", desc: "evaluate every attribute value the model states, under each definition and usage holding it, or those under one element; a value whose inputs nothing binds is reported undetermined"},
	{name: "%validate", effect: Executes, group: groupBehavioral, args: "<object>", desc: "check every assertion about an object and the objects it holds: the asserted constraints of their types, the requirements they carry and the satisfactions they are subject of; an object is named, #<id>, or a path such as car.engine, and a usage no object is held under is instantiated first"},
	{name: "%validate-all", effect: Executes, group: groupBehavioral, args: "[name]", desc: "check every assertion about each usage a namespace declares and the objects it holds, as %validate does for one, or about the named usage or those a named package declares; a usage nothing is asserted about is passed over, and one no object is held under is instantiated first", linked: validateAllLinked},
	{name: "%check", effect: Executes, group: groupBehavioral, args: argName, desc: "ask an SMT solver whether a constraint, requirement or satisfaction can be satisfied (experimental)"},
	{name: "%explain", effect: Executes, group: groupBehavioral, args: argName, desc: "ask an SMT solver which conditions of an unsatisfiable element conflict (experimental)"},
	{name: "%solve", effect: Executes, group: groupBehavioral, args: argName, desc: "ask an SMT solver for values satisfying an element, keeping what is already fixed (experimental)"},
	{name: "%configure", effect: Executes, group: groupBehavioral, args: "<name> [<variation>=<variant>...] [all [<count>]] [-json]", desc: "ask an SMT solver which variants an element's conditions permit; -json writes the answer as one JSON document (experimental)"},
	{name: "%optimize", effect: Executes, group: groupBehavioral, args: "<name> [-json]", desc: "ask an SMT solver for the best values an analysis case's objectives admit; -json writes the answer as one JSON document (experimental)"},

	{name: "%action", effect: Executes, group: groupAction, args: "<name> [<object>]", desc: "start action executor debugging session, performed by an object"},
	{name: "%step", effect: Executes, group: groupAction, desc: "advance one token step, or one step of the state machine being debugged"},
	{name: "%continue", effect: Executes, group: groupAction, desc: "run action to completion"},
	{name: "%tokens", effect: Reads, group: groupAction, desc: "show active tokens"},
	{name: "%break", effect: Executes, group: groupAction, args: "<node>", desc: "set breakpoint at node"},
	{name: "%stop", effect: Executes, group: groupAction, desc: "stop current debugging session"},

	{name: "%occurrence", effect: Executes, group: groupBehavioral, args: argName, desc: "perform an occurrence def as the interaction its body states: each message transferred between its lifelines in the order their events admit"},
	{name: "%state", effect: Executes, group: groupState, args: "<name> [<object>]", desc: "debug the machine an object exhibits (naming that machine alone attaches to the one object exhibiting it; with none or several, name the object), or a state machine performed by an object; an object is named, #<id>, or a path such as car.fl"},
	{name: "%send", effect: Executes, group: groupState, args: "<signal>[(<p>=<expr>, ...)] [to <object>]", desc: "send a signal to an object's machine, by default the one being debugged; an object is named, #<id>, or a path such as car.fl"},
	{name: "%events", effect: Reads, group: groupState, desc: "show event queue and signals in flight"},
	{name: "%current", effect: Reads, group: groupState, desc: "show current state and configuration"},
	{name: "%advance", effect: Executes, group: groupState, args: "<time>", desc: "advance simulation time by <time> units, processing every event due"},
}

var diagramStyleHelp = "Drawing styles: blueprint (DOT default), editorial (DOT), pilot (Mermaid default and legacy DOT), or cameo (DOT and Mermaid). Palettes: " +
	view.PaletteNames() + ". Blueprint and Editorial DOT default to okabe-ito; none disables palette colour."

// helpText renders the command table, one line per command under its heading.
func helpText() []string {
	out := []string{
		"Lines starting with % are commands; anything else is SysML notation.",
		"Commands are listed by task; <angle brackets> name an argument, [square",
		"brackets] an optional one.",
	}
	group := ""
	for _, c := range metaCommandTable {
		if c.alias || !c.served() {
			continue
		}
		if c.group != group {
			group = c.group
			out = append(out, "", group)
		}
		out = append(out, helpEntry(c)...)
	}
	return out
}

// helpColumn is where a command's description starts; a signature too wide
// for it takes a line of its own, and helpWidth is where the text wraps.
const (
	helpColumn = 28
	helpWidth  = 78
)

// helpEntry is one command's help lines: its signature, folded when too wide
// for one line, then its description wrapped into the column after it.
func helpEntry(c metaCommand) []string {
	margin := strings.Repeat(" ", helpColumn)
	args, desc := c.shown()
	signature := strings.Split(usage.Wrap(c.name+" "+args, helpWidth-6), "\n")
	out := []string{"  " + signature[0]}
	for _, line := range signature[1:] {
		out = append(out, "      "+line)
	}
	for i, line := range strings.Split(usage.Wrap(desc, helpWidth-helpColumn), "\n") {
		if i == 0 && len(signature) == 1 && len(out[0]) < helpColumn-1 {
			out[0] += margin[len(out[0]):] + line
			continue
		}
		out = append(out, margin+line)
	}
	return out
}

// CommandEffect answers what the meta command called name does; false for a
// name this build does not serve. The name is the command's, with its %.
func CommandEffect(name string) (Effect, bool) {
	i := slices.IndexFunc(metaCommandTable, func(c metaCommand) bool { return c.name == name })
	if i < 0 || !metaCommandTable[i].served() {
		return 0, false
	}
	return metaCommandTable[i].effect, true
}

// metaCommands returns every command name the prompt dispatches, aliases
// included, in table order.
func metaCommands() []string {
	out := make([]string, 0, len(metaCommandTable))
	for _, c := range metaCommandTable {
		if c.served() {
			out = append(out, c.name)
		}
	}
	return out
}

// runMeta executes a meta command line. Returns lines to print, whether to quit,
// and an error only for unrecoverable I/O (unknown commands print guidance).
// RunMeta executes a meta-command (e.g., %eval, %load) and returns the output lines,
// a quit flag, and any error encountered.
func (s *Session) RunMeta(line string) (out []string, quit bool, err error) {
	defer s.enter()()
	out, quit, err = s.runMeta(line)
	return append(s.drainTrace(), out...), quit, err
}

// RunCommand is RunMeta for a caller that reports whether the command ran: one
// answered with its usage fails with a *UsageError holding the answer's lines.
func (s *Session) RunCommand(line string) (out []string, quit bool, err error) {
	defer s.enter()()
	out, quit, err = s.runMeta(line)
	out = append(s.drainTrace(), out...)
	if err == nil && s.usageAnswered {
		return nil, quit, &UsageError{Lines: out}
	}
	return out, quit, err
}

// usage answers the running command with its usage instead of running it. An
// answer that reports an error beside its usage is not one: it fails as an error.
func (s *Session) usage(lines ...string) []string {
	s.usageAnswered = true
	return lines
}

func (s *Session) runMeta(line string) (out []string, quit bool, err error) {
	s.usageAnswered = false
	fields := parseArgs(strings.TrimSpace(line))
	if len(fields) == 0 {
		return nil, false, nil
	}
	if i := slices.IndexFunc(metaCommandTable, func(c metaCommand) bool { return c.name == fields[0] }); i >= 0 && !metaCommandTable[i].served() {
		return []string{unknownCommandLine(fields[0])}, false, nil
	}
	for _, run := range []func([]string, string) (metaResult, bool){
		s.metaRepositoryCommand, s.metaSessionCommand, s.metaModelCommand, s.metaDebugCommand,
	} {
		if res, ok := run(fields, line); ok {
			return res.out, res.quit, res.err
		}
	}
	return []string{unknownCommandLine(fields[0])}, false, nil
}

// metaResult is a meta command's outcome: lines to print, whether to quit, and
// an unrecoverable error.
type metaResult struct {
	out  []string
	quit bool
	err  error
}

func metaOut(out []string, quit bool, err error) metaResult {
	return metaResult{out: out, quit: quit, err: err}
}

// metaSessionCommand runs a session-level command, reporting whether the
// line named one.
func (s *Session) metaSessionCommand(fields []string, line string) (metaResult, bool) {
	if result, ok := s.metaCheckCommand(fields); ok {
		return result, true
	}
	if result, ok := s.metaViewCommand(fields); ok {
		return result, true
	}
	switch fields[0] {
	case "%help":
		return metaOut(helpText(), false, nil), true
	case "%list":
		decls := s.list()
		if len(decls) == 0 {
			return metaOut([]string{"(empty session)"}, false, nil), true
		}
		return metaOut(decls, false, nil), true
	case "%clear":
		return metaOut(append([]string{"session cleared"}, s.clear()...), false, nil), true
	case "%workspace":
		return metaOut(s.doWorkspace(), false, nil), true
	case "%documents":
		return metaOut(s.doDocuments()), true
	case "%views":
		return metaOut(s.doViews(fields[1:])), true
	case "%load":
		paths, opts, perr := parseLoadArgs(fields[1:])
		if perr != nil {
			return metaOut(nil, false, perr), true
		}
		if len(paths) == 0 {
			return metaOut(s.usage(usageLoadPath), false, nil), true
		}
		lines, lerr := s.loadPaths(paths, opts)
		if lerr != nil {
			return metaOut(nil, false, lerr), true
		}
		return metaOut(lines, false, nil), true
	case "%print":
		if len(fields) > 2 {
			return metaOut(s.usage("usage: %print [name]"), false, nil), true
		}
		if len(fields) < 2 {
			return metaOut(s.doPrint("")), true
		}
		return metaOut(s.doPrint(fields[1])), true
	case "%save":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %save <file.sysml|file.ttl|file.json>"), false, nil), true
		}
		return metaOut(s.doSave(nameText(fields[1]))), true
	case "%verbosity":
		if len(fields) > 2 {
			return metaOut(s.usage("usage: %verbosity [quiet|normal|debug]"), false, nil), true
		}
		if len(fields) < 2 {
			return metaOut([]string{fmt.Sprintf("verbosity: %s", s.verbosity)}, false, nil), true
		}
		v, verr := ParseVerbosity(fields[1])
		if verr != nil {
			return metaOut([]string{errPrefix + verr.Error()}, false, nil), true
		}
		s.verbosity = v
		return metaOut([]string{fmt.Sprintf("verbosity: %s", v)}, false, nil), true
	case "%trace":
		return metaOut(s.doTrace(fields[1:]), false, nil), true
	case "%strict":
		return metaOut(s.doStrict(fields[1:]), false, nil), true
	case "%explain-code":
		return metaOut(s.doExplainCode(fields[1:]), false, nil), true
	case "%lint":
		return metaOut(s.doLint(fields[1:]), false, nil), true
	case "%schedule":
		return metaOut(s.doSchedule(fields[1:]), false, nil), true
	case "%seed":
		return metaOut(s.doSeed(fields[1:]), false, nil), true
	case "%draws":
		return metaOut(s.doDraws(fields[1:]), false, nil), true
	case "%clock-step":
		return metaOut(s.doClockStep(fields[1:]), false, nil), true
	case "%unit-system":
		return metaOut(s.doUnitSystem(fields[1:]), false, nil), true
	case "%budget":
		return metaOut(s.doBudget(), false, nil), true
	case "%jobs":
		return metaOut(s.doJobs(fields[1:]), false, nil), true
	case "%engines":
		return metaOut(s.doEngines(fields[1:]), false, nil), true
	case "%engine":
		return metaOut(s.doEngine(fields[1:]), false, nil), true
	case "%tool":
		return metaOut(s.doTool(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "%tool")))), true
	case "%replay":
		return metaOut(s.doReplay(fields[1:]), false, nil), true
	case "%search":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %search <substring>"), false, nil), true
		}
		return metaOut(s.doSearch(nameText(fields[1]))), true
	case "%builtins":
		return metaOut(s.doBuiltins()), true
	case "%quit", "%exit":
		return metaOut([]string{"goodbye"}, true, nil), true
	}
	return metaResult{}, false
}

// metaViewCommand answers the commands that show or draw a view, a graph or a
// run, reporting false for any other line.
func (s *Session) metaViewCommand(fields []string) (metaResult, bool) {
	switch fields[0] {
	case "%view":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %view <name>"), false, nil), true
		}
		return metaOut(s.doView(fields[1])), true
	case "%graphs":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %graphs <name>"), false, nil), true
		}
		return metaOut(s.doGraphs(fields[1])), true
	case "%render":
		return metaOut(s.metaRender(fields[1:])), true
	case "%viz":
		return metaOut(s.metaViz(fields[1:])), true
	case "%render-run":
		return metaOut(s.metaRenderRun(fields[1:])), true
	}
	return metaResult{}, false
}

// metaCheckCommand answers the %check-* commands, reporting false for any
// other line.
func (s *Session) metaCheckCommand(fields []string) (metaResult, bool) {
	var check func([]string) []string
	switch fields[0] {
	case "%check-diverge":
		check = s.doCheckDiverge
	case "%check-property":
		check = s.doCheckProperty
	case "%check-input":
		check = s.doCheckInput
	case "%check-assume":
		check = s.doCheckAssume
	case "%check-witness":
		check = s.doCheckWitness
	case "%check-bounds":
		check = s.doCheckBounds
	default:
		return metaResult{}, false
	}
	return metaOut(check(fields[1:]), false, nil), true
}

// doTrace answers %trace: an argument switches tracing on, off or to record
// (recording without printing), and the reply states the setting in force.
func (s *Session) doTrace(args []string) []string {
	if len(args) >= 1 {
		mode, ok := parseTraceMode(args[0])
		if !ok {
			return []string{fmt.Sprintf("error: unknown trace setting %q (want on, off or record)", args[0])}
		}
		s.setTraceMode(mode)
	}
	return []string{fmt.Sprintf("trace: %s", s.tracingMode())}
}

// metaRender reads the %render name, form and optional rendering settings,
// including a source-link template, then renders the view they name.
func (s *Session) metaRender(args []string) ([]string, bool, error) {
	name, form, opts, overlay, depth, usage := parseRenderArgs(args)
	if usage != nil {
		return s.usage(usage...), false, nil
	}
	return s.doRender(name, form, opts, overlay, depth)
}

// renderOptionWord reports whether word is a rendering option rather than a
// form, so the text form is understood before it.
func renderOptionWord(word string) bool {
	if strings.HasPrefix(word, "show=") || strings.HasPrefix(word, "link=") || strings.HasPrefix(word, depthOption) || strings.HasPrefix(word, compartmentsOption) || strings.HasPrefix(word, rolesOption) {
		return true
	}
	if o, ok := view.ParseOverlay(word); ok && o != "" {
		return true
	}
	if _, ok := view.ParseDrawingStyle(word); ok {
		return true
	}
	if _, ok := view.ParsePorts(word); ok {
		return true
	}
	_, ok := view.ParseLines(word)
	return ok
}

// renderUsageOf is what parseRenderArgs answers when the arguments do not read.
func renderUsageOf(line string) (string, view.Form, view.Options, view.Overlay, int, []string) {
	return "", "", view.Options{}, "", 0, []string{line}
}

// parseRenderArgs reads %render's arguments: the view, the form and the options
// after it; usage is what to print instead when they do not read.
func parseRenderArgs(args []string) (name string, form view.Form, opts view.Options, overlay view.Overlay, depth int, usage []string) {
	if len(args) < 1 {
		return renderUsageOf(renderUsage)
	}
	r := renderArgs{form: view.FormText}
	options := min(2, len(args))
	if len(args) >= 2 {
		switch {
		case slices.Contains(view.Forms(), view.Form(args[1])):
			r.form = view.Form(args[1])
		case renderOptionWord(args[1]):
			options = 1
		default:
			return renderUsageOf(fmt.Sprintf("unknown form %q; %s", args[1], renderUsage))
		}
	}
	for _, word := range args[options:] {
		if usage := r.read(word); usage != "" {
			return renderUsageOf(usage)
		}
	}
	return args[0], r.form, r.opts, r.overlay, r.depth, nil
}

// renderArgs accumulates %render's options as the words after the form are read.
type renderArgs struct {
	form     view.Form
	opts     view.Options
	overlay  view.Overlay
	depth    int
	linkSet  bool
	depthSet bool
}

// read reads one option word, answering the usage to print when it does not
// read or repeats an option already given.
func (r *renderArgs) read(word string) string {
	if o, ok := view.ParseOverlay(word); ok && o != "" {
		return setOnce(&r.overlay, o)
	}
	if strings.HasPrefix(word, "show=") {
		return r.readShown(strings.TrimPrefix(word, "show="))
	}
	if strings.HasPrefix(word, depthOption) {
		return r.readDepth(strings.TrimPrefix(word, depthOption))
	}
	if strings.HasPrefix(word, "link=") {
		return r.readLink(strings.TrimPrefix(word, "link="))
	}
	if strings.HasPrefix(word, compartmentsOption) {
		return r.readCompartments(strings.TrimPrefix(word, compartmentsOption))
	}
	if strings.HasPrefix(word, rolesOption) {
		return r.readRoles(strings.TrimPrefix(word, rolesOption))
	}
	if style, ok := view.ParseDrawingStyle(word); ok {
		return setOnce(&r.opts.Style, style)
	}
	if ports, ok := view.ParsePorts(word); ok {
		return setOnce(&r.opts.Ports, ports)
	}
	if lines, ok := view.ParseLines(word); ok {
		return setOnce(&r.opts.Lines, lines)
	}
	return r.readPalette(word)
}

// setOnce sets an option given once; a repeat answers the usage.
func setOnce[T ~string](option *T, value T) string {
	if *option != "" {
		return renderUsage
	}
	*option = value
	return ""
}

func (r *renderArgs) readShown(names string) string {
	if r.opts.Show != nil {
		return renderUsage
	}
	shown, err := view.ParseShown(names)
	if err != nil || shown == nil {
		return fmt.Sprintf("show= names the optional notation elements to draw, %s; %s", view.ElementNames(), renderUsage)
	}
	r.opts.Show = shown
	return ""
}

func (r *renderArgs) readCompartments(name string) string {
	if r.opts.Compartments != "" {
		return renderUsage
	}
	compartments, ok := view.ParseCompartments(name)
	if !ok {
		return fmt.Sprintf("compartments= names the folding of a tree's owned members into compartment rows, %s; %s", view.CompartmentsNames(), renderUsage)
	}
	r.opts.Compartments = compartments
	return ""
}

func (r *renderArgs) readRoles(name string) string {
	if r.opts.Roles != "" {
		return renderUsage
	}
	roles, ok := view.ParseRoles(name)
	if !ok {
		return fmt.Sprintf("roles= names how the actors and subjects of cases are drawn, %s; %s", view.RolesNames(), renderUsage)
	}
	r.opts.Roles = roles
	return ""
}

func (r *renderArgs) readDepth(levels string) string {
	if r.depthSet {
		return renderUsage
	}
	r.depthSet = true
	depth, err := view.ParseDepth(levels)
	if err != nil {
		return err.Error() + "; " + renderUsage
	}
	r.depth = depth
	return ""
}

func (r *renderArgs) readLink(template string) string {
	if r.linkSet {
		return renderUsage
	}
	r.opts.Links.Template = template
	if err := view.ParseLinkTemplate(template); err != nil {
		return err.Error() + "; " + renderUsage
	}
	r.linkSet = true
	return ""
}

// readPalette reads a word no other option claimed as a palette, which only the
// diagram forms take.
func (r *renderArgs) readPalette(word string) string {
	if !r.form.TakesPalette() {
		return fmt.Sprintf("a palette fills the mermaid, dot, plantuml, d2 and drawio forms only, not %s; %s", r.form, renderUsage)
	}
	palette, ok := view.ParsePalette(word)
	if !ok {
		return (&view.UnknownPaletteError{Name: word}).Error() + "; " + renderUsage
	}
	return setOnce(&r.opts.Palette, palette)
}

// metaModelCommand runs a model-level command, reporting whether the line
// named one.
func (s *Session) metaModelCommand(fields []string, line string) (metaResult, bool) {
	switch fields[0] {
	case "%instantiate":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %instantiate <name>"), false, nil), true
		}
		return metaOut(s.doInstantiate(fields[1])), true
	case "%eval":
		if len(fields) < 2 {
			return metaOut(s.usage(evalUsage), false, nil), true
		}
		tail := strings.TrimPrefix(strings.TrimSpace(line), "%eval")
		return metaOut(s.doEvalLine(strings.TrimSpace(tail))), true
	case "%features":
		if len(fields) < 2 {
			return metaOut(s.usage(featuresUsageLine()), false, nil), true
		}
		listing, perr := parseFeatureListing(fields[2:])
		if perr != nil {
			return metaOut([]string{errPrefix + perr.Error(), featuresUsageLine()}, false, nil), true
		}
		return metaOut(s.doFeatures(fields[1], listing)), true
	case "%metadata":
		if len(fields) != 2 {
			return metaOut(s.usage(metadataUsage), false, nil), true
		}
		return metaOut(s.doMetadata(fields[1])), true
	case "%instances":
		return metaOut(s.doInstances()), true
	case "%calc":
		if len(fields) < 2 {
			return metaOut(s.usage("usage: %calc <name> [args...]"), false, nil), true
		}
		name, argText := splitCalcArgs(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "%calc")))
		return metaOut(s.doCalc(name, argText)), true
	case cmdAnalysis:
		if len(fields) < 2 {
			return metaOut(s.usage(analysisUsage), false, nil), true
		}
		return metaOut(s.doAnalysis(strings.TrimPrefix(strings.TrimSpace(line), cmdAnalysis))), true
	case cmdRecord:
		if len(fields) < 2 {
			return metaOut(s.usage(recordUsage), false, nil), true
		}
		return metaOut(s.doRecord(strings.TrimPrefix(strings.TrimSpace(line), cmdRecord))), true
	case cmdImport:
		return metaOut(s.doImport(strings.TrimPrefix(strings.TrimSpace(line), cmdImport))), true
	case cmdImportDiagram:
		return metaOut(s.doImportDiagram(strings.TrimPrefix(strings.TrimSpace(line), cmdImportDiagram))), true
	case cmdRefactor:
		return metaOut(s.doRefactor(strings.TrimPrefix(strings.TrimSpace(line), cmdRefactor))), true
	case cmdSweep:
		if len(fields) < 2 {
			return metaOut(s.usage(sweepUsage), false, nil), true
		}
		return metaOut(s.doSweep(strings.TrimPrefix(strings.TrimSpace(line), cmdSweep))), true
	case cmdSamples:
		if len(fields) < 2 {
			return metaOut(s.usage(samplesUsage), false, nil), true
		}
		return metaOut(s.doSamples(strings.TrimPrefix(strings.TrimSpace(line), cmdSamples))), true
	case cmdRuns:
		if len(fields) < 2 {
			return metaOut(s.usage(runsUsage), false, nil), true
		}
		return metaOut(s.doRuns(strings.TrimPrefix(strings.TrimSpace(line), cmdRuns))), true
	case cmdRunQuery:
		if len(fields) < 2 {
			return metaOut(s.usage(runQueryUsage), false, nil), true
		}
		return metaOut(s.doRunQuery(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), cmdRunQuery)))), true
	case cmdRenderDocument:
		if len(fields) < 2 {
			return metaOut(s.usage(renderDocumentUsage), false, nil), true
		}
		return metaOut(s.doRenderDocument(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), cmdRenderDocument)))), true
	case constraintCommand:
		if len(fields) < 2 {
			return metaOut(s.usage(constraintUsage), false, nil), true
		}
		return metaOut(s.doConstraint(strings.TrimPrefix(strings.TrimSpace(line), constraintCommand))), true
	case requirementCommand:
		if len(fields) < 2 {
			return metaOut(s.usage(requirementUsage), false, nil), true
		}
		return metaOut(s.doRequirement(strings.TrimPrefix(strings.TrimSpace(line), requirementCommand))), true
	case "%satisfy":
		return metaOut(s.doSatisfy(fields[1:])), true
	case "%eval-all":
		return metaOut(s.doEvalAll(fields[1:])), true
	case "%validate-all":
		if len(fields) > 2 {
			return metaOut(s.usage("usage: %validate-all [name]"), false, nil), true
		}
		return metaOut(s.doValidateAll(fields[1:])), true
	case "%validate":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %validate <object>"), false, nil), true
		}
		return metaOut(s.doValidate(fields[1])), true
	case "%check":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %check <name>"), false, nil), true
		}
		return metaOut(s.doCheck(fields[1])), true
	case "%explain":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %explain <name>"), false, nil), true
		}
		return metaOut(s.doExplain(fields[1])), true
	case "%solve":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %solve <name>"), false, nil), true
		}
		return metaOut(s.doSolve(fields[1])), true
	case "%configure":
		return metaOut(s.doConfigure(fields[1:])), true
	case "%optimize":
		return metaOut(s.doOptimize(fields[1:])), true
		// Action debugging
	}
	return metaResult{}, false
}

// metaDebugCommand runs an execution-debugging command, reporting whether
// the line named one.
func (s *Session) metaDebugCommand(fields []string, line string) (metaResult, bool) {
	switch fields[0] {
	case "%action":
		if len(fields) < 2 {
			return metaOut(s.usage("usage: %action <name> [<object>]"), false, nil), true
		}
		return metaOut(s.doAction(fields[1], fields[2:])), true
	case "%step":
		return metaOut(s.doStep()), true
	case "%continue":
		return metaOut(s.doContinue()), true
	case "%tokens":
		return metaOut(s.doTokens()), true
	case "%break":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %break <node>"), false, nil), true
		}
		return metaOut(s.doBreak(nameText(fields[1]))), true
	case "%stop":
		return metaOut(s.doStop()), true
	case "%occurrence":
		if len(fields) != 2 {
			return metaOut(s.usage("usage: %occurrence <name>"), false, nil), true
		}
		return metaOut(s.withTrace(s.runOccurrence(nameText(fields[1]))).Lines, false, nil), true
	// State machine debugging
	case "%state":
		if len(fields) < 2 {
			return metaOut(s.usage("usage: %state <name> [<object>]"), false, nil), true
		}
		return metaOut(s.doStateMachine(fields[1], fields[2:])), true
	case cmdInvoke:
		if len(fields) < 3 {
			return metaOut(s.usage("usage: %invoke <object> <operation> [<expression> ... | <parameter>=<expression> ...]"), false, nil), true
		}
		object, operation, args := splitInvokeLine(strings.TrimPrefix(strings.TrimSpace(line), cmdInvoke))
		return metaOut(s.doInvoke(object, operation, args)), true
	case cmdQuery:
		if len(fields) < 2 {
			return metaOut(s.usage(queryUsage), false, nil), true
		}
		text, asView := cutAsView(strings.TrimPrefix(strings.TrimSpace(line), cmdQuery))
		if text == "" {
			return metaOut(s.usage(queryUsage), false, nil), true
		}
		if asView {
			defer s.writingResultViews()()
		}
		lines, written, err := s.query(text)
		if asView && written != "" {
			return metaOut(viewLines(written), false, nil), true
		}
		if err != nil {
			return metaOut([]string{errPrefix + err.Error()}, false, nil), true
		}
		if len(lines) == 0 {
			return metaOut([]string{"no elements matched"}, false, nil), true
		}
		return metaOut(lines, false, nil), true
	case "%send":
		return metaOut(s.doSend(strings.TrimPrefix(strings.TrimSpace(line), "%send"))), true
	case "%events":
		return metaOut(s.doEvents()), true
	case "%current":
		return metaOut(s.doCurrent()), true
	case "%advance":
		if len(fields) < 2 {
			return metaOut(s.usage("usage: %advance <time>"), false, nil), true
		}
		return metaOut(s.doAdvance(strings.Join(fields[1:], " "))), true
	}
	return metaResult{}, false
}

// doInstantiate creates an instance of a part def. A runtime that cannot be
// created at all is unrecoverable, while a name the session cannot resolve is
// reported at the prompt.
func (s *Session) doInstantiate(name string) ([]string, bool, error) {
	if _, err := s.getOrCreateRuntime(); err != nil {
		return nil, false, fmt.Errorf("runtime init: %w", err)
	}

	lines, err := s.instantiateLines(name)
	if err != nil {
		return []string{errPrefix + err.Error()}, false, nil
	}
	return lines, false, nil
}

// evalUsage is what %eval accepts: an expression, optionally pinned to the
// context it is evaluated in.
const evalUsage = "usage: %eval [in <qualified-name> | <object-path> | #<id> :] <expression>"

// doEvalLine carries out %eval, in the context the line pins when it names one.
func (s *Session) doEvalLine(tail string) ([]string, bool, error) {
	rest, pinned := cutWord(tail, "in")
	if !pinned {
		// `in` alone is the pinned form with everything it needs left out.
		if strings.TrimSpace(tail) == "in" {
			return s.usage(evalUsage), false, nil
		}
		return s.doEval(tail)
	}
	// `in` is a keyword, so it cannot start an expression: a tail beginning with
	// it is the pinned form, malformed or not.
	name, expr, ok := splitPinnedContext(rest)
	if !ok {
		return s.usage(evalUsage), false, nil
	}
	lines, err := s.evalIn(name, expr)
	if err != nil {
		s.noteIfMaterializationFailure(err)
		return []string{errPrefix + err.Error()}, false, nil
	}
	return lines, false, nil
}

// cutWord removes a leading word from text, reporting whether it was there.
func cutWord(text, word string) (string, bool) {
	rest, ok := strings.CutPrefix(text, word)
	if !ok || rest == "" || !(rest[0] == ' ' || rest[0] == '\t') {
		return text, false
	}
	return strings.TrimSpace(rest), true
}

// splitPinnedContext reads `<qualified-name> : <expression>`, the tail of a
// pinned %eval. The separator is the first `:` outside a quoted name that is not
// part of a `::` qualifier.
func splitPinnedContext(tail string) (name, expr string, ok bool) {
	at := contextSeparator(tail)
	if at < 0 {
		return "", "", false
	}
	name = strings.TrimSpace(tail[:at])
	expr = strings.TrimSpace(tail[at+1:])
	return name, expr, name != "" && expr != ""
}

// contextSeparator locates the `:` that separates a pinned context from the
// expression, or -1 for a tail that states none.
func contextSeparator(tail string) int {
	inName, escaped := false, false
	for i := 0; i < len(tail); i++ {
		switch {
		case escaped:
			escaped = false
		case tail[i] == '\\':
			escaped = true
		case tail[i] == '\'':
			inName = !inName
		case inName || tail[i] != ':':
		case i+1 < len(tail) && tail[i+1] == ':':
			i++ // a qualifier, not the separator
		default:
			return i
		}
	}
	return -1
}

// evalIn evaluates an expression in the context the command pinned: the object
// the reference denotes (`ctx`, `#3`, `ctx.recv`), whose feature values it then
// reads as `%eval` does after `%instantiate`, or else the named element's own
// namespace. The expression is parsed before the reference materializes anything.
func (s *Session) evalIn(name, expr string) ([]string, error) {
	node, diags := parseExprAlone(expr)
	if len(diags) > 0 {
		return nil, exprError(expr, diags[0].Message, diags[0].Span, len(exprPrefix))
	}
	if node == nil {
		return nil, errors.New("could not parse expression")
	}
	inst, label, rerr := s.resolveObject(name)
	var noInstance *NotInstantiatedError
	if rerr != nil && (objref.LooksLikePath(name) || !errors.As(rerr, &noInstance)) {
		return nil, rerr
	}
	var (
		sym *symbols.Symbol
		fqn string
	)
	if inst != nil {
		sym, fqn = inst.Type, label
	} else {
		var lerr error
		if sym, fqn, lerr = s.lookupSymbol(name); lerr != nil {
			return nil, lerr
		}
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, err
	}
	scope := s.contextScope(sym)
	if scope == nil {
		return nil, fmt.Errorf("%s names no namespace to evaluate in", fqn)
	}
	if inst != nil {
		val, err := ctx.EvalWithScopeOn(node, scope, inst)
		if err != nil {
			return nil, evalError(expr, err, len(exprPrefix))
		}
		return []string{
			fmt.Sprintf("✓ %s%s", expr, onInstance(inst, label)),
			fmt.Sprintf("  = %s", formatValue(ctx, val)),
		}, nil
	}
	val, err := ctx.EvalWithScope(node, scope)
	if err != nil {
		return nil, evalError(expr, err, len(exprPrefix))
	}
	return []string{
		fmt.Sprintf("✓ %s (in %s)", expr, declarationNotation(sym)),
		fmt.Sprintf("  = %s", formatValue(ctx, val)),
	}, nil
}

// contextScope is the namespace a pinned context evaluates in: the element's own
// scope, so its members are named without qualification, else the scope it was
// declared in, searched through every session document.
func (s *Session) contextScope(sym *symbols.Symbol) *symbols.Scope {
	if sym == nil {
		return nil
	}
	if sym.Scope != nil {
		return sym.Scope
	}
	for _, doc := range s.sessionDocs() {
		if scope := declaringScope(sym, doc.Scope); scope != nil {
			return scope
		}
	}
	return nil
}

// nameText is the text a quoted argument names, for a command matching a name
// rather than resolving one: the quotes are notation, not part of the name.
func nameText(arg string) string {
	if plain, ok := plainName(arg); ok {
		return plain
	}
	return arg
}

// doEval evaluates an expression.
func (s *Session) doEval(expr string) ([]string, bool, error) {
	lines, err := s.evalExpr(expr)
	if err != nil {
		s.noteIfMaterializationFailure(err)
		return []string{errPrefix + err.Error()}, false, nil
	}
	return lines, false, nil
}

// evalExpr evaluates an expression, reporting a failure as an error rather than
// as a line of output so a caller outside the prompt can act on it.
func (s *Session) evalExpr(expr string) ([]string, error) {
	ev, err := s.evalValue(expr)
	return ev.lines, err
}

// evalValue evaluates an expression as evalExpr does, keeping the value beside
// the lines the prompt prints for it. An expression that fails naming a root
// namespace a workspace file declares is evaluated again once that file loads.
func (s *Session) evalValue(expr string) (evaluated, error) {
	ev, err := s.evalValueOnce(expr)
	if err == nil {
		return ev, nil
	}
	notices, loaded := s.loadWorkspaceForText(expr)
	if !loaded {
		return ev, withNotices(err, notices)
	}
	ev, err = s.evalValueOnce(expr)
	ev.lines = append(notices, ev.lines...)
	return ev, withNotices(err, notices)
}

// withNotices carries what resolving against the workspace reported under the
// error it did not avert, so the user reads why before what failed.
func withNotices(err error, notices []string) error {
	if err == nil || len(notices) == 0 {
		return err
	}
	return fmt.Errorf("%w\n%s", err, strings.Join(notices, "\n"))
}

// evalValueOnce evaluates an expression against the session as it stands.
func (s *Session) evalValueOnce(expr string) (evaluated, error) {
	// Try literal evaluation first (works even with empty session)
	literalResult, isLiteral, litErr := s.tryEvalLiteral(expr)
	if isLiteral {
		return literalResult, litErr
	}

	declared := s.hasDeclarations()

	// The library is indexed with or without session declarations, so a name it
	// declares is answered from it; only compound expressions, handled below,
	// need the session's own documents.
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		if !declared {
			return evaluated{}, s.errWithoutDeclarations(expr)
		}
		return evaluated{}, err
	}

	// Try feature reference lookup, simple ("%eval x") or qualified
	// ("%eval Demo::Vehicle::mass"). A name the session did not declare may
	// still be reachable through an import, which the expression path below
	// resolves, so a lookup failure is only reported if that path fails too.
	var (
		sym       *symbols.Symbol
		fqn       string
		lookupErr error
	)
	if isSymbolReference(expr) {
		sym, fqn, lookupErr = s.lookupSymbol(expr)
		// A name several declarations answer to is reported, never resolved to
		// whichever of them the prompt's scope happens to reach.
		var ambiguous *AmbiguousNameError
		if errors.As(lookupErr, &ambiguous) {
			return evaluated{}, lookupErr
		}
	}
	if sym != nil {
		return s.evalSymbol(ctx, expr, fqn, sym)
	}

	// A compound expression is evaluated in the session's own namespace; an empty
	// session has none, so only the library answers there.
	if !declared {
		return s.evalWithoutDeclarations(ctx, expr)
	}

	return s.evalCompound(ctx, expr, lookupErr)
}

// evalSymbol evaluates a reference to sym: the value the subject object holds
// for it, the literal, unit or function it is, or the value it declares.
func (s *Session) evalSymbol(ctx *runtime.Context, expr, fqn string, sym *symbols.Symbol) (evaluated, error) {
	// An object carrying the feature makes this a question about that object,
	// as a check of a condition is: read the feature value, which holds the value the
	// object actually has, rather than the value the declaration defaults to.
	inst, owner, subjErr := s.subjectFor(expr, fqn, sym)
	if subjErr != nil {
		return evaluated{}, subjErr
	}
	if inst != nil {
		if _, ok := inst.FeatureValues[sym.Name]; ok {
			return heldValue(ctx, expr, inst, owner, sym)
		}
	} else if ev, ok, err := s.modelRead(ctx, expr); ok {
		// A member of a definition or usage is read as that context holds it.
		return ev, err
	}
	// An enumeration literal is a value even though it declares none.
	if val, isLiteral, err := ctx.EnumerationLiteralValue(sym); isLiteral {
		return declaredAnswer(ctx, expr, val, err)
	}
	// A measurement unit is the reference it declares, whatever defines it.
	if val, isUnit, err := ctx.MeasurementUnitValue(sym); isUnit {
		return declaredAnswer(ctx, expr, val, err)
	}
	// A calc definition is the function it declares.
	if val, isFunction, err := ctx.FunctionValue(sym); isFunction {
		return declaredAnswer(ctx, expr, val, err)
	}
	// A valueless usage may still name a value its own features shape.
	// So may a usage its owner's notation implies, which declares no node of its own.
	if _, isUsage := sym.Decl.(*ast.Usage); !isUsage && !impliedUsage(sym) && !declaresValue(sym) {
		return evaluated{}, fmt.Errorf("%q has no value to evaluate", expr)
	}
	// Read as the declaration is read: in its own scope, against its declared type.
	val, err := ctx.EvalDeclaredValue(sym)
	if err != nil {
		if !declaresValue(sym) && errors.Is(err, runtime.ErrNoValue) {
			return evaluated{}, fmt.Errorf("%q has no value to evaluate", expr)
		}
		return evaluated{}, fmt.Errorf("evaluation failed: %w", err)
	}
	return answered(expr, ctx, val, formatValue(ctx, val)), nil
}

// heldValue answers the value inst holds for the feature sym names.
func heldValue(ctx *runtime.Context, expr string, inst *runtime.Instance, owner string, sym *symbols.Symbol) (evaluated, error) {
	fv, err := inst.GetFeatureValue(ctx, sym.Name)
	if err != nil {
		return evaluated{}, fmt.Errorf("evaluation failed: %w", err)
	}
	val, readErr := fv.ReadValue(fv.Feature.Name)
	ev := answered(expr+onInstance(inst, owner), ctx, val, formatFeatureValue(ctx, fv))
	ev.unset = runtime.IsUninitializedFeatureValue(readErr)
	return ev, nil
}

// declaredAnswer answers a value a declaration is, or the failure to read it.
func declaredAnswer(ctx *runtime.Context, expr string, val runtime.Value, err error) (evaluated, error) {
	if err != nil {
		return evaluated{}, fmt.Errorf("evaluation failed: %w", err)
	}
	return answered(expr, ctx, val, formatValue(ctx, val)), nil
}

// evalCompound evaluates expr as an attribute value appended to the transcript;
// lookupErr, the failure to read expr as a name, is reported when that fails too.
func (s *Session) evalCompound(ctx *runtime.Context, expr string, lookupErr error) (evaluated, error) {
	// Complex expression with feature refs - parsed after the transcript, the
	// loaded files masked out of it as they are out of the transcript document
	typed, _ := s.transcript()
	tempSrc := typed + fmt.Sprintf("\nattribute __eval__ = %s;", expr)
	p := parser.New(source.New("eval", []byte(tempSrc)))
	root := p.ParseFile()

	if len(p.Diagnostics) > 0 {
		if lookupErr != nil {
			return evaluated{}, lookupErr
		}
		// These diagnostics describe the session fragment the expression was
		// appended to, so the expression is parsed on its own to report the
		// first error that is about what was typed.
		if _, diags := parseExprAlone(expr); len(diags) > 0 {
			return evaluated{}, exprError(expr, diags[0].Message, diags[0].Span, len(exprPrefix))
		}
		return evaluated{}, fmt.Errorf("parse failed: %s", p.Diagnostics[0].Message)
	}

	evalUsage := evalAttribute(root)
	if evalUsage == nil || evalUsage.Value == nil {
		return evaluated{}, errors.New("could not parse expression")
	}

	// Evaluated in the namespace the session is working in, so a compound
	// expression names what a member written there would: the session's
	// features and the units its imports bring in.
	val, err := ctx.EvalWithScope(evalUsage.Value, s.promptScope())
	if err != nil {
		if lookupErr != nil {
			return evaluated{}, lookupErr
		}
		return evaluated{}, evalError(expr, err, len(tempSrc)-len(expr)-1)
	}

	return answered(expr, ctx, val, formatValue(ctx, val)), nil
}

// evalAttribute finds the __eval__ attribute, the last member of the parsed
// transcript, that carries the expression to evaluate.
func evalAttribute(root *ast.RootNamespace) *ast.Usage {
	for i := len(root.Members) - 1; i >= 0; i-- {
		member := root.Members[i]
		if membership, ok := member.(*ast.Membership); ok {
			member = membership.Member
		}
		if usage, ok := member.(*ast.Usage); ok && usage.Value != nil {
			if usage.Ident.Name == "__eval__" || usage.Ident.ShortName == "__eval__" {
				return usage
			}
		}
	}
	return nil
}

// declaresValue reports whether sym's declaration binds a value of its own: a
// usage's `= expr`, or the value a require/assume constraint binds.
func declaresValue(sym *symbols.Symbol) bool {
	if oc, ok := ast.OwnedConstraintOf(sym.Decl); ok {
		return oc.Value != nil
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.Value != nil
}

// impliedUsage reports a usage the notation of its owner implies: a flow's end or the feature it owns.
func impliedUsage(sym *symbols.Symbol) bool {
	_, implied := symbols.ImpliedDeclOf(sym)
	return implied && sym.Kind.IsFeature()
}

// exprPrefix wraps an expression as a declaration of its own, so parsing it
// alone reports positions the typed expression explains.
const exprPrefix = "attribute __lit__ = "

// parseExprAlone parses expr as the value of a declaration of its own, so its
// diagnostics are about the expression rather than about a session fragment it
// was appended to. Spans are offsets into exprPrefix + expr.
func parseExprAlone(expr string) (ast.Node, []parser.Diagnostic) {
	p := parser.New(source.New("literal", []byte(exprPrefix+expr+";")))
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		return nil, p.Diagnostics
	}
	if len(root.Members) == 0 {
		return nil, nil
	}
	member := root.Members[0]
	if mem, ok := member.(*ast.Membership); ok {
		member = mem.Member
	}
	usage, ok := member.(*ast.Usage)
	if !ok {
		return nil, nil
	}
	return usage.Value, nil
}

// errWithoutDeclarations reports why an expression an empty session could not
// answer failed. Only a failure declarations would answer — a name nothing
// declares — is met with the no-declarations message, carrying the resolver's
// hint for the name; a syntax error or a real evaluation failure, such as a
// division by zero, is the answer itself.
func (s *Session) errWithoutDeclarations(expr string) error {
	value, diags := parseExprAlone(expr)
	if len(diags) > 0 {
		return exprError(expr, diags[0].Message, diags[0].Span, len(exprPrefix))
	}
	if value != nil {
		if ctx, err := emptyRuntime(s.budgets, s.unitSystem); err == nil {
			_, evalErr := ctx.Eval(value)
			if evalErr != nil && !declarationsWouldAnswer(evalErr) {
				return evalError(expr, evalErr, len(exprPrefix))
			}
			if errors.Is(evalErr, runtime.ErrUnresolvedReference) {
				return fmt.Errorf("%s: %w", noDeclarationsLoaded, evalErr)
			}
		}
	}
	return errors.New(noDeclarationsLoaded)
}

// evalWithoutDeclarations answers an expression over the library alone in the
// session's runtime, so an object it reaches is one %features shows.
func (s *Session) evalWithoutDeclarations(ctx *runtime.Context, expr string) (evaluated, error) {
	value, diags := parseExprAlone(expr)
	if len(diags) > 0 {
		return evaluated{}, exprError(expr, diags[0].Message, diags[0].Span, len(exprPrefix))
	}
	if value == nil {
		return evaluated{}, errors.New(noDeclarationsLoaded)
	}
	val, err := ctx.Eval(value)
	switch {
	case err == nil:
		return answered(expr, ctx, val, formatValue(ctx, val)), nil
	case !declarationsWouldAnswer(err):
		return evaluated{}, evalError(expr, err, len(exprPrefix))
	case errors.Is(err, runtime.ErrUnresolvedReference):
		return evaluated{}, fmt.Errorf("%s: %w", noDeclarationsLoaded, err)
	default:
		return evaluated{}, errors.New(noDeclarationsLoaded)
	}
}

// noDeclarationsLoaded is why an empty session cannot answer a name.
const noDeclarationsLoaded = "no declarations loaded (literals work, but feature references need declarations)"

// declarationsWouldAnswer reports whether err is a failure declarations would
// answer — a name, a unit or a feature's value nothing declares — rather than
// the answer of the expression itself. A result the expression's own body never
// binds is also no value, but one no declaration would supply.
func declarationsWouldAnswer(err error) bool {
	var noValue *runtime.NoValueError
	return errors.Is(err, runtime.ErrUnresolvedReference) ||
		errors.Is(err, semantics.ErrNotAUnit) ||
		errors.As(err, &noValue)
}

// evalError reports an evaluation failure, giving one that carries the span of
// the expression it failed in the caret treatment declarations get. base is the
// offset expr starts at in the text the span was measured in.
func evalError(expr string, err error, base int) error {
	var operand *runtime.OperandTypeError
	// A span is a position in the typed expression only when the operator was
	// written there; one in a declaration the expression reached keeps the
	// wrapped message, which names the calc or feature it is in.
	if errors.As(err, &operand) && mismatchInExpr(expr, operand, base) {
		return exprError(expr, operand.Error(), operand.Span, base)
	}
	return fmt.Errorf("evaluation failed: %w", err)
}

// mismatchInExpr reports whether the mismatch was written in expr: its span has
// to land inside expr and the text there has to be the operator it names, since
// a span alone is an offset a declaration in another file could also occupy.
func mismatchInExpr(expr string, operand *runtime.OperandTypeError, base int) bool {
	start, end := operand.Span.Offset-base, operand.Span.End()-base
	if start < 0 || end > len(expr) || start >= end {
		return false
	}
	return strings.Contains(expr[start:end], operand.Op)
}

// emptyRuntime is a context over an empty model, which answers an expression of
// literals alone and nothing a session declares, in the unit system given.
func emptyRuntime(budgets runtime.Budgets, unitSystem semantics.UnitSystem) (*runtime.Context, error) {
	resolver := resolve.New(libs.NewModelIndex())
	model := runtime.NewModel(passes.NewTypedModel(resolver), resolver)
	model.SetExpressionParser(lower.ExpressionReader(parser.ParseOneExpression, model.Resolver()))
	ctx := runtime.NewContext(model, budgets.MaxSteps)
	if err := ctx.SetBudgets(budgets); err != nil {
		return nil, err
	}
	if err := ctx.SetUnitSystem(unitSystem); err != nil {
		return nil, err
	}
	return ctx, nil
}

// tryEvalLiteral attempts to evaluate standalone literal expressions. It reports
// whether the expression is one it answered, and what an answered one failed on.
func (s *Session) tryEvalLiteral(expr string) (evaluated, bool, error) {
	// A name the session declares is answered by that declaration, so the empty
	// model this pass evaluates in must not answer for it: a library operation
	// reached by its unqualified name would otherwise stand in for a calc the
	// session wrote under the same name.
	if s.declaresANameIn(expr) {
		return evaluated{}, false, nil
	}

	// Parse as standalone attribute
	value, diags := parseExprAlone(expr)
	if len(diags) > 0 || value == nil {
		return evaluated{}, false, nil
	}

	// What an element reflects reads the session's declarations about it, a `featuring` or an
	// `about` annotation of a library element included, so the empty model does not answer it.
	if s.hasDeclarations() && reflectsOnAnElement(value) {
		return evaluated{}, false, nil
	}

	// Use runtime context with empty model (no symbols needed for literals)
	ctx, err := emptyRuntime(s.budgets, s.unitSystem)
	if err != nil {
		return evaluated{}, false, nil
	}

	val, err := ctx.Eval(value)
	if err != nil {
		// A failure the session's declarations could answer — a name or a unit
		// this empty model knows nothing of — is not the answer, so the
		// expression is evaluated again in the session. A failure that is the
		// answer to an expression of literals alone, such as an index that names
		// no position, is reported here instead of being hidden behind "no
		// declarations loaded".
		if isLiteralAnswerError(err) {
			return evaluated{}, true, evalError(expr, err, len(exprPrefix))
		}
		return evaluated{}, false, nil
	}
	// An object is one of the session's, where %features can reach it, not of
	// this throwaway model: the session materializes the declaration itself.
	if ctx.HoldsObject(val) {
		return evaluated{}, false, nil
	}

	return answered(expr, ctx, val, formatValue(ctx, val)), true, nil
}

// reflectsOnAnElement reports whether the expression reads an element's metaobject, by
// `x meta T` or `x.metadata`.
func reflectsOnAnElement(expr ast.Node) bool {
	reflects := false
	ast.Inspect(expr, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.MetadataAccessExpr:
			reflects = true
		case *ast.OperatorExpr:
			reflects = reflects || v.Operator == ast.OpMeta
		}
		return !reflects
	})
	return reflects
}

// doBudget lists the bounds one run of this session may spend, each with the
// variable that raises it.
func (s *Session) doBudget() []string {
	b := s.budgets
	return []string{
		"budgets (each bounds one run, not the session):",
		fmt.Sprintf("  evaluation steps     %-10d %s", b.MaxSteps, runtime.MaxStepsEnvVar),
		fmt.Sprintf("  action steps         %-10d %s", b.MaxActionSteps, runtime.MaxActionStepsEnvVar),
		fmt.Sprintf("  state events         %-10d %s", b.MaxStateEvents, runtime.MaxStateEventsEnvVar),
		fmt.Sprintf("  do action steps      %-10d %s", b.MaxDoSteps, runtime.MaxDoStepsEnvVar),
		fmt.Sprintf("  collection elements  %-10d %s", b.MaxElements, runtime.MaxElementsEnvVar),
		fmt.Sprintf("  nested calc depth    %-10d %s", b.MaxCalcDepth, runtime.MaxCalcDepthEnvVar),
		fmt.Sprintf("  sweep runs           %-10d %s", b.MaxSweepRuns, runtime.MaxSweepRunsEnvVar),
		fmt.Sprintf("  integer bits         %-10d %s", b.MaxIntegerBits, runtime.MaxIntegerBitsEnvVar),
	}
}

// declaresANameIn reports whether the session declares any name the expression
// uses, in the document root or in the namespace a prompt expression is
// evaluated in.
func (s *Session) declaresANameIn(expr string) bool {
	var scopes []*symbols.Scope
	for _, doc := range s.sessionDocs() {
		if doc.Scope != nil {
			scopes = append(scopes, doc.Scope)
		}
	}
	if len(scopes) == 0 {
		return false
	}
	if prompt := s.promptScope(); prompt != nil && prompt != scopes[0] {
		scopes = append(scopes, prompt)
	}
	src := source.New("literal", []byte(expr))
	lx := lexer.New(src)
	for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
		if tok.Kind != lexer.Identifier && tok.Kind != lexer.UnrestrictedName {
			continue
		}
		for _, scope := range scopes {
			if sym, ok := scope.LookupLocal(src.Text(tok.Span)); ok && sym != nil {
				return true
			}
		}
	}
	return false
}

// isLiteralAnswerError reports whether err is what an expression of literals
// alone evaluates to, rather than a failure the declarations of a session could
// answer. An index outside a written sequence, a body called with arguments it
// declares no parameters for, or an operand of the wrong kind is the answer
// whatever is declared; an unresolved name or unit is not.
func isLiteralAnswerError(err error) bool {
	for _, answer := range []error{
		runtime.ErrIndexOutOfRange,
		runtime.ErrBodyArity,
		runtime.ErrTypeMismatch,
		runtime.ErrDivisionByZero,
		runtime.ErrMultiplicityViolation,
		runtime.ErrSubsettingViolation,
		runtime.ErrStepLimitExceeded,
		runtime.ErrElementLimitExceeded,
	} {
		if errors.Is(err, answer) {
			return true
		}
	}
	return false
}

// isSymbolReference reports whether expr names a symbol — a single identifier,
// a quoted name or a qualified name like Demo::Vehicle::mass — rather than a
// compound expression. The notation itself decides: a name is what the parser
// reads the whole of expr as.
func isSymbolReference(expr string) bool {
	_, ok := plainName(expr)
	return ok
}

// doFeatures shows what an object holds for each feature of its type.
func (s *Session) doFeatures(name string, listing featureListing) ([]string, bool, error) {
	inst, label, rerr := s.resolveObject(name)
	if rerr != nil {
		out := []string{errPrefix + rerr.Error()}
		// The declaration may be gone with the objects materialized from it, which
		// neither an unresolved reference nor a missing object explains.
		if note := s.lost.lostNote(); note != "" {
			out = append(out, note)
		}
		return out, false, nil
	}

	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, false, fmt.Errorf("runtime init: %w", err)
	}

	if listing.json {
		return s.featuresJSON(ctx, inst, name, listing)
	}

	lines := []string{
		fmt.Sprintf("Instance: %s (ID: %d)", label, inst.ID),
		"Features:",
	}
	w := &featureValueWalk{
		ctx:      ctx,
		onPath:   map[*symbols.Symbol]bool{inst.Type: true},
		listing:  map[int64]bool{inst.ID: true},
		maxDepth: listing.depth,
		budget:   listing.budget,
		hint:     listing.truncationHint(name),
	}
	out := w.lines(inst, "  ", 0)
	// A feature value the listing rendered as an error is one the session could not answer
	// about, which a non-interactive run exits on.
	s.noteMaterializationFailure(w.errs...)
	return append(lines, out...), false, nil
}

const (
	// maxFeatureValueDepth bounds how deep %features expands nested objects.
	maxFeatureValueDepth = 8
	// maxFeatureValueLines bounds the listing as a whole, since nesting multiplies and
	// a feature value is materialized by reading it: breadth costs objects, not just output.
	maxFeatureValueLines = 200
)

// featureValueWalk expands an object graph for %features under four bounds: onPath holds
// the types being expanded above the current one (a part containing its own
// kind materializes a fresh instance per descent, so instance identity cannot
// detect the cycle), listing the objects, maxDepth, and a line budget shared across the listing.
type featureValueWalk struct {
	ctx    *runtime.Context
	onPath map[*symbols.Symbol]bool
	// listing holds the objects being expanded above the current one: one that
	// holds itself (`mRefs = self`) is named on its row, not expanded again.
	listing  map[int64]bool
	maxDepth int
	budget   int
	// hint is the truncation line's advice on how to see the rest; cut records
	// that the line was written, so unwinding the walk does not repeat it.
	hint string
	cut  bool
	// errs are the feature values the listing could not materialize, rendered as errors in
	// its lines and reported as findings about the model by the caller.
	errs []error
}

func (w *featureValueWalk) lines(inst *runtime.Instance, indent string, depth int) []string {
	return w.rows(inst, indent, depth, true)
}

// rows lists an object's values and, when asked, its behaviors; a behavior's
// occurrence is listed without its own, since its row already reports what runs.
func (w *featureValueWalk) rows(inst *runtime.Instance, indent string, depth int, withBehaviors bool) []string {
	// A destroyed object's features hold nothing to list; its lifetime says so once.
	if life, ok := w.ctx.OccurrenceLife(inst.ID); ok && life.Destroyed {
		return w.emit(nil, fmt.Sprintf("%s(%s)", indent, life))
	}
	features := w.ctx.FeaturesOfObject(inst)
	connectors := w.connectors(inst, indent)
	if len(features) == 0 && len(connectors) == 0 && withBehaviors {
		return w.emit(nil, indent+"(no features)")
	}

	// Connector lines already spent their share of the budget, so a truncated
	// listing still shows them rather than dropping what it charged for.
	truncated := func(lines []string, pad string) []string {
		return w.truncate(append(lines, connectors...), indent+pad)
	}

	var lines []string
	var behaviors []runtime.ObjectFeature
	for i, of := range features {
		if w.budget <= 0 {
			return truncated(lines, "")
		}
		feat := of.Feature
		// A collection populated only through subsetting implied by nesting is
		// not a path of its own: its objects are listed under the declared
		// features holding them, and reading it would manufacture them. An
		// unread one shows as an unexpanded collection, as any feature the walk
		// does not descend into does.
		if w.ctx.ImpliedCollection(inst, of.Name) {
			lines = w.emit(lines, w.impliedCollectionLine(inst, of, indent, depth))
			continue
		}
		// A state or action holds no value either; what it has is a run, or none,
		// which is listed under its own heading after the values.
		if isBehaviorFeature(feat) {
			if withBehaviors {
				behaviors = append(behaviors, of)
			}
			continue
		}
		// A constraint or requirement the part carries has no value; what it has
		// is a verdict about this instance, which is the useful thing to show.
		if verdict, ok := featureVerdict(w.ctx, feat, inst); ok {
			lines = w.emit(lines, fmt.Sprintf("%s%s: %s", indent, of.Name, verdict))
			continue
		}
		if held, elided := w.elided(feat, depth); elided {
			lines = w.emit(lines, fmt.Sprintf("%s%s : %s (not expanded: %s)", indent, of.Name, held, w.elisionReason(depth)))
			continue
		}
		fv, err := inst.GetFeatureValue(w.ctx, of.Name)
		if err != nil {
			w.errs = append(w.errs, err)
			lines = w.emit(lines, fmt.Sprintf("%s%s: <error: %v>", indent, of.Name, err))
			continue
		}
		lines = w.emit(lines, fmt.Sprintf("%s%s = %s", indent, of.Name, formatFeatureValue(w.ctx, fv)))
		lines = w.expandNested(lines, fv, indent, depth, len(features)-i-1)
	}
	if w.budget <= 0 && len(behaviors) > 0 {
		return truncated(lines, "")
	}
	return append(append(lines, w.behaviorLines(inst, behaviors, indent, depth)...), connectors...)
}

// impliedCollectionLine is the row of a collection populated only through
// subsetting implied by nesting: its value when read, else unexpanded or empty.
func (w *featureValueWalk) impliedCollectionLine(inst *runtime.Instance, of runtime.ObjectFeature, indent string, depth int) string {
	if fv := inst.FeatureValues[of.Name]; fv != nil && fv.Materialized {
		return fmt.Sprintf("%s%s = %s", indent, of.Name, formatFeatureValue(w.ctx, fv))
	}
	if held, elided := w.elided(of.Feature, depth); elided {
		return fmt.Sprintf("%s%s : %s (not expanded: %s)", indent, of.Name, held, w.elisionReason(depth))
	}
	return fmt.Sprintf("%s%s = []", indent, of.Name)
}

// expandNested lists the objects a feature value holds beneath its row. The
// object's reserved remaining features keep a line each; a nested expansion
// spends only what is left beyond them.
func (w *featureValueWalk) expandNested(lines []string, fv *runtime.FeatureValue, indent string, depth, reserved int) []string {
	for _, held := range heldInstances(w.ctx, fv) {
		nested, memberIndent := held.inst, indent+"  "
		if w.listing[nested.ID] {
			continue
		}
		// A collection's members are listed one after another, so each is headed
		// by the object it is; a single value's row already names its object.
		heading := held.heading()
		if w.budget <= reserved+held.headingLines() {
			return w.truncate(lines, memberIndent)
		}
		w.budget -= reserved
		if heading != "" {
			lines = w.emit(lines, memberIndent+heading)
			memberIndent += "  "
		}
		w.onPath[nested.Type] = true
		w.listing[nested.ID] = true
		lines = append(lines, w.lines(nested, memberIndent, depth+1)...)
		delete(w.listing, nested.ID)
		delete(w.onPath, nested.Type)
		w.budget += reserved
	}
	return lines
}

// isBehaviorFeature reports whether a feature is a state or action usage — a
// named transition among them — a behavior of the object rather than a value it holds.
func isBehaviorFeature(feat *runtime.EffectiveFeature) bool {
	// An abstract one (Part::performedActions) is a collection held, not a run.
	if feat.Symbol == nil || symbols.IsAbstract(feat.Symbol) {
		return false
	}
	return feat.Symbol.Kind == symbols.SymbolStateUsage || feat.Symbol.Kind.IsActionUsage()
}

// behaviorLines lists an object's behaviors under their own heading with what each
// is doing, and the values a running one's occurrence holds beneath its row.
func (w *featureValueWalk) behaviorLines(inst *runtime.Instance, behaviors []runtime.ObjectFeature, indent string, depth int) []string {
	if len(behaviors) == 0 {
		return nil
	}
	heading, rowIndent := indent+"Behaviors:", indent+"  "
	if depth == 0 {
		heading, rowIndent = "Behaviors:", indent
	}
	lines := w.emit(nil, heading)
	for _, of := range behaviors {
		if w.budget <= 0 {
			return w.truncate(lines, rowIndent)
		}
		row := fmt.Sprintf("%s%s: %s", rowIndent, of.Name, behaviorStatus(w.ctx, inst, of.Feature))
		if _, runs := w.ctx.BehaviorNamed(inst, of.Name); !runs {
			lines = w.emit(lines, row)
			continue
		}
		if _, elided := w.elided(of.Feature, depth); elided {
			lines = w.emit(lines, fmt.Sprintf("%s (not expanded: %s)", row, w.elisionReason(depth)))
			continue
		}
		lines = w.emit(lines, row)
		fv, err := inst.GetFeatureValue(w.ctx, of.Name)
		if err != nil {
			w.errs = append(w.errs, err)
			lines = w.emit(lines, fmt.Sprintf("%s  <error: %v>", rowIndent, err))
			continue
		}
		for _, held := range heldInstances(w.ctx, fv) {
			occurrence, occurrenceIndent := held.inst, rowIndent+"  "
			if w.budget <= held.headingLines() {
				return w.truncate(lines, occurrenceIndent)
			}
			if heading := held.heading(); heading != "" {
				lines = w.emit(lines, occurrenceIndent+heading)
				occurrenceIndent += "  "
			}
			w.onPath[occurrence.Type] = true
			lines = append(lines, w.rows(occurrence, occurrenceIndent, depth+1, false)...)
			delete(w.onPath, occurrence.Type)
		}
	}
	return lines
}

// behaviorStatus describes what an object is doing with a behavior its type
// declares. An exhibited machine's active state is rendered as %current renders
// it, so the two agree; a transition is the step between states it declares. A
// behavior a redefinition renamed reports the one execution under both names.
func behaviorStatus(ctx *runtime.Context, inst *runtime.Instance, feat *runtime.EffectiveFeature) string {
	if trans, ok := feat.Symbol.Decl.(*ast.TransitionMember); ok {
		return transitionStatus(trans)
	}
	kind := "state"
	if feat.Symbol.Kind.IsActionUsage() {
		kind = "action"
	}
	behavior, ok := ctx.BehaviorNamed(inst, feat.Name)
	if !ok {
		return kind + ", not running"
	}
	switch {
	case behavior.Err != nil:
		return fmt.Sprintf("%s, failed: %s", behavior.Kind, behavior.Err)
	case behavior.State != nil:
		return fmt.Sprintf("%s, %s", behavior.Kind, machineStatus(behavior.State))
	case behavior.Action != nil:
		return fmt.Sprintf("%s, %s", behavior.Kind, executionStatus(behavior.Action.State()))
	default:
		return kind + ", not running"
	}
}

// transitionStatus renders a transition as the step it declares, `first source
// then target`; a target transition written inside its source state has no
// source of its own to name.
func transitionStatus(trans *ast.TransitionMember) string {
	if trans.Source == nil {
		return "transition, then " + stateNameAsWritten(trans.Target)
	}
	return fmt.Sprintf("transition, %s → %s", stateNameAsWritten(trans.Source), stateNameAsWritten(trans.Target))
}

// stateNameAsWritten renders a transition end as the model spells it: `modes.closed`
// reaches through the exhibited machine, `Modes::closed` into its namespace, and a
// name that is not a basic one keeps its quotes, so the row can be typed back.
func stateNameAsWritten(qn *ast.QualifiedName) string {
	if qn == nil {
		return "<?>"
	}
	var sb strings.Builder
	if qn.Global {
		sb.WriteString("$::")
	}
	for i, p := range qn.Parts {
		switch {
		case i == 0:
		case p.Chained:
			sb.WriteString(".")
		default:
			sb.WriteString("::")
		}
		sb.WriteString(source.NameText(p.Text))
	}
	return sb.String()
}

// machineStatus is where a state machine run stands: not started, completed, or
// the configuration it is in.
func machineStatus(exec *runtime.StateExecutor) string {
	switch exec.State() {
	case runtime.StateReady:
		return "not started"
	case runtime.StateCompleted:
		return "completed"
	case runtime.StateTerminated:
		return "terminated"
	default:
		return "current state " + currentStateName(exec)
	}
}

// executionStatus spells an execution state as a listing reads it.
func executionStatus(state runtime.ExecutionState) string {
	if state == runtime.StateReady {
		return "not started"
	}
	return strings.ToLower(state.String())
}

// connectors lists the connectors the object owns that no feature names: an
// anonymous `connect a.p to b.q` relates the features at its ends whether or not
// it is named, and its ends are the only way to see what it relates.
func (w *featureValueWalk) connectors(inst *runtime.Instance, indent string) []string {
	conns, err := inst.OwnedConnectors(w.ctx)
	if err != nil {
		w.errs = append(w.errs, err)
		return w.emit(nil, fmt.Sprintf("%s(anonymous connector): <error: %v>", indent, err))
	}
	var lines []string
	for _, conn := range conns {
		lines = w.emit(lines, fmt.Sprintf("%s(anonymous %s) = %s", indent, connectorKeyword(conn),
			formatValue(w.ctx, runtime.Value{Kind: runtime.ValInstance, Instance: conn.ID})))
		for _, end := range conn.Ends {
			if w.budget <= 0 {
				return w.truncate(lines, indent+"  ")
			}
			lines = w.emit(lines, fmt.Sprintf("%s  %s = %s", indent, endLabel(end), formatValue(w.ctx, end.Value)))
		}
	}
	return lines
}

// connectorKeyword names the kind of connector an object materializes, for a
// connector that has no name to show.
func connectorKeyword(conn *runtime.Instance) string {
	// `connect a.p to b.q` states its ends after the keyword rather than naming a
	// kind, so it is labelled by the kind it declares.
	if usage, ok := conn.Type.Decl.(*ast.Usage); ok && usage.Keyword != "" && usage.Keyword != "connect" {
		return usage.Keyword
	}
	return "connector"
}

// endLabel names one end of a connector, by position when the model gives the
// end no name of its own.
func endLabel(end runtime.ConnectorEnd) string {
	if end.Name != "" {
		return end.Name
	}
	return "end"
}

func (w *featureValueWalk) emit(lines []string, line string) []string {
	w.budget--
	return append(lines, line)
}

// truncate ends the listing, saying so once and how to see the rest.
func (w *featureValueWalk) truncate(lines []string, indent string) []string {
	if w.cut {
		return lines
	}
	w.cut = true
	return append(lines, indent+"… (listing truncated; "+w.hint+")")
}

// elided reports whether expanding a feature would revisit a type already on
// the path or exceed the depth bound, naming the type it holds. Asked before
// the feature value is read, since reading it materializes the object.
func (w *featureValueWalk) elided(feat *runtime.EffectiveFeature, depth int) (string, bool) {
	held := w.ctx.CompositeTypeOf(feat)
	if held == nil {
		// A variation is materialized from the variant it selects, so the depth
		// bound applies to it too.
		if w.ctx.IsVariationFeature(feat) && depth >= w.maxDepth {
			return feat.Name, true
		}
		return "", false
	}
	if depth >= w.maxDepth || w.onPath[held] {
		return held.Name, true
	}
	return "", false
}

func (w *featureValueWalk) elisionReason(depth int) string {
	if depth >= w.maxDepth {
		return fmt.Sprintf("depth %d", w.maxDepth)
	}
	return "contains its own kind"
}

// heldInstance is an object a feature value holds. position is its 1-based place
// in a collection, the index an object path reaches it by, and 0 for a single value.
type heldInstance struct {
	inst     *runtime.Instance
	position int
}

// heading names a collection's member above its features: its place in the
// collection and the object it is. A single value has none.
func (h heldInstance) heading() string {
	if h.position == 0 {
		return ""
	}
	return fmt.Sprintf("[%d] %s", h.position, formatValue(nil, runtime.Value{Kind: runtime.ValInstance, Instance: h.inst.ID}))
}

// headingLines is the lines the heading takes: a member is not headed unless a
// line of its own is left to list beneath the heading.
func (h heldInstance) headingLines() int {
	if h.position == 0 {
		return 0
	}
	return 1
}

// heldInstances returns the instances a feature value holds, one or a collection.
// An object that holds no value reads as unset and has nothing to expand.
func heldInstances(ctx *runtime.Context, fv *runtime.FeatureValue) []heldInstance {
	values, collection := []runtime.Value{fv.Value}, false
	switch fv.Values.Kind {
	case runtime.ValSequence, runtime.ValSet:
		var err error
		if values, err = objref.CollectionElements(ctx, fv.Values); err != nil {
			return nil
		}
		collection = true
	}

	var out []heldInstance
	for i, val := range values {
		id, ok := val.Object()
		if !ok || ctx.HoldsNoValue(val) {
			continue
		}
		if nested, ok := ctx.Instance(id); ok {
			held := heldInstance{inst: nested}
			if collection {
				held.position = i + 1
			}
			out = append(out, held)
		}
	}
	return out
}

// featureVerdict evaluates a constraint or requirement feature against the
// instance that carries it and renders the outcome for a feature value listing.
// Reports false for a feature that holds a value rather than a verdict, which a
// multi-valued one does: it collects checks rather than being one.
func featureVerdict(ctx *runtime.Context, feat *runtime.EffectiveFeature, inst *runtime.Instance) (string, bool) {
	if feat.Symbol == nil || !feat.Scalar() {
		return "", false
	}
	var (
		kind   string
		passed bool
		err    error
	)
	switch feat.Symbol.Kind {
	case symbols.SymbolConstraintUsage:
		kind = "constraint"
		passed, err = ctx.EvaluateConstraintOn(feat.Symbol, feat.DeclScope(), inst)
	case symbols.SymbolRequirementUsage:
		// An objective's `verify r;` references a requirement, stating none: no verdict of its own.
		if usage, ok := feat.Symbol.Decl.(*ast.Usage); ok && usage.IsVerifiedRequirement() {
			return "", false
		}
		kind = "requirement"
		passed, err = ctx.EvaluateRequirementOn(feat.Symbol, feat.DeclScope(), inst)
	default:
		return "", false
	}
	switch {
	case unevaluable(err):
		return fmt.Sprintf("<%s: not evaluated: %v>", kind, err), true
	case err != nil || !passed:
		return fmt.Sprintf("<%s: violated>", kind), true
	default:
		return fmt.Sprintf("<%s: satisfied>", kind), true
	}
}

// doInstances lists the objects the session holds, named and displaced alike.
func (s *Session) doInstances() ([]string, bool, error) {
	if s.heldObjects() == 0 {
		if note := s.lost.goneNote(); note != "" {
			return []string{note}, false, nil
		}
		return []string{"(no instances created)"}, false, nil
	}

	names := make([]string, 0, len(s.instances))
	for name := range s.instances {
		names = append(names, name)
	}
	slices.Sort(names)
	lines := []string{"Instances:"}
	for _, name := range names {
		lines = append(lines, fmt.Sprintf("  %s (ID: %d%s)", s.declaredName(name), s.instances[name].ID, s.lifeNote(s.instances[name])))
	}
	// An object a later %instantiate unnamed is still held, and is listed as
	// the id that reaches it.
	for _, u := range s.unnamed {
		if s.rtCtx == nil {
			break
		}
		if held, ok := s.rtCtx.Instance(u.obj.ID); !ok || held != u.obj {
			continue
		}
		lines = append(lines, fmt.Sprintf("  #%d (ID: %d, displaced from %s%s)", u.obj.ID, u.obj.ID, s.declaredName(u.fqn), s.lifeNote(u.obj)))
	}
	// Some of what the session materialized may be gone even though the rest
	// survived, which the list would otherwise not say.
	if note := s.lost.partlyGoneNote(); note != "" {
		lines = append(lines, note)
	}
	return lines, false, nil
}

// lifeNote is the note an instance listing adds to an object whose lifetime ended:
// emptied by `destroy`, or ended by a `terminate` with its values kept.
func (s *Session) lifeNote(inst *runtime.Instance) string {
	if s.rtCtx == nil {
		return ""
	}
	life, ok := s.rtCtx.OccurrenceLife(inst.ID)
	switch {
	case !ok || life.Ended == 0:
		return ""
	case life.Destroyed:
		return ", destroyed"
	}
	return ", ended"
}

// formatFeatureValue renders what a feature value reads as: what it holds, the empty
// sequence when an optional feature holds nothing, and unset for a required one.
func formatFeatureValue(ctx *runtime.Context, fv *runtime.FeatureValue) string {
	val, err := fv.ReadValue(fv.Feature.Name)
	if err != nil {
		return runtime.UnsetText
	}
	return markOrderDependent(formatValue(ctx, val), ctx.OrderDependent(fv.Feature.Name))
}

// formatValue renders a value as every surface spells it. ctx may be nil, which
// only costs the unset reading of an object that holds no value.
func formatValue(ctx *runtime.Context, val runtime.Value) string {
	if ctx != nil && ctx.HoldsNoValue(val) {
		return runtime.UnsetText
	}
	if val.Kind == runtime.ValInstance {
		return fmt.Sprintf("Instance(ID: %d)", val.Instance)
	}
	switch val.Kind {
	case runtime.ValSequence:
		if val.Sequence() == nil {
			return "[]"
		}
		elements, err := ctx.HeldElements(val)
		if err != nil {
			return fmt.Sprintf("[%d values: %v]", runtime.ElementCount(val), err)
		}
		parts := make([]string, len(elements))
		for i, element := range elements {
			parts[i] = formatValue(ctx, element)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case runtime.ValSet:
		if val.Set() == nil {
			return "Set{}"
		}
		parts := make([]string, len(val.Set().Elements()))
		for i, element := range val.Set().Elements() {
			parts[i] = formatValue(ctx, element)
		}
		return "Set{" + strings.Join(parts, ", ") + "}"
	case runtime.ValArray:
		return val.Array().Format(func(element runtime.Value) string { return formatValue(ctx, element) })
	}
	return runtime.FormatValue(ctx.Reported(val))
}

// doCalc invokes a calculation with the arguments the command line states.
// argText is the raw argument list: a sequence of expressions, which the
// notation separates with commas and this prompt also accepts separated by
// whitespace alone. Named arguments (`v0 = ...`) are not supported here — the
// notation writes them inside an invocation's parentheses, which is a different
// production than an argument list at a prompt.
//
// A calc usage named without arguments binds its inputs from its own members,
// so it is evaluated as a usage and every output feature it computes is listed
// from that one run (SysML 7.17).
func (s *Session) doCalc(calcName, argText string) ([]string, bool, error) {
	return s.calcVerdict(calcName, argText).Lines, false, nil
}

// calcVerdict carries out %calc: what the calculation computed with its standing,
// or, for one that could not be run, what stopped it, as the prompt reports any
// command it could not carry out.
func (s *Session) calcVerdict(calcName, argText string) Verdict {
	lines, values, plan, err := s.evalCalc(calcName, argText)
	if err != nil {
		return standing(unresolvedVerdict(calcName, err.Error()), plan)
	}
	return standing(Verdict{Subject: calcName, Status: VerdictHolds, Lines: lines, Values: values}, plan)
}

// evalCalc evaluates a calc at the prompt, reporting what stopped an evaluation
// as an error rather than as a line of output, so a caller outside the prompt —
// the command line — can tell an evaluated calculation from one that could not be run.
func (s *Session) evalCalc(calcName, argText string) ([]string, []NamedValue, *analysis.Plan, error) {
	sym, err := s.calcSymbol(calcName)
	var notices []string
	if err != nil {
		// The calc may be declared by a workspace file not yet loaded.
		var loaded bool
		if notices, loaded = s.loadWorkspaceForText(calcName); !loaded {
			return nil, nil, nil, withNotices(err, notices)
		}
		if sym, err = s.calcSymbol(calcName); err != nil {
			return nil, nil, nil, withNotices(err, notices)
		}
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, nil, nil, withNotices(err, notices)
	}
	lines, outputs, plan, err := s.evalCalcIn(s.dispatched(), ctx, sym, calcName, argText)
	if err != nil {
		return nil, nil, plan, withNotices(err, notices)
	}
	lines = append(notices, lines...)
	values := make([]NamedValue, 0, len(outputs))
	for _, out := range outputs {
		values = append(values, NamedValue{Name: out.Name, Value: formatValue(ctx, out.Value)})
	}
	return lines, values, plan, nil
}

// calcSymbol resolves the calc %calc names. It is resolved before the runtime is
// built, so a misspelling is reported as one whatever the session holds.
func (s *Session) calcSymbol(calcName string) (*symbols.Symbol, error) {
	if !s.hasDeclarations() {
		return nil, errors.New("no declarations loaded")
	}
	sym, _, lerr := s.lookupSymbolOfKinds(calcName, symbols.SymbolCalcDef, symbols.SymbolCalcUsage)
	if lerr != nil {
		return nil, lerr
	}
	return sym, nil
}

// evalCalcIn evaluates a calc in ctx as x makes runs: a calc usage's outputs from
// its own member values when it is called without arguments, else the value it
// returns for them. The plan is how the engines answered, nil for a direct run.
func (s *Session) evalCalcIn(x execution, ctx *runtime.Context, sym *symbols.Symbol, calcName, argText string) ([]string, []runtime.CalcOutputValue, *analysis.Plan, error) {
	if strings.TrimSpace(argText) == "" {
		if lines, outputs, plan, handled, err := s.calcUsageOutputs(x, ctx, sym, calcName); handled {
			return lines, outputs, plan, err
		}
	}

	exprs, err := s.argExprs(argText)
	if err != nil {
		return nil, nil, nil, err
	}

	// Arguments are evaluated where the prompt evaluates any expression, so a
	// quantity argument names the units the session's imports bring in.
	scope := s.promptScope()
	argValues, _, err := evalArgumentList(ctx, scope, exprs, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	argTexts := make([]string, len(exprs))
	for i, arg := range exprs {
		argTexts[i] = arg.text
	}

	result, plan, err := evaluate(x, calcName, ctx, func(ctx *runtime.Context) (runtime.Value, error) {
		return ctx.InvokeCalc(sym, argValues, scope)
	}, func(result runtime.Value, err error) analysis.Answer {
		return analysis.ValuesAnswer([]analysis.Evaluation{{Name: calcResultName, Value: result}}, err)
	})
	if err != nil {
		// A name of another kind is a wrong argument, so it is reported as
		// itself rather than as a calculation that failed.
		if errors.Is(err, runtime.ErrNotACalc) {
			return nil, nil, plan, err
		}
		return nil, nil, plan, fmt.Errorf("calc invocation failed: %w", err)
	}

	return []string{
		fmt.Sprintf("✓ %s(%s)", calcName, strings.Join(argTexts, ", ")),
		fmt.Sprintf("  = %s", formatValue(ctx, result)),
	}, []runtime.CalcOutputValue{{Name: calcResultName, Value: result}}, plan, nil
}

// calcUsageOutputs lists the outputs of a calc usage evaluated from its own
// member values. It reports handled=false when the name is not a calc usage, or
// is one that computes no output features, so those keep being invoked as
// calculations with an empty argument list.
func (s *Session) calcUsageOutputs(x execution, ctx *runtime.Context, sym *symbols.Symbol, calcName string) ([]string, []runtime.CalcOutputValue, *analysis.Plan, bool, error) {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Kind != ast.UsageCalc {
		return nil, nil, nil, false, nil
	}
	outputs, plan, err := evaluate(x, calcName, ctx, func(ctx *runtime.Context) ([]runtime.CalcOutputValue, error) {
		return ctx.CalcUsageOutputs(sym, sym.OwnerScope, nil)
	}, func(outputs []runtime.CalcOutputValue, err error) analysis.Answer {
		return analysis.ValuesAnswer(analysis.OutputValues(outputs), err)
	})
	if err != nil {
		return nil, nil, plan, true, fmt.Errorf("calc usage evaluation failed: %w", err)
	}
	if len(outputs) == 0 {
		return nil, nil, nil, false, nil
	}
	lines := make([]string, 0, len(outputs)+1)
	lines = append(lines, fmt.Sprintf("✓ %s", calcName))
	for _, out := range outputs {
		lines = append(lines, fmt.Sprintf("  %s = %s", out.Name, formatValue(ctx, out.Value)))
	}
	return lines, outputs, plan, true, nil
}

// splitCalcArgs splits `%calc`'s tail into the calc's name and its argument
// list, accepting the invocation form `Fall(a, b)` as well as a bare name
// followed by arguments.
func splitCalcArgs(tail string) (name, argText string) {
	cut := indexOutsideName(tail, " \t(")
	if cut < 0 {
		return tail, ""
	}
	name, rest := tail[:cut], strings.TrimSpace(tail[cut:])
	if closesAtEnd(rest) {
		return name, rest[1 : len(rest)-1]
	}
	return name, rest
}

// indexOutsideName is the first index in text of one of chars that is not
// inside a quoted name, so a name's own space does not end it.
func indexOutsideName(text, chars string) int {
	inName, escaped := false, false
	for i, r := range text {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case r == '\'':
			inName = !inName
		case !inName && strings.ContainsRune(chars, r):
			return i
		}
	}
	return -1
}

// closesAtEnd reports whether text is one parenthesized group: its opening
// parenthesis is closed by its last character, as an invocation's argument list
// is and a sequence of parenthesized arguments is not.
func closesAtEnd(text string) bool {
	if !strings.HasPrefix(text, "(") || !strings.HasSuffix(text, ")") {
		return false
	}
	depth := 0
	for i, r := range text {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i == len(text)-1
			}
		}
	}
	return false
}

// argExpr is one parsed argument: its expression, the text it was written as
// and its position in the written argument list.
type argExpr struct {
	expr ast.Node
	text string
	at   int
}

// parseExprList parses an argument list as expressions, so an argument that
// contains spaces — a quantity, a parenthesized subexpression, a nested
// invocation — survives as the one expression it is.
func parseExprList(text string) ([]argExpr, error) {
	var out []argExpr
	for i, arg := range splitArgs(text) {
		if isNamedArgument(arg) {
			return nil, fmt.Errorf("named arguments are not supported here; pass arguments positionally")
		}
		expr, err := parseWholeExpr(arg)
		if err != nil {
			return nil, err
		}
		out = append(out, argExpr{expr: expr, text: arg, at: i})
	}
	return out, nil
}

// splitArgs cuts an argument list into one text per argument. A comma separates
// arguments, and so does whitespace — except where the fragment after it
// continues the expression before it, as a quantity's unit does.
func splitArgs(text string) []string {
	var args []string
	for _, group := range splitTopLevel(text) {
		var buf string
		for _, frag := range group {
			switch {
			case buf == "":
				buf = frag
			case continuesExpr(buf, frag):
				buf += " " + frag
			default:
				args = append(args, buf)
				buf = frag
			}
		}
		if buf != "" {
			args = append(args, buf)
		}
	}
	return args
}

// continuesExpr reports whether frag continues the expression buf holds rather
// than starting the next argument: a unit or index bracket does, as does a
// fragment that is no expression on its own or that follows an unfinished one
// (`5 - 3` is one argument, `5 -3` is two). A named argument always starts one.
func continuesExpr(buf, frag string) bool {
	if strings.HasPrefix(frag, "[") || strings.HasPrefix(frag, "#") {
		return true
	}
	if isNamedArgument(frag) {
		return false
	}
	if _, err := parseWholeExpr(frag); err != nil {
		return true
	}
	_, err := parseWholeExpr(buf)
	return err != nil
}

// splitTopLevel splits text at commas outside any bracket or string, each group
// as the whitespace-separated fragments it is written in.
func splitTopLevel(text string) [][]string {
	var groups [][]string
	var frags []string
	var frag strings.Builder
	depth, q := 0, quoteTracker{}

	flushFrag := func() {
		if frag.Len() > 0 {
			frags = append(frags, frag.String())
			frag.Reset()
		}
	}
	for _, r := range text {
		switch {
		case q.inside(r):
			// A string or quoted name is one fragment, space and comma included.
		case r == '(' || r == '[':
			depth++
		case r == ')' || r == ']':
			depth--
		case depth == 0 && r == ',':
			flushFrag()
			groups = append(groups, frags)
			frags = nil
			continue
		case depth == 0 && (r == ' ' || r == '\t'):
			flushFrag()
			continue
		}
		frag.WriteRune(r)
	}
	flushFrag()
	return append(groups, frags)
}

// isNamedArgument reports whether text binds a name (`v0 = 1.0`), which is a
// production of an invocation rather than of an argument list at the prompt. The
// binding is the argument's own: an `=` nested in a call, in a bracket or in a
// string belongs to that expression.
func isNamedArgument(text string) bool {
	depth, q := 0, quoteTracker{}
	for i, r := range text {
		switch {
		case q.inside(r):
		case r == '(' || r == '[':
			depth++
		case r == ')' || r == ']':
			depth--
		case depth == 0 && r == '=' && i > 0 && i+1 < len(text):
			if text[i+1] == '=' || strings.ContainsRune("=<>!+-*/", rune(text[i-1])) {
				continue
			}
			return isIdentifier(strings.TrimSpace(text[:i]))
		}
	}
	return false
}

// isIdentifier reports whether text is one bare name, the only thing a named
// argument's left side can be.
func isIdentifier(text string) bool {
	if text == "" {
		return false
	}
	for i, r := range text {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

// parseWholeExpr parses text as one complete expression, reporting text the
// expression parser does not consume in full.
func parseWholeExpr(text string) (ast.Node, error) {
	p := parser.New(source.New("arg", []byte(text)))
	expr := p.ParseExpression()
	if expr == nil {
		return nil, fmt.Errorf("failed to parse argument %q", text)
	}
	if _, bad := expr.(*ast.ErrorNode); bad || len(p.Diagnostics) > 0 || p.Offset() != len(text) {
		return nil, fmt.Errorf("failed to parse argument %q", text)
	}
	return expr, nil
}

// doConstraint evaluates a constraint definition.
const (
	constraintUsage  = "usage: %constraint <name>[(<args>)] [<object>]"
	requirementUsage = "usage: %requirement <name>[(<args>)] [<object>]"
)

func (s *Session) doConstraint(name string) ([]string, bool, error) {
	return s.withTrace(s.checkConstraint(name)).Lines, false, nil
}

// promptScope is the namespace a prompt expression is evaluated in: the last
// namespace the session declared, whose imports are then visible to it exactly
// as they are to a member written there (KerML 8.2.3.5.3). A session that
// declared no namespace evaluates at the document root. Every session document
// is read, in buffer order, so a namespace a loaded file declares counts.
func (s *Session) promptScope() *symbols.Scope {
	docs := s.sessionDocs()
	if len(docs) == 0 {
		return nil
	}
	var members []Member
	for _, m := range s.sessionMembers() {
		if m.scope != nil {
			members = append(members, m)
		}
	}
	for i := len(members) - 1; i >= 0; i-- {
		member := members[i].Summary
		if member.Kind != "package" && member.Kind != "namespace" {
			continue
		}
		name := member.Name
		if name == "" {
			name = member.ShortName
		}
		if sym, ok := members[i].scope.LookupLocal(name); ok && sym != nil && sym.Scope != nil {
			return sym.Scope
		}
	}
	// No namespace to work in: the root holding the last declaration, so a
	// top-level member of the last loaded file is still in reach.
	if len(members) > 0 {
		return members[len(members)-1].scope
	}
	return docs[0].Scope
}

// declaringScope returns the scope an element's conditions were written in,
// which is what their names — a member of the enclosing package, a measurement
// unit an import brought in — resolve against. The document root reaches only
// what the root itself declares, so it is a fallback for a symbol carrying no
// declaring scope rather than the scope to evaluate in.
func declaringScope(sym *symbols.Symbol, root *symbols.Scope) *symbols.Scope {
	if sym != nil && sym.OwnerScope != nil {
		return sym.OwnerScope
	}
	return root
}

// verdictDetail explains a failed verdict: a condition that evaluated to false
// is the model's answer, not a malfunction, so it is not an error line. what
// names the kind of condition, e.g. "Assertion" or "Required condition".
func verdictDetail(what string, err error) string {
	var violation *runtime.ViolationError
	if errors.As(err, &violation) {
		return fmt.Sprintf("%s evaluated to false: %s", what, violation.Condition)
	}
	return what + " evaluated to false"
}

// onInstance renders the " (on <owner> ID: n)" suffix that marks a result as
// being about one object rather than about declared defaults. The owner is
// spelled as the notation writes it, so it can be typed back.
func onInstance(inst *runtime.Instance, owner string) string {
	if inst == nil {
		return ""
	}
	return fmt.Sprintf(" (on %s ID: %d)", owner, inst.ID)
}

// objectMention names an object by id and, unless the id is all the label
// says, the name or path it was reached by.
func objectMention(inst *runtime.Instance, label string) string {
	if objref.IsID(label) {
		return fmt.Sprintf("object #%d", inst.ID)
	}
	return fmt.Sprintf("object #%d of %q", inst.ID, label)
}

// doRequirement evaluates a requirement definition.
func (s *Session) doRequirement(name string) ([]string, bool, error) {
	return s.withTrace(s.checkRequirement(name)).Lines, false, nil
}

// doSatisfy evaluates satisfaction assertions: every one the model states, or,
// given a name, the ones the named element states.
func (s *Session) doSatisfy(args []string) ([]string, bool, error) {
	var name string
	if len(args) > 0 {
		name = args[0]
	}
	var out []string
	for _, v := range s.satisfyVerdicts(name) {
		out = append(out, v.Lines...)
	}
	return out, false, nil
}

func (s *Session) doEvalAll(args []string) ([]string, bool, error) {
	var name string
	if len(args) > 0 {
		name = args[0]
	}
	var out []string
	for _, v := range s.modelValues(name) {
		out = append(out, v.Lines...)
	}
	return out, false, nil
}

func (s *Session) doValidate(ref string) ([]string, bool, error) {
	var out []string
	for _, v := range s.validateObject(ref) {
		out = append(out, v.Lines...)
	}
	return out, false, nil
}

// satisfyVerdictsOf renders the verdicts of one satisfaction assertion: one,
// about an object of its subject, or, for an assertion a type states with no
// `by`, one per object of that type the session holds — what %validate decides
// for each of them. A definition's assertion with no such object is about
// nothing yet, which is said rather than evaluated against no subject.
func (s *Session) satisfyVerdictsOf(ctx *runtime.Context, a *runtime.SatisfyAssertion) []Verdict {
	typ := a.StatingType()
	if typ == nil {
		return []Verdict{s.satisfyVerdict(ctx, a)}
	}
	subjects := ctx.SatisfactionSubjects(a, s.heldRoots())
	if len(subjects) == 0 {
		if _, isUsage := typ.Decl.(*ast.Usage); isUsage {
			// The usage names the object it is about, so one is made as for `by`.
			return []Verdict{s.satisfyVerdict(ctx, a)}
		}
		return []Verdict{s.withVerifications(s.satisfyNeedsObject(a, typ), ctx, a.AssertedRequirement(), nil)}
	}
	out := make([]Verdict, 0, len(subjects))
	for _, subject := range subjects {
		out = append(out, s.satisfyVerdictOn(ctx, a, subject.Object, s.subjectLabel(subject)))
	}
	return out
}

// subjectLabel names an object a type's assertion is about as the prompt names
// any object a check resolved to: a nested one by the root it was reached from
// and the features walked to it, when the root has a name here.
func (s *Session) subjectLabel(subject runtime.SatisfactionSubject) string {
	if subject.Root != nil && subject.Root != subject.Object {
		if root := s.instanceName(subject.Root); root != "" {
			return objectPath(root, subject.Path)
		}
	}
	return s.objectLabel(subject.Object)
}

// heldRoots are the objects the session created and still names — by their
// declaration or, displaced from it, by id — in identity order: what a sweep over
// "the objects of the session" is about, not the objects runs made along the way.
func (s *Session) heldRoots() []*runtime.Instance {
	seen := map[int64]bool{}
	var out []*runtime.Instance
	keep := func(inst *runtime.Instance) {
		if inst != nil && !seen[inst.ID] {
			seen[inst.ID] = true
			out = append(out, inst)
		}
	}
	for _, inst := range s.instances {
		keep(inst)
	}
	for _, u := range s.unnamed {
		keep(u.obj)
	}
	slices.SortFunc(out, func(a, b *runtime.Instance) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// satisfyNeedsObject reports an assertion a definition states with no `by` while
// the session holds no object of that definition: it decided nothing yet.
func (s *Session) satisfyNeedsObject(a *runtime.SatisfyAssertion, typ *symbols.Symbol) Verdict {
	name := s.objectLabelOf(typ)
	return Verdict{Subject: a.Text(), Status: VerdictUnresolved, Lines: []string{
		fmt.Sprintf("? %s needs an object of %s: none is instantiated", a.Text(), name),
	}}
}

// objectLabel is the label an object is reported under: the name the session
// holds it by, else the type it was created as, else its id alone.
func (s *Session) objectLabel(inst *runtime.Instance) string {
	if name := s.instanceName(inst); name != "" {
		return name
	}
	if inst.Type != nil {
		if label := s.objectLabelOf(inst.Type); label != "" {
			return label
		}
	}
	return fmt.Sprintf("#%d", inst.ID)
}

// objectLabelOf spells a declaration as the prompt names it: by qualified name
// where it has one, else by its own name.
func (s *Session) objectLabelOf(sym *symbols.Symbol) string {
	if idx := s.symbolIndex(); idx != nil {
		if idx.GetFQN(sym) != "" {
			return declarationNotation(sym)
		}
	}
	return notationName(sym.Name)
}

// satisfyVerdict renders the verdict of one satisfaction assertion, evaluated
// against an object of its subject: the one the session already created for that
// subject, so a `%instantiate` before it is what the verdict is about.
func (s *Session) satisfyVerdict(ctx *runtime.Context, a *runtime.SatisfyAssertion) Verdict {
	subject, owner := s.subjectInstance(a)
	if subject == nil && (a.Subject != nil || a.StatingType() != nil) {
		// No object of the subject exists yet, so the verdict is about a fresh one, named
		// here; a `by` denoting data values names none, and the check binds them itself.
		if inst, serr := ctx.SatisfySubject(a); serr == nil && inst != nil {
			subject, owner = inst, s.keepSubject(a, inst)
		}
	}
	return s.satisfyVerdictOn(ctx, a, subject, owner)
}

// satisfyVerdictOn is satisfyVerdict about a given object, reported under owner.
func (s *Session) satisfyVerdictOn(ctx *runtime.Context, a *runtime.SatisfyAssertion, subject *runtime.Instance, owner string) Verdict {
	result, plan, err := s.check(a.Text(), ctx, func(ctx *runtime.Context) (runtime.CheckResult, error) {
		return ctx.CheckSatisfactionOn(a, subject)
	})
	subject, owner = s.reportedSubject(result, subject, owner)
	// A `satisfy requirement r by p` declares its requirement rather than
	// referencing one, so the assertion names it.
	req := a.AssertedRequirement()
	verdict := satisfactionVerdict(a, result, err, subject, owner)
	verdict.Lines = append(verdict.Lines, startFailureLines(ctx, subject, "  ")...)
	verdict = s.withVerifications(verdict, ctx, req, subject)
	return standing(verdict, plan)
}

// satisfactionVerdict reports what checking a satisfaction assertion decided.
func satisfactionVerdict(a *runtime.SatisfyAssertion, result runtime.CheckResult, err error, subject *runtime.Instance, owner string) Verdict {
	if unevaluable(err) {
		return unevaluableVerdict(a.Text(), a.Text(), err, subject, owner)
	}
	if err != nil || !result.Holds {
		return Verdict{Subject: a.Text(), Status: VerdictFails, Lines: []string{
			fmt.Sprintf("✗ %s fails%s", a.Text(), onInstance(subject, owner)),
			"  " + verdictDetail("Required condition", err),
		}}
	}
	return Verdict{Subject: a.Text(), Status: VerdictHolds, Lines: []string{
		fmt.Sprintf("✓ %s holds%s", a.Text(), onInstance(subject, owner)),
	}}
}

// subjectInstance returns the object the session has already created for an
// assertion's subject, with the label it is reported under, or nil for none. A
// chained subject is the object reached from the one created for the feature
// the chain starts from.
func (s *Session) subjectInstance(a *runtime.SatisfyAssertion) (*runtime.Instance, string) {
	name := s.subjectName(a)
	if a.SubjectChainID != 0 {
		if inst, label := s.objectNamed(name); inst != nil {
			return inst, label
		}
		return nil, ""
	}
	if inst, ok := s.instances[name]; ok {
		return inst, s.declaredName(name)
	}
	return nil, ""
}

// keepSubject holds the object created for an assertion's subject like
// %instantiate would, so a repeated %satisfy is about the same object rather
// than another copy of it, and returns the label it is reported under. For a
// chained subject the object held is the one the chain starts from, which owns
// the rest.
func (s *Session) keepSubject(a *runtime.SatisfyAssertion, inst *runtime.Instance) string {
	name := s.subjectName(a)
	if a.SubjectChainID == 0 {
		s.instances[name] = inst
		return s.declaredName(name)
	}
	root := inst
	for {
		owner, _ := root.Owner()
		if owner == nil {
			break
		}
		root = owner
	}
	if rootName := s.rootName(a); rootName != "" && s.instanceName(root) == "" {
		s.instances[rootName] = root
	}
	if held, label := s.objectNamed(name); held == inst {
		return label
	}
	return s.declaredName(name)
}

// subjectName is the name an assertion's subject is known by: its
// fully-qualified name, or the reference as written when it resolves to nothing.
// A chained subject is known by the name of the feature the chain starts from
// and the features walked from it, as objectAt reaches it. An assertion a type
// states with no `by` is about objects of that type, known by its name.
func (s *Session) subjectName(a *runtime.SatisfyAssertion) string {
	if typ := a.StatingType(); typ != nil {
		if idx := s.symbolIndex(); idx != nil {
			if fqn := idx.GetFQN(typ); fqn != "" {
				return heldName(typ, fqn)
			}
		}
		return typ.Name
	}
	if a.SubjectChainID != 0 {
		if root := s.rootName(a); root != "" {
			held := []string{root}
			for _, name := range a.SubjectPath {
				if strings.Contains(name, "::") {
					name = naming.Segment(name)
				}
				held = append(held, name)
			}
			return strings.Join(held, "::")
		}
		return a.SubjectRef
	}
	if idx := s.symbolIndex(); idx != nil && a.Subject != nil {
		if fqn := idx.GetFQN(a.Subject); fqn != "" {
			return heldName(a.Subject, fqn)
		}
	}
	return a.SubjectRef
}

// rootName is the fully-qualified name of the feature a chained subject starts
// from, "" when it resolves to nothing.
func (s *Session) rootName(a *runtime.SatisfyAssertion) string {
	if idx := s.symbolIndex(); idx != nil && a.SubjectRoot != nil {
		return heldName(a.SubjectRoot, idx.GetFQN(a.SubjectRoot))
	}
	return ""
}

// performingObject resolves the object a debugging session's behavior is
// performed by: its connections route what the behavior sends. No argument
// performs the behavior outside any object.
// It also returns the name that object is held under — its id when no name
// reaches it — so a submission that drops it can end the session.
func (s *Session) performingObject(args []string) (*runtime.Instance, string, error) {
	if len(args) == 0 {
		return nil, "", nil
	}
	return s.resolveObject(args[0])
}

// --- Action Debugging Commands ---

// attachPerformedAction binds the debugging session to the performance an object already
// runs of the action, so %step, %continue and %advance drive it and %features shows what it wrote.
func (s *Session) attachPerformedAction(
	ctx *runtime.Context,
	name, fqn, selfFQN string,
	inst *runtime.Instance,
	behavior *runtime.ObjectBehavior,
) ([]string, error) {
	exec, err := ctx.PerformedExecutor(behavior)
	if err != nil {
		return nil, err
	}
	exec.SetTrace(s.trace)

	s.actionExec.release()
	s.actionExec = &actionSession{
		name:     name,
		fqn:      fqn,
		selfFQN:  selfFQN,
		symbol:   behavior.Symbol,
		executor: exec,
		attached: true,
		rtCtx:    ctx,
	}
	s.endedAction = nil

	performed := behavior.Name
	if performed == "" {
		performed = name
	}
	return []string{
		fmt.Sprintf("✓ Debugging action %q performed by %s", performed, objectMention(inst, selfFQN)),
		fmt.Sprintf("note: %s already performs %q, so this session attaches to that running performance rather than starting a second one (as `%%action %s` would)",
			objectMention(inst, selfFQN), name, name),
		fmt.Sprintf("  State: %s", exec.State()),
		fmt.Sprintf("  Tokens: %d", len(exec.Tokens())),
	}, nil
}

// AmbiguousActionError reports a definition an object performs as the body of
// several actions, so that naming it attaches to none of them.
type AmbiguousActionError struct {
	Object string // the object, as objectMention prints it
	Action string // the definition asked for, as typed
	// Usages are the performed usages running it, in declaration order, as the
	// prompt prints names; "" for one without a name.
	Usages []string
}

func (e *AmbiguousActionError) Error() string {
	names := make([]string, len(e.Usages))
	for i, u := range e.Usages {
		names[i] = u
		if u == "" {
			names[i] = "an unnamed one"
		}
	}
	return fmt.Sprintf("%s performs %q as %d actions, so naming the definition attaches to none of them: name the performed usage instead — %s",
		e.Object, e.Action, len(e.Usages), strings.Join(names, " or "))
}

// ambiguousAction reports a definition inst performs as the body of several
// actions, naming the usages that would address one.
func ambiguousAction(action string, inst *runtime.Instance, label string, performed []*runtime.ObjectBehavior) error {
	e := &AmbiguousActionError{Object: objectMention(inst, label), Action: action}
	for _, b := range performed {
		usage := ""
		if member := b.Member(); member != nil && member.Named() {
			usage = declarationNotation(member)
		}
		e.Usages = append(e.Usages, usage)
	}
	return e
}

// doAction starts an action executor debugging session.
func (s *Session) doAction(name string, performer []string) ([]string, bool, error) {
	if s.checking() {
		return s.checkAction(name, performer).Lines, false, nil
	}
	lines, err := s.startAction(name, performer)
	if err != nil {
		if errors.Is(err, errRuntimeInit) {
			return nil, false, err
		}
		return []string{errPrefix + err.Error()}, false, nil
	}
	lines = append(lines, "", "Use %step to advance, %tokens to inspect, %continue to run to completion")
	return lines, false, nil
}

// startAction creates the action executor a debugging session runs, reporting
// what prevented it as an error so a caller outside the prompt can act on it.
func (s *Session) startAction(name string, performer []string) ([]string, error) {
	return s.startActionWithInputs(name, performer, invokeArguments{})
}

// startActionWithInputs is startAction with the action's input parameters bound
// from arguments written positionally, in parameter order, or as
// `<parameter>=<expression>`, each evaluated where the prompt evaluates.
func (s *Session) startActionWithInputs(name string, performer []string, inputs invokeArguments) ([]string, error) {
	if err := s.refuseExplore(); err != nil {
		return nil, err
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRuntimeInit, err)
	}

	sym, fqn, lerr := s.lookupSymbolOfKinds(name, actionKinds...)
	if lerr != nil {
		return nil, lerr
	}

	if !sym.Kind.IsAction() {
		return nil, fmt.Errorf("%q is not an action", name)
	}

	self, selfFQN, perr := s.performingObject(performer)
	if perr != nil {
		return nil, perr
	}

	bound, err := s.actionInputs(ctx, sym, inputs)
	if err != nil {
		return nil, err
	}

	// The performance the object runs of the action is the one meant: a second
	// would write the same feature values over again beside it.
	if self != nil {
		switch performed := self.PerformedActionsOf(sym); len(performed) {
		case 0:
		case 1:
			if err := ctx.CheckPerformedInputs(sym, performed[0], bound); err != nil {
				return nil, err
			}
			return s.attachPerformedAction(ctx, name, qualifiedOr(fqn, name), selfFQN, self, performed[0])
		default:
			return nil, ambiguousAction(name, self, selfFQN, performed)
		}
	}

	exec, err := ctx.CreateActionExecutorWithInputs(sym, self, bound)
	if err != nil {
		return nil, fmt.Errorf("failed to create executor: %w", err)
	}
	exec.SetTrace(s.trace)

	// Store session, letting go of the one it replaces
	s.actionExec.release()
	s.actionExec = &actionSession{
		name:     name,
		fqn:      qualifiedOr(fqn, name),
		selfFQN:  selfFQN,
		symbol:   sym,
		executor: exec,
		rtCtx:    ctx,
	}
	s.endedAction = nil

	// Display initial state
	tokens := exec.Tokens()
	return []string{
		fmt.Sprintf("✓ Started action executor for %q", name),
		fmt.Sprintf("  State: %s", exec.State()),
		fmt.Sprintf("  Tokens: %d", len(tokens)),
	}, nil
}

// doStep advances the action executor one step, or the state machine one event
// when the session debugs a machine instead.
// actionInputs evaluates an action's arguments at the prompt, as one argument list in
// one run, and binds them to its input parameters as the runtime binds an invocation's.
func (s *Session) actionInputs(ctx *runtime.Context, sym *symbols.Symbol, args invokeArguments) (map[string]runtime.Value, error) {
	if len(args.positional) == 0 && len(args.named) == 0 {
		return nil, nil
	}
	positional, bound, err := evalArgumentList(ctx, s.promptScope(), args.positional, args.named)
	if err != nil {
		return nil, err
	}
	named := make([]runtime.NamedInput, 0, len(args.named))
	for _, arg := range args.named {
		named = append(named, runtime.NamedInput{Name: arg.param, Value: bound[arg.param]})
	}
	return ctx.ActionInputs(s.promptScope(), sym, positional, named)
}

// debuggedAction is the action %step and %continue act on: the one debugged,
// or nil once it has ended while a machine still runs, which a step then moves.
func (s *Session) debuggedAction() *actionSession {
	a := s.actionExec
	if a != nil && s.stateExec != nil && a.executor.State().Ended() && !s.stateExec.executor.State().Ended() {
		return nil
	}
	return a
}

func (s *Session) doStep() ([]string, bool, error) {
	a := s.debuggedAction()
	if a == nil {
		if s.stateExec != nil {
			return s.stepState()
		}
		return []string{s.noActionSessionMsg()}, false, nil
	}

	exec := a.executor

	if exec.State().Ended() && exec.Failure() == nil {
		return []string{"✓ Action already " + strings.ToLower(exec.State().String())}, false, nil
	}

	// Step
	noted := exec.NoteCount()
	err := exec.StepToBreakpoint()
	if errors.Is(err, runtime.ErrNothingDue) {
		out := []string{"Nothing to step: the action waits on the clock, which %step does not move"}
		out = append(out, actionWaitLines(exec, s.actionExec.rtCtx)...)
		return append(out, s.noteSummary(exec.Notes(), noted)...), false, nil
	}
	if err != nil {
		out := []string{fmt.Sprintf("error: step failed: %v", err)}
		return append(out, s.noteSummary(exec.Notes(), noted)...), false, nil
	}

	// Display state
	tokens := exec.Tokens()
	out := []string{
		"✓ Step complete",
		fmt.Sprintf("  State: %s", exec.State()),
		fmt.Sprintf("  Tokens: %d", len(tokens)),
	}
	out = append(out, s.noteSummary(exec.Notes(), noted)...)
	if node := exec.PausedAt(); node != "" {
		out = append(out, fmt.Sprintf("  ⏸ Paused at breakpoint %q", node))
	}

	if exec.State().Ended() {
		out = append(out, "", actionEndedText(exec))
		out = append(out, renderResults(s.actionExec.contextOf(), exec.Results())...)
	}

	return out, false, nil
}

// doContinue runs the action to completion.
func (s *Session) doContinue() ([]string, bool, error) {
	return errorLines(s.continueAction())
}

// continueAction runs the active action to completion, or to the first
// breakpoint hit, reporting a failed run as an error.
func (s *Session) continueAction() ([]string, []NamedValue, error) {
	if s.debuggedAction() == nil {
		return nil, nil, s.noActionSessionErr()
	}

	exec := s.actionExec.executor

	if exec.State().Ended() && exec.Failure() == nil {
		out := []string{"✓ Action already " + strings.ToLower(exec.State().String())}
		out = append(out, renderResults(s.actionExec.contextOf(), exec.Results())...)
		return out, namedValues(s.actionExec.contextOf(), exec.Results()), nil
	}

	// Run to completion, or to the first breakpoint hit
	noted := exec.NoteCount()
	if err := exec.RunToCompletion(); err != nil {
		return s.noteSummary(exec.Notes(), noted), nil, fmt.Errorf("execution failed: %w", err)
	}

	if node := exec.PausedAt(); node != "" {
		out := []string{
			fmt.Sprintf("⏸ Paused at breakpoint %q", node),
			fmt.Sprintf("  State: %s", exec.State()),
			fmt.Sprintf("  Tokens: %d", len(exec.Tokens())),
		}
		out = append(out, s.noteSummary(exec.Notes(), noted)...)
		return append(out, "", "Use %tokens to inspect, %step or %continue to resume"), nil, nil
	}

	// Display results
	out := []string{
		actionEndedText(exec),
		fmt.Sprintf("  Final state: %s", exec.State()),
	}
	out = append(out, s.noteSummary(exec.Notes(), noted)...)
	out = append(out, renderResults(s.actionExec.contextOf(), exec.Results())...)

	return out, namedValues(s.actionExec.contextOf(), exec.Results()), nil
}

// renderResults lists an action's output values, in name order so a report of
// the same run always reads the same way.
func renderResults(ctx *runtime.Context, results map[string]runtime.Value) []string {
	values := namedValues(ctx, results)
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values)+1)
	out = append(out, "  Results:")
	for _, v := range values {
		out = append(out, fmt.Sprintf("    %s = %s", v.Name, v.Text()))
	}
	return out
}

// doTokens displays active tokens.
func (s *Session) doTokens() ([]string, bool, error) {
	if s.actionExec == nil {
		return []string{s.noActionSessionMsg()}, false, nil
	}

	exec := s.actionExec.executor
	tokens := exec.Tokens()

	if len(tokens) == 0 {
		return []string{"No active tokens"}, false, nil
	}

	out := []string{fmt.Sprintf("Active tokens (%d):", len(tokens))}
	for _, tok := range tokens {
		line := fmt.Sprintf("  Token %d @ %s", tok.ID, tokenLabel(tok))
		if awaiting := exec.Awaiting(tok); len(awaiting) > 0 {
			line += fmt.Sprintf(" (arrived from %s; awaiting %s)", sourceLabel(tok, tok.Via), sourceLabels(tok, awaiting))
		}
		out = append(out, line)
	}

	// A token carries no values of its own: it reads and writes the features of
	// the performance it is in, so those are shown once, a node's under its path.
	if values := namedValues(s.actionExec.contextOf(), exec.Results()); len(values) > 0 {
		out = append(out, "  Values:")
		for _, v := range values {
			out = append(out, fmt.Sprintf("    %s = %s", v.Name, v.Text()))
		}
	}

	return out, false, nil
}

// noneLabel stands where there is no node, state or name to show.
const noneLabel = "<none>"

// tokenLabel names the node a token stands at, or describes one that declares no name by kind.
func tokenLabel(tok runtime.Token) string {
	if name := tok.NodeName(); name != "" {
		return name
	}
	form, stands := tok.Form()
	if !stands {
		return noneLabel
	}
	return anonymousNodeLabel(form)
}

// sourceLabel names the node the succession leaves in the flow tok runs in, as tokenLabel does.
func sourceLabel(tok runtime.Token, edge lower.ActionEdge) string {
	source := runtime.NodeRef{Graph: tok.Location.Graph, ID: edge.SourceID}
	if name := source.Name(); name != "" {
		return name
	}
	if source.Graph == nil || source.ID == 0 {
		return noneLabel
	}
	return anonymousNodeLabel(source.Graph.FormOf(source.ID))
}

// sourceLabels lists the nodes the successions leave, comma-separated.
func sourceLabels(tok runtime.Token, edges []lower.ActionEdge) string {
	labels := make([]string, len(edges))
	for i, edge := range edges {
		labels[i] = sourceLabel(tok, edge)
	}
	return strings.Join(labels, ", ")
}

// anonymousNodeLabel describes a node that declares no name, by how it was written.
func anonymousNodeLabel(form lower.NodeForm) string {
	switch form {
	case lower.FormInitial:
		return "<initial>"
	case lower.FormFinal:
		return "<final>"
	case lower.FormFork:
		return "<fork>"
	case lower.FormJoin:
		return "<join>"
	case lower.FormMerge:
		return "<merge>"
	case lower.FormDecision:
		return "<decision>"
	case lower.FormAction:
		return "<action>"
	default:
		return "<anonymous>"
	}
}

// doBreak sets a breakpoint at a named node of the running action.
func (s *Session) doBreak(nodeName string) ([]string, bool, error) {
	if s.actionExec == nil {
		return []string{s.noActionSessionMsg()}, false, nil
	}

	exec := s.actionExec.executor
	names := exec.NodeNames()
	if !slices.Contains(names, nodeName) {
		out := []string{fmt.Sprintf("error: action %q has no node named %q", s.actionExec.name, nodeName)}
		if len(names) > 0 {
			out = append(out, "  nodes: "+strings.Join(names, ", "))
		}
		return out, false, nil
	}
	exec.SetBreakpoint(nodeName)

	return []string{
		fmt.Sprintf("✓ Breakpoint set at node %q", nodeName),
		"  %continue runs until a token reaches it",
	}, false, nil
}

// doStop stops the current debugging session.
func (s *Session) doStop() ([]string, bool, error) {
	if s.actionExec == nil && s.stateExec == nil {
		return []string{s.noDebugSessionMsg()}, false, nil
	}

	sessionName := ""
	if s.actionExec != nil {
		sessionName = s.actionExec.name
		s.actionExec.release()
		s.actionExec = nil
	} else if s.stateExec != nil {
		sessionName = s.stateExec.name
		s.stateExec.release()
		s.stateExec = nil
	}

	return []string{fmt.Sprintf("✓ Stopped debugging session for %q", sessionName)}, false, nil
}

// --- State Machine Debugging Commands ---

// doStateMachine starts a state machine executor debugging session.
func (s *Session) doStateMachine(name string, performer []string) ([]string, bool, error) {
	if s.checking() {
		return s.checkInvocation(nil, []Behavior{{Name: name, Performer: performer}}, nil).Lines, false, nil
	}
	lines, err := s.startStateMachine(name, performer)
	if err != nil {
		if errors.Is(err, errRuntimeInit) {
			return nil, false, err
		}
		s.noteIfMaterializationFailure(err)
		return []string{errPrefix + err.Error()}, false, nil
	}
	lines = append(lines, "", "Use %events to see queue, %current for state, %advance <time> to step")
	return lines, false, nil
}

// startStateMachine creates the state executor a debugging session runs,
// reporting what prevented it as an error.
func (s *Session) startStateMachine(name string, performer []string) ([]string, error) {
	if err := s.refuseExplore(); err != nil {
		return nil, err
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRuntimeInit, err)
	}

	// A reference to an object the session holds denotes that object, whose
	// exhibited machine is already running: the debugger drives that machine
	// rather than a detached run of the shared usage. A materialized state
	// machine exhibits none, so a reference to it runs its machine afresh —
	// including as a machine another object performs.
	inst, label, rerr := s.resolveObject(name)
	var (
		sym *symbols.Symbol
		fqn string
	)
	switch {
	case inst != nil:
		if _, exhibits := inst.ExhibitedState(); exhibits || !isMachineSymbol(inst.Type) {
			return s.debugExhibitedMachine(ctx, name, label, inst, performer)
		}
		sym, fqn = inst.Type, symbols.FQNOf(inst.Type)
	case objref.LooksLikePath(name):
		return nil, rerr
	default:
		var lerr error
		sym, fqn, lerr = s.lookupSymbolOfKinds(name, symbols.SymbolStateDef, symbols.SymbolStateUsage)
		if lerr != nil {
			return nil, lerr
		}
		if !isMachineSymbol(sym) {
			var noInstance *NotInstantiatedError
			if errors.As(rerr, &noInstance) {
				return nil, fmt.Errorf("%q is not a state machine, and %w", name, rerr)
			}
			return nil, fmt.Errorf("%q is not a state machine", name)
		}
	}

	// A machine named alone runs on the one held object exhibiting it. Zero or
	// several exhibitors is refused: a detached run would write to no object.
	if len(performer) == 0 {
		switch exhibitors := s.exhibitorsOf(ctx, sym); len(exhibitors) {
		case 0:
			if types := exhibitingTypes(ctx, s.exhibitEntries(ctx), sym); len(types) > 0 {
				return nil, exhibitorsError(name, types, nil)
			}
		case 1:
			ex := exhibitors[0]
			if len(ex.machines) > 1 {
				return nil, ambiguousMachine(name, ex.inst, ex.name, ex.machines)
			}
			return s.attachExhibitedMachine(ctx, name, ex.name, ex.inst, ex.machines[0]), nil
		default:
			return nil, exhibitorsError(name, nil, exhibitors)
		}
	}

	self, selfFQN, perr := s.performingObject(performer)
	if perr != nil {
		return nil, perr
	}

	// The machine the object exhibits is already running on it: a second
	// performance would run entry and do behaviors against the same slots again.
	if self != nil {
		switch exhibited := self.ExhibitedStatesOf(sym); len(exhibited) {
		case 0:
		case 1:
			lines := s.attachExhibitedMachine(ctx, name, selfFQN, self, exhibited[0])
			notice := fmt.Sprintf("note: %s already exhibits %q, so this session attaches to that running machine rather than starting a second performance of it (as `%%state %s` would)",
				objectMention(self, selfFQN), name, performer[0])
			return append([]string{lines[0], notice}, lines[1:]...), nil
		default:
			return nil, ambiguousMachine(name, self, selfFQN, exhibited)
		}
	}

	// Create executor
	exec, err := ctx.CreateStateExecutorFor(sym, self)
	if err != nil {
		return nil, fmt.Errorf("failed to create executor: %w", err)
	}
	exec.SetTrace(s.trace)

	// Store session, letting go of the one it replaces
	s.stateExec.release()
	s.stateExec = &stateSession{
		name:     name,
		fqn:      qualifiedOr(fqn, name),
		selfFQN:  selfFQN,
		symbol:   sym,
		executor: exec,
		rtCtx:    ctx,
	}
	s.endedState = nil

	lines := []string{fmt.Sprintf("✓ Started state machine executor for %q", name)}
	if self != nil {
		lines = append(lines, fmt.Sprintf("  Performed by %s, which exhibits no running machine of this kind", objectMention(self, selfFQN)))
	}
	return append(lines,
		fmt.Sprintf("  Current state: %s", currentStateName(exec)),
		timeLabel+semantics.FormatReal(exec.CurrentTime()),
		fmt.Sprintf("  Events: %d", exec.EventQueue().Len()),
	), nil
}

// isMachineSymbol reports whether sym declares a state machine.
func isMachineSymbol(sym *symbols.Symbol) bool {
	return sym != nil && (sym.Kind == symbols.SymbolStateDef || sym.Kind == symbols.SymbolStateUsage)
}

// debugExhibitedMachine binds the debugging session to the machine an object
// already exhibits, so %current, %events and %advance drive that object's
// machine and %features shows what it wrote. label is the object as the REPL
// reports it, which the session is then held under.
func (s *Session) debugExhibitedMachine(
	ctx *runtime.Context,
	name, label string,
	inst *runtime.Instance,
	performer []string,
) ([]string, error) {
	if len(performer) > 0 {
		return nil, fmt.Errorf("%q is an object, which performs its exhibited machine itself", label)
	}
	behavior, ok := inst.ExhibitedState()
	if !ok {
		return nil, fmt.Errorf("object %q exhibits no state machine", label)
	}
	if behavior.Err != nil {
		return nil, fmt.Errorf("object %q runs no state machine to debug: %w", label, behavior.Err)
	}
	return s.attachExhibitedMachine(ctx, name, label, inst, behavior), nil
}

// attachExhibitedMachine binds the session to a machine an object exhibits. The
// session is keyed by the object's label, so a restart of the machine rebinds it.
func (s *Session) attachExhibitedMachine(
	ctx *runtime.Context,
	name, label string,
	inst *runtime.Instance,
	behavior *runtime.ObjectBehavior,
) []string {
	behavior.State.SetTrace(s.trace)

	s.stateExec.release()
	s.stateExec = &stateSession{
		name:      name,
		fqn:       label,
		selfFQN:   label,
		symbol:    behavior.Symbol,
		executor:  behavior.State,
		machine:   behavior.Name,
		machineAt: exhibitedPosition(behavior),
		rtCtx:     ctx,
	}
	s.endedState = nil

	return []string{
		fmt.Sprintf("✓ Debugging state machine %q exhibited by %s", behavior.Name, objectMention(inst, label)),
		fmt.Sprintf("  Current state: %s", currentStateName(behavior.State)),
		timeLabel + semantics.FormatReal(behavior.State.CurrentTime()),
		fmt.Sprintf("  Events: %d", behavior.State.EventQueue().Len()),
	}
}

// ExhibitorsError reports a machine `%state <machine>` alone cannot attach to:
// no held object exhibits it, or several do, so no one running performance is meant.
// Fresh reports the same of an explored run's objects, which -instantiate gives it.
type ExhibitorsError struct {
	Machine string          // the machine asked for, as the prompt prints names
	Types   []string        // the types declaring an exhibit of it, in declaration order, as the prompt prints names
	Objects []RelatedObject // the held objects exhibiting it, in walk order; none when no object does
	Fresh   bool            // the objects are an explored run's, not the session's
}

func (e *ExhibitorsError) Error() string {
	if len(e.Objects) == 0 {
		types := make([]string, len(e.Types))
		for i, t := range e.Types {
			types[i] = fmt.Sprintf("%q", t)
		}
		if e.Fresh {
			return fmt.Sprintf("no object of the explored run exhibits %q, which runs only on an object of %s: each run creates its own objects, so name one as %s <declaration> or %s <Assembly::part>, or -instantiate the declaration holding it for every run",
				e.Machine, strings.Join(types, " or "), e.Machine, e.Machine)
		}
		return fmt.Sprintf("no object of this session exhibits %q, which runs only on an object of %s: use %%instantiate to create one, then %%state <object> or %%state %s <object>",
			e.Machine, strings.Join(types, " or "), e.Machine)
	}
	labels := make([]string, len(e.Objects))
	for i, o := range e.Objects {
		labels[i] = fmt.Sprintf("#%d", o.ID)
		if o.Label != "" {
			labels[i] = fmt.Sprintf("#%d of %q", o.ID, o.Label)
		}
	}
	if e.Fresh {
		return fmt.Sprintf("%d objects of the explored run exhibit %q (%s), so naming the machine alone attaches to none of them: name one as %s <Assembly::part>",
			len(e.Objects), e.Machine, strings.Join(labels, ", "), e.Machine)
	}
	return fmt.Sprintf("%d objects of this session exhibit %q (%s), so naming the machine alone attaches to none of them: use %%state <object> or %%state %s <object> to name one",
		len(e.Objects), e.Machine, strings.Join(labels, ", "), e.Machine)
}

// exhibitor is a held object running a machine, with the machines of it that run
// under one declaration.
type exhibitor struct {
	carrier
	machines []*runtime.ObjectBehavior
}

// exhibitorsOf finds the held objects exhibiting sym's machine, in carrier order.
// Nothing is materialized: an object not yet held runs no machine to attach to.
func (s *Session) exhibitorsOf(ctx *runtime.Context, sym *symbols.Symbol) []exhibitor {
	var found []exhibitor
	s.walkHeldObjects(ctx, func(cur carrier) bool {
		if machines := cur.inst.ExhibitedStatesOf(sym); len(machines) > 0 {
			found = append(found, exhibitor{carrier: cur, machines: machines})
		}
		return true
	})
	return found
}

// exhibitingTypes finds the types among entries declaring an exhibit of sym's
// machine (the usage itself, or one typed by or naming it), in declaration order.
func exhibitingTypes(ctx *runtime.Context, entries []exhibitEntry, sym *symbols.Symbol) []*symbols.Symbol {
	var types []*symbols.Symbol
	for _, e := range entries {
		// One mention per type: the entries of a type are contiguous.
		if len(types) > 0 && types[len(types)-1] == e.owner {
			continue
		}
		if ctx.ExhibitsState(e.member, sym) {
			types = append(types, e.owner)
		}
	}
	return types
}

// exhibitEntry is a named member declaring an exhibited state, with the type owning it.
type exhibitEntry struct {
	owner, member *symbols.Symbol
}

// exhibitIndex is the documents' exhibitEntry list in declaration order, valid
// for the runtime context it was built alongside.
type exhibitIndex struct {
	ctx     *runtime.Context
	entries []exhibitEntry
}

// exhibitEntries returns the session's exhibited-state declarations, indexed once
// per runtime context: a submission rebuilds the context, and the scopes with it.
func (s *Session) exhibitEntries(ctx *runtime.Context) []exhibitEntry {
	if s.exhibits != nil && s.exhibits.ctx == ctx {
		return s.exhibits.entries
	}
	s.exhibits = &exhibitIndex{ctx: ctx, entries: collectExhibits(s.docScopes())}
	return s.exhibits.entries
}

// collectExhibits lists the exhibited-state declarations under scopes in declaration order.
func collectExhibits(scopes []*symbols.Scope) []exhibitEntry {
	var entries []exhibitEntry
	var collect func(scope *symbols.Scope)
	collect = func(scope *symbols.Scope) {
		if scope == nil {
			return
		}
		if owner := scope.Owner(); owner != nil {
			scope.ForEachMember(func(member *symbols.Symbol) bool {
				if member.Named() && member.Decl != nil {
					if b, ok := lower.ClassifierBehaviorOf(member.Decl); ok && b.Kind == lower.ExhibitedState {
						entries = append(entries, exhibitEntry{owner: owner, member: member})
					}
				}
				return true
			})
		}
		for _, child := range scope.Children() {
			collect(child)
		}
	}
	for _, scope := range scopes {
		collect(scope)
	}
	return entries
}

// exhibitorsError reports sym's machine as one `%state <machine>` alone cannot
// attach to, naming the types declaring an exhibit of it and the objects exhibiting it.
func exhibitorsError(name string, types []*symbols.Symbol, exhibitors []exhibitor) error {
	e := &ExhibitorsError{Machine: name}
	for _, typ := range types {
		e.Types = append(e.Types, declarationNotation(typ))
	}
	for _, ex := range exhibitors {
		ref := RelatedObject{ID: ex.inst.ID}
		if !objref.IsID(ex.name) {
			ref.Label = ex.name
		}
		e.Objects = append(e.Objects, ref)
	}
	return e
}

// AmbiguousMachineError reports a state definition an object exhibits as the
// body of several usages, so naming the definition names no one machine.
type AmbiguousMachineError struct {
	Object  string // the object, as objectMention prints it
	Machine string // the definition asked for, as typed
	// Usages are the exhibited usages running it, in declaration order, as the
	// prompt prints names; "" for one without a name.
	Usages []string
}

func (e *AmbiguousMachineError) Error() string {
	names := make([]string, len(e.Usages))
	for i, u := range e.Usages {
		names[i] = u
		if u == "" {
			names[i] = "an unnamed one"
		}
	}
	return fmt.Sprintf("%s exhibits %q as %d machines, so naming the definition attaches to none of them: name the exhibited usage instead — %s",
		e.Object, e.Machine, len(e.Usages), strings.Join(names, " or "))
}

// ambiguousMachine reports a definition inst exhibits as the body of several
// machines, naming the usages that would address one.
func ambiguousMachine(machine string, inst *runtime.Instance, label string, exhibited []*runtime.ObjectBehavior) error {
	e := &AmbiguousMachineError{Object: objectMention(inst, label), Machine: machine}
	for _, b := range exhibited {
		usage := ""
		if member := b.Member(); member != nil && member.Named() {
			usage = declarationNotation(member)
		}
		e.Usages = append(e.Usages, usage)
	}
	return e
}

// stepState takes the machine's next step: a change condition that has become
// true, the event due next, or one round of the do behaviors active now.
func (s *Session) stepState() ([]string, bool, error) {
	exec := s.stateExec.executor
	// A machine parked on a change condition becomes runnable when data written
	// outside it makes the condition true, so resume it and let the poll decide.
	if exec.HasPendingWork() || exec.WatchesChangeCondition() {
		exec.Resume()
	}
	if exec.State() == runtime.StateTerminated {
		return []string{stateTerminatedText}, false, nil
	}
	if exec.State() != runtime.StateRunning {
		return []string{fmt.Sprintf("✓ State machine %s (%s)", exec.State(), currentStateName(exec))}, false, nil
	}

	noted := exec.NoteCount()
	step, err := s.stateStep(exec)
	if err != nil {
		out := []string{errPrefix + err.Error()}
		return append(out, s.noteSummary(exec.Notes(), noted)...), false, nil
	}
	out := []string{
		"✓ " + step,
		fmt.Sprintf("  Current state: %s", currentStateName(exec)),
		timeLabel + semantics.FormatReal(exec.CurrentTime()),
		fmt.Sprintf("  Events: %d", exec.EventQueue().Len()),
	}
	return append(out, s.noteSummary(exec.Notes(), noted)...), false, nil
}

// stateStep performs one step and reports what it was.
func (s *Session) stateStep(exec *runtime.StateExecutor) (string, error) {
	fired, err := exec.PollChangeEvents()
	if err != nil {
		return "", fmt.Errorf("change condition failed: %w", err)
	}
	if fired {
		return "Change event dispatched", nil
	}
	if exec.HoldsEntry() {
		if err := exec.ProcessNextEvent(); err != nil {
			return "", fmt.Errorf("entry processing failed: %w", err)
		}
		return "Entry step taken" + dispatchedEventNote(exec), nil
	}
	if exec.EventQueue().Len() > 0 || exec.HasPendingSignal() {
		if err := exec.ProcessNextEvent(); err != nil {
			return "", fmt.Errorf("event processing failed: %w", err)
		}
		return "Event dispatched" + dispatchedEventNote(exec), nil
	}
	if exec.HasPendingDoWork() {
		ran, err := exec.RunDoRound()
		if err != nil {
			return "", fmt.Errorf("do behavior failed: %w", err)
		}
		return fmt.Sprintf("Ran %d do action(s)", ran), nil
	}
	// Nothing progressed, so a machine resumed for this step parks again.
	exec.Suspend()
	if reason := exec.SuspendReason(); reason != "" {
		return "Nothing to do: " + reason, nil
	}
	return "Nothing to do: the machine is quiescent", nil
}

// doInvoke invokes an operation on an object, with the object as its performer.
func (s *Session) doInvoke(name, operation, args string) ([]string, bool, error) {
	lines, err := s.invokeOperation(name, operation, args)
	if err != nil {
		if errors.Is(err, errRuntimeInit) {
			return nil, false, err
		}
		s.noteIfMaterializationFailure(err)
		return []string{errPrefix + err.Error()}, false, nil
	}
	return lines, false, nil
}

// invokeOperation binds the arguments, written positionally or as `name=<expression>`,
// and runs the operation the object's type owns, performed by that object; the
// arguments are parsed before the object is reached.
func (s *Session) invokeOperation(name, operation, args string) ([]string, error) {
	parsed, err := parseInvokeArguments(args)
	if err != nil {
		return nil, err
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRuntimeInit, err)
	}
	inst, label, rerr := s.resolveObject(name)
	if rerr != nil {
		return nil, rerr
	}
	var bound runtime.OperationArguments
	if bound.Positional, bound.Named, err = evalArgumentList(ctx, s.promptScope(), parsed.positional, parsed.named); err != nil {
		return nil, err
	}
	results, err := ctx.InvokeOperationWith(inst, operation, bound)
	if err != nil {
		return nil, err
	}
	out := []string{fmt.Sprintf("✓ Invoked %s on %s", operation, objectMention(inst, label))}
	if values := namedValues(ctx, results); len(values) > 0 {
		out = append(out, "", "Results:")
		for _, v := range values {
			out = append(out, fmt.Sprintf("  %s = %s", v.Name, v.Text()))
		}
	}
	return out, nil
}

// argument is one `name=<expression>` argument of %invoke or %send, parsed and
// not yet evaluated, at its position in the written argument list.
type argument struct {
	param string
	node  ast.Node
	at    int
}

// invokeArguments are %invoke's arguments parsed and not yet evaluated: the list is
// positional or named, never both.
type invokeArguments struct {
	positional []argExpr
	named      []argument
}

// parseInvokeArguments parses %invoke's argument list, each argument either a bare
// expression or `<parameter>=<expression>`. A list mixing the two forms or naming
// a parameter twice is refused here, before the object is reached.
func parseInvokeArguments(text string) (invokeArguments, error) {
	return parseInvokeArgumentList(splitArgs(text))
}

// parseInvokeArgumentList is parseInvokeArguments over arguments already split.
func parseInvokeArgumentList(list []string) (invokeArguments, error) {
	var args invokeArguments
	for i, arg := range list {
		if isNamedArgument(arg) {
			named, err := parseArguments([]string{arg})
			if err != nil {
				return invokeArguments{}, err
			}
			named[0].at = i
			args.named = append(args.named, named...)
			continue
		}
		expr, err := parseWholeExpr(arg)
		if err != nil {
			return invokeArguments{}, err
		}
		args.positional = append(args.positional, argExpr{expr: expr, text: arg, at: i})
	}
	if len(args.positional) > 0 && len(args.named) > 0 {
		return invokeArguments{}, fmt.Errorf("%w: %d positional and %d named argument(s)",
			runtime.ErrMixedArguments, len(args.positional), len(args.named))
	}
	for i, a := range args.named {
		for _, b := range args.named[:i] {
			if a.param == b.param {
				return invokeArguments{}, fmt.Errorf("parameter %s is given more than one argument", a.param)
			}
		}
	}
	return args, nil
}

// splitInvokeLine cuts `%invoke`'s tail into the object, the operation and the
// argument text as written, so a string literal keeps its quotes and spaces.
func splitInvokeLine(tail string) (object, operation, args string) {
	tail = strings.TrimSpace(tail)
	cut := indexOutsideName(tail, " \t")
	if cut < 0 {
		return tail, "", ""
	}
	object, tail = tail[:cut], strings.TrimSpace(tail[cut:])
	if cut = indexOutsideName(tail, " \t"); cut < 0 {
		return object, tail, ""
	}
	return object, tail[:cut], strings.TrimSpace(tail[cut:])
}

// parseArguments takes apart and parses `name=<expression>` arguments.
func parseArguments(args []string) ([]argument, error) {
	parsed := make([]argument, 0, len(args))
	for i, arg := range args {
		param, expr, ok := strings.Cut(arg, "=")
		param, expr = strings.TrimSpace(param), strings.TrimSpace(expr)
		if !ok || param == "" || expr == "" {
			return nil, fmt.Errorf("argument %q is not written as <parameter>=<expression>", arg)
		}
		node, diags := parseExprAlone(expr)
		if len(diags) > 0 {
			return nil, exprError(expr, diags[0].Message, diags[0].Span, len(exprPrefix))
		}
		if node == nil {
			return nil, fmt.Errorf("argument %s: could not parse %q", param, expr)
		}
		parsed = append(parsed, argument{param: param, node: node, at: i})
	}
	return parsed, nil
}

// evalArguments evaluates parsed arguments where the prompt evaluates any
// expression, binding each to its parameter.
func (s *Session) evalArguments(ctx *runtime.Context, parsed []argument) (map[string]runtime.Value, error) {
	if len(parsed) == 0 {
		return nil, nil
	}
	return evalArgumentsIn(ctx, s.promptScope(), parsed)
}

// evalArgumentsIn evaluates parsed arguments in ctx under scope, binding each to its parameter.
func evalArgumentsIn(ctx *runtime.Context, scope *symbols.Scope, parsed []argument) (map[string]runtime.Value, error) {
	_, named, err := evalArgumentList(ctx, scope, nil, parsed)
	return named, err
}

// evalArgumentList evaluates an invocation's whole argument list in one run, in the order
// written, so a seeded draw continues the one before it; every argument surface binds through it.
func evalArgumentList(ctx *runtime.Context, scope *symbols.Scope, positional []argExpr, named []argument) ([]runtime.Value, map[string]runtime.Value, error) {
	if len(positional) == 0 && len(named) == 0 {
		return nil, nil, nil
	}
	// An argument is addressed by one index over both lists, positional first.
	at := func(i int) int {
		if i < len(positional) {
			return positional[i].at
		}
		return named[i-len(positional)].at
	}
	order := make([]int, len(positional)+len(named))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(at(a), at(b)) })
	nodes := make([]ast.Node, len(order))
	for k, i := range order {
		if i < len(positional) {
			nodes[k] = positional[i].expr
		} else {
			nodes[k] = named[i-len(positional)].node
		}
	}
	values, err := ctx.EvalArguments(scope, nodes)
	if err != nil {
		var failed *runtime.ArgumentError
		if !errors.As(err, &failed) {
			return nil, nil, err
		}
		i := order[failed.Index]
		if i < len(positional) {
			return nil, nil, fmt.Errorf("evaluation of argument %q failed: %w", positional[i].text, failed.Err)
		}
		return nil, nil, fmt.Errorf("argument %s: %w", named[i-len(positional)].param, failed.Err)
	}
	byPosition := make([]runtime.Value, len(positional))
	var bound map[string]runtime.Value
	if len(named) > 0 {
		bound = make(map[string]runtime.Value, len(named))
	}
	for k, i := range order {
		if i < len(positional) {
			byPosition[i] = values[k]
		} else {
			bound[named[i-len(positional)].param] = values[k]
		}
	}
	return byPosition, bound, nil
}

// doEvents displays the event queue.
func (s *Session) doEvents() ([]string, bool, error) {
	if s.stateExec == nil {
		return []string{s.noStateSessionMsg()}, false, nil
	}

	exec := s.stateExec.executor
	queue := exec.EventQueue()
	signals, err := s.signalsInFlight(exec)
	if err != nil {
		return nil, false, err
	}

	if queue.Len() == 0 && len(signals) == 0 {
		return []string{"Event queue empty"}, false, nil
	}

	// Note: EventQueue doesn't expose events directly, so just show count
	var out []string
	if queue.Len() > 0 {
		out = append(out, fmt.Sprintf("Event queue: %d events", queue.Len()))
	}
	if len(signals) > 0 {
		out = append(out, fmt.Sprintf("Signals in flight: %d", len(signals)))
		for _, msg := range signals {
			out = append(out, "  "+signalText(msg))
		}
	}
	return append(out, "Use %advance <time> to process next event"), false, nil
}

// signalsInFlight lists the messages on the bus the debugged machine would
// deliver on its next step.
func (s *Session) signalsInFlight(exec *runtime.StateExecutor) ([]runtime.Message, error) {
	var out []runtime.Message
	for _, msg := range s.stateExec.rtCtx.PendingMessages() {
		accepted, err := exec.AcceptsMessage(msg)
		if err != nil {
			return nil, fmt.Errorf("state machine %q cannot accept %s: %w", s.stateExec.name, signalText(msg), err)
		}
		if accepted {
			out = append(out, msg)
		}
	}
	return out, nil
}

// doCurrent shows current state and configuration.
func (s *Session) doCurrent() ([]string, bool, error) {
	if s.stateExec == nil {
		return []string{s.noStateSessionMsg()}, false, nil
	}

	exec := s.stateExec.executor
	stateStack := exec.StateStackIDs()
	stateData := exec.StateData()

	out := []string{
		fmt.Sprintf("Current state: %s", currentStateName(exec)),
		"Time: " + semantics.FormatReal(exec.CurrentTime()),
		"Last event at: " + semantics.FormatReal(exec.LastEventAt()),
		fmt.Sprintf("Execution state: %s", exec.State()),
	}

	if reason := exec.SuspendReason(); reason != "" {
		out = append(out, fmt.Sprintf("Cannot progress: %s", reason))
	}

	if len(stateStack) > 1 {
		out = append(out, "", "State stack (active configuration):")
		for i, state := range stateStack {
			if name := exec.StateName(state); name != "" {
				out = append(out, fmt.Sprintf("  %d. %s", i, name))
			}
		}
	}

	if values := namedValues(s.stateExec.contextOf(), stateData); len(values) > 0 {
		out = append(out, "", "State data:")
		for _, v := range values {
			out = append(out, fmt.Sprintf("  %s = %s", v.Name, v.Text()))
		}
	}

	return out, false, nil
}

// currentStateName renders the machine's active configuration: the active
// state's name, or one name per orthogonal region.
func currentStateName(exec *runtime.StateExecutor) string {
	active := exec.ActiveStateIDs()
	if len(active) == 0 {
		return noneLabel
	}
	names := make([]string, 0, len(active))
	for _, state := range active {
		if name := exec.StateName(state); name != "" {
			names = append(names, name)
		} else {
			names = append(names, "<anonymous>")
		}
	}
	return strings.Join(names, " | ")
}

// parseDuration reads the argument of %advance: a number of time units, with
// an optional trailing "s", "[s]" or "[SI::s]", the clock's unit as a model
// writes it.
func parseDuration(arg string) (float64, error) {
	text := strings.TrimSpace(arg)
	for _, unit := range []string{"[SI::s]", "[s]", "s"} {
		if number, ok := strings.CutSuffix(text, unit); ok {
			text = strings.TrimSpace(number)
			break
		}
	}
	d, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid time %q (expected a number of time units, e.g. 30 or 30s)", arg)
	}
	if math.IsNaN(d) || math.IsInf(d, 0) {
		return 0, fmt.Errorf("invalid time %q (expected a finite number of time units, e.g. 30 or 30s)", arg)
	}
	if d < 0 {
		return 0, fmt.Errorf("invalid time %q (must not be negative)", arg)
	}
	return d, nil
}

// doAdvance advances simulation time by the given duration, processing every
// event scheduled at or before the deadline.
func (s *Session) doAdvance(timeStr string) ([]string, bool, error) {

	duration, err := parseDuration(timeStr)
	if err != nil {
		return []string{errPrefix + err.Error()}, false, nil
	}
	lines, err := s.advanceBy(duration)
	if err != nil {
		return append([]string{errPrefix + err.Error()}, lines...), false, nil
	}
	return lines, false, nil
}

// advanceBy advances the debuggers' runtime clock by duration and reports what
// ran; a failed step is an error, a budget stop part of the report.
func (s *Session) advanceBy(duration float64) ([]string, error) {
	if s.actionExec == nil && s.stateExec == nil {
		if s.checking() {
			return s.checkAdvance(duration)
		}
		return nil, errors.New(noSessionText("debugging session", s.mostRecentlyEnded(), ""))
	}
	var state *runtime.StateExecutor
	if s.stateExec != nil {
		state = s.stateExec.executor
	}
	var action *runtime.ActionExecutor
	if s.actionExec != nil {
		action = s.actionExec.executor
	}

	// The two debuggers share one context unless a submission rebuilt it between
	// starting them; each context's clock is advanced by the duration, and the
	// header reports the state machine's, the action's own clock a line of its own.
	contexts := distinctContexts(s.stateExec.contextOf(), s.actionExec.contextOf())
	moved, out, err := s.advanceContexts(contexts, duration)
	if err != nil {
		return out, err
	}

	// Sessions that took no step and have nowhere to go say why; ones whose work
	// is only due past the deadline still report the drain and what is left.
	if moved.idle() && !s.debuggersHavePendingWork(contexts) {
		out := []string{"No pending work - simulation time is now " + semantics.FormatReal(moved.report.To)}
		out = append(out, s.separateActionClockLines(contexts, moved)...)
		if state != nil {
			if reason := state.SuspendReason(); reason != "" {
				out = append(out, "  "+reason)
			}
		}
		if action != nil && action.State() == runtime.StateWaiting {
			out = append(out, actionWaitLines(action, s.actionExec.rtCtx)...)
		}
		return out, nil
	}

	out = []string{advancedHeader(moved.report)}
	if state != nil {
		out = append(out, stateStatusLines(state)...)
	}
	if action != nil {
		out = append(out, actionStatusLines(action)...)
	}
	out = append(out, s.separateActionClockLines(contexts, moved)...)
	out = append(out, s.advanceReportLines(moved, contexts)...)

	if state != nil && state.State().Ended() {
		out = append(out, "", stateEndedText(state))
	}
	if action != nil && action.State().Ended() {
		out = append(out, "", actionEndedText(action))
		out = append(out, renderResults(s.actionExec.contextOf(), action.Results())...)
	}
	return out, nil
}

const stateCompletedText = "✓ State machine completed (a transition reached `done`)"

const stateTerminatedText = "✓ State machine terminated (a `terminate` ended its performance short of a final state; no state is active)"

const actionTerminatedText = "✓ Action terminated (a `terminate` of an occurrence it belongs to ended its performance)"

// stateEndedText says how a machine that is over ended: completed or terminated.
func stateEndedText(exec *runtime.StateExecutor) string {
	if exec.State() == runtime.StateTerminated {
		return stateTerminatedText
	}
	return stateCompletedText
}

// actionEndedText says how an action that is over ended: completed or terminated.
func actionEndedText(exec *runtime.ActionExecutor) string {
	if exec.State() == runtime.StateTerminated {
		return actionTerminatedText
	}
	return actionCompletedText
}

const actionCompletedText = "✓ Action completed"

// distinctContexts returns the contexts given, dropping none and repeats.
func distinctContexts(contexts ...*runtime.Context) []*runtime.Context {
	var distinct []*runtime.Context
	for _, ctx := range contexts {
		if ctx != nil && !slices.Contains(distinct, ctx) {
			distinct = append(distinct, ctx)
		}
	}
	return distinct
}

// advanceOutcome is what advancing the clock did: the drain summed over the contexts
// moved (its instants the first's), each context's own report, and the budget that cut it short.
type advanceOutcome struct {
	report    runtime.AdvanceReport
	byContext []runtime.AdvanceReport
	stopped   error
}

// idle reports a drain that ran nothing.
func (o advanceOutcome) idle() bool {
	return o.report.Events == 0 && o.report.DoSteps == 0 && o.report.Steps == 0
}

// advanceContexts advances each context's clock by duration; a failed step is
// the error, with the choice summary of what ran before it.
func (s *Session) advanceContexts(contexts []*runtime.Context, duration float64) (advanceOutcome, []string, error) {
	var moved advanceOutcome
	for i, ctx := range contexts {
		report, err := ctx.Advance(duration)
		moved.byContext = append(moved.byContext, report)
		if i == 0 {
			moved.report.From, moved.report.To = report.From, report.To
		}
		moved.report.Events += report.Events
		moved.report.DoSteps += report.DoSteps
		moved.report.Steps += report.Steps
		moved.report.Dropped = append(moved.report.Dropped, report.Dropped...)
		moved.report.Notes = append(moved.report.Notes, report.Notes...)
		if err != nil {
			if !isBudgetStop(err) {
				return moved, s.noteSummary(moved.report.Notes, 0), fmt.Errorf("advance failed: %w", err)
			}
			moved.stopped = err
			break
		}
	}
	return moved, nil, nil
}

// separateActionClockLines say where the action debugger's own clock went when
// it runs in a context other than the state debugger's, whose clock the header reports.
func (s *Session) separateActionClockLines(contexts []*runtime.Context, moved advanceOutcome) []string {
	if len(contexts) < 2 {
		return nil
	}
	own := "  The action runs in a context of its own, whose clock "
	if len(moved.byContext) < 2 {
		return []string{own + "stays at " + semantics.FormatReal(s.actionExec.rtCtx.Clock().Now()) + ": the advance stopped before reaching it"}
	}
	report := moved.byContext[1]
	return []string{own + "advanced from " + semantics.FormatReal(report.From) + " to " + semantics.FormatReal(report.To)}
}

// advancedHeader is the first line of an advance that ran something.
func advancedHeader(report runtime.AdvanceReport) string {
	return fmt.Sprintf("✓ Advanced to %s (%d event(s) processed)", semantics.FormatReal(report.To), report.Events)
}

// stateStatusLines report where a machine stands after an advance.
func stateStatusLines(state *runtime.StateExecutor) []string {
	return []string{
		fmt.Sprintf("  Current state: %s", currentStateName(state)),
		"  Last event at: " + semantics.FormatReal(state.LastEventAt()),
		fmt.Sprintf("  Remaining events: %d", state.EventQueue().Len()),
	}
}

// actionStatusLines report where an action stands after an advance.
func actionStatusLines(action *runtime.ActionExecutor) []string {
	out := []string{
		fmt.Sprintf("  Action state: %s", action.State()),
		fmt.Sprintf("  Tokens: %d", len(action.Tokens())),
	}
	if node := action.PausedAt(); node != "" {
		out = append(out, fmt.Sprintf("  ⏸ Paused at breakpoint %q", node))
	}
	return out
}

// advanceReportLines report what the drain ran: choices, do and action steps,
// dropped signals, the budget that stopped it and what still waits on the clock.
func (s *Session) advanceReportLines(moved advanceOutcome, contexts []*runtime.Context) []string {
	out := s.noteSummary(moved.report.Notes, 0)
	if moved.report.DoSteps > 0 {
		out = append(out, fmt.Sprintf("  Do behavior actions run: %d", moved.report.DoSteps))
	}
	if moved.report.Steps > 0 {
		out = append(out, fmt.Sprintf("  Action steps taken: %d", moved.report.Steps))
	}
	for _, d := range moved.report.Dropped {
		if note := droppedDispatchNote(d); note != "" {
			out = append(out, "  "+note)
		}
	}
	out = append(out, s.budgetStopLines(moved.stopped, moved.report)...)
	for _, ctx := range contexts {
		out = append(out, clockWaitLines(ctx)...)
	}
	return out
}

// isBudgetStop reports an advance a budget cut short, which is a stop to
// report rather than a failed run.
func isBudgetStop(err error) bool {
	return errors.Is(err, runtime.ErrStateEventLimitExceeded) ||
		errors.Is(err, runtime.ErrDoStepLimitExceeded) ||
		errors.Is(err, runtime.ErrActionStepLimitExceeded)
}

// budgetStopLines say which budget cut a drain short, so it does not read as a
// machine that settled, and how to raise it.
func (s *Session) budgetStopLines(stopped error, report runtime.AdvanceReport) []string {
	switch {
	case errors.Is(stopped, runtime.ErrStateEventLimitExceeded):
		out := []string{fmt.Sprintf("  Stopped at the event budget (%d events; raise %s to allow more)",
			s.budgets.MaxStateEvents, runtime.MaxStateEventsEnvVar)}
		// A drain that never advanced time is all at one instant — often a cycle
		// of untriggered (completion) transitions, which no budget can drain.
		if report.To == report.From {
			out = append(out, fmt.Sprintf("  All %d event(s) were processed at simulation time %s without advancing it; if the machine cycles through untriggered (completion) transitions, which re-fire immediately, no budget is large enough",
				report.Events, semantics.FormatReal(report.From)))
		}
		return out
	case errors.Is(stopped, runtime.ErrDoStepLimitExceeded):
		return []string{fmt.Sprintf("  Stopped at the do action budget (%d steps; raise %s to allow more)",
			s.budgets.MaxDoSteps, runtime.MaxDoStepsEnvVar)}
	case errors.Is(stopped, runtime.ErrActionStepLimitExceeded):
		return []string{"  Stopped at the action step budget: " + stopped.Error()}
	}
	return nil
}

// debuggersHavePendingWork reports work the debugged executors still have, now
// or once the clock reaches a wait on it.
func (s *Session) debuggersHavePendingWork(contexts []*runtime.Context) bool {
	if s.stateExec != nil && s.stateExec.executor.HasPendingWork() {
		return true
	}
	if s.actionExec != nil && s.actionExec.executor.State() == runtime.StateRunning {
		return true
	}
	for _, ctx := range contexts {
		if len(ctx.Clock().Waits()) > 0 {
			return true
		}
	}
	return false
}

// clockWaitLines list what is left waiting on a context's clock, earliest first.
func clockWaitLines(ctx *runtime.Context) []string {
	waits := ctx.Clock().Waits()
	if len(waits) == 0 {
		return nil
	}
	out := []string{"  Waiting on the clock:"}
	for _, w := range waits {
		out = append(out, fmt.Sprintf("    t=%s: %s, %s", semantics.FormatReal(w.Due), w.Holder(), w.What()))
	}
	return out
}

// actionWaitLines say what a parked action's tokens wait for, and that %advance
// moves the clock for those waiting on it.
func actionWaitLines(exec *runtime.ActionExecutor, ctx *runtime.Context) []string {
	out := tokenWaitLines(exec)
	if next, ok := exec.NextWait(); ok {
		now := ctx.Clock().Now()
		out = append(out, fmt.Sprintf("  Use %%advance %s to move the clock from t=%s to the earliest wait",
			semantics.FormatReal(next-now), semantics.FormatReal(now)))
	}
	return out
}

// tokenWaitLines list what each parked token of an action waits for.
func tokenWaitLines(exec *runtime.ActionExecutor) []string {
	var out []string
	for _, token := range exec.Tokens() {
		if token.Wait != nil {
			out = append(out, fmt.Sprintf("  Token %d: %s", token.ID, token.Wait))
		}
	}
	return out
}
