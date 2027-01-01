package main

import (
	"flag"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/usage"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// The help-text placeholders and check flag names the help repeats.
const (
	callArg         = "<call>"
	nameArg         = "<name>"
	fileArg         = "<file>"
	featureArg      = "<feature>"
	formatArg       = "<format>"
	formArg         = "<form>"
	checkDepthFlag  = "check-depth"
	checkStatesFlag = "check-states"
	checkUnrollFlag = "check-unroll"

	versionHelp = "Show the version and exit"
)

// doc describes the command for both the terminal help and the man page, so a
// mode documented for one is documented for the other.
func doc() usage.Doc {
	return withoutOmitted(usage.Doc{
		Command:    "sysml",
		ManSection: 1,
		Summary:    "run, check, convert and render SysML v2 and KerML models, and migrate SysML v1",
		Synopsis:   []string{"[options] [file...]"},
		Description: []string{
			"sysml loads the models it is given — a file, a directory to walk or a " +
				"glob — as a single model, so a declaration in one file resolves " +
				"against the others whichever order they were named in. With no " +
				"expression or check to carry out it opens an interactive prompt; " +
				"otherwise it does what was asked and exits on the verdict, which " +
				"is what lets a run gate a build.",
		},
		Options: optionGroups(),
		Topics:  helpTopics(),
		Common:  commonOptions(),
		Sections: []usage.Section{{
			Title:         "Examples",
			BeforeOptions: true,
			Examples: []usage.Example{
				usage.Ex("sysml", "Start interactive REPL"),
				usage.Ex(`sysml -e "5 + 3"`, "Evaluate and exit"),
				usage.Ex(`sysml -e "expr" file.sysml`, "Load file, evaluate, and exit"),
				usage.Ex("sysml file.sysml", "Load file and start REPL"),
				usage.Ex("sysml -debug file.sysml", "Load file, reporting every diagnostic"),
				usage.Ex("sysml -trace file.sysml", "Load file, reporting each execution step"),
			},
		}, {
			Title: "Checking a model",
			Topic: "check",
			Examples: []usage.Example{
				usage.Ex("sysml -constraint MassBudget model.sysml", "Evaluate one constraint and exit"),
				usage.Ex("sysml -requirement PowerMargin model.sysml", "Evaluate one requirement and exit"),
				usage.Ex("sysml -satisfy model.sysml", "Evaluate every satisfaction assertion"),
				usage.Ex("sysml -satisfy=Ctx model.sysml", "...only the ones Ctx states"),
				usage.Ex("sysml -eval-all model.sysml", "Evaluate every attribute value stated"),
				usage.Ex("sysml -instantiate p -constraint C model.sysml", "Check C against an object of p"),
				usage.Ex("sysml -validate model.sysml", "Report diagnostics only"),
				usage.Ex("sysml -validate -strict model.sysml", "...asking whether it is conforming SysML v2"),
				usage.Ex("sysml -self-check model.sysml", "Apply the SysMLValidation constraints"),
				usage.Ex("sysml -self-check-package Acme::Rules m.sysml", "...plus a rule package's constraints"),
				usage.Ex("sysml -validate=car m.sysml", "Check every assertion about a usage"),
				usage.Ex("sysml -validate-all model.sysml", "...about every usage a package declares"),
				usage.Ex(`sysml -calc "Fall(3, 4)" model.sysml`, "Invoke a calculation"),
				usage.Ex("sysml -analysis shipCost model.sysml", "Run an analysis case"),
				usage.Ex(`sysml -analysis "CostAnalysis ship" model.sysml`, "...on an object as its subject"),
				usage.Ex("sysml -analysis speedCheck model.sysml", "Run a verification case for its verdict"),
				usage.Ex(`sysml -run-query "Heavy root=scope" model.sysml`, "Execute a document query"),
				usage.Ex(`sysml -run-inline-query 'Project(Descendants(Named("Lander")), ("name"))' m.sysml`, "...or a query expression written in place"),
				usage.Ex("sysml -action Drive model.sysml", "Run an action to completion"),
				usage.Ex("sysml -state Mission -advance 10 model.sysml", "Run a state machine for 10 time units"),
				usage.Ex("sysml -action Ping -state Sm -advance 5 m.sysml", "...an action and a machine on one clock"),
				usage.Ex("sysml -schedule explore -action Drive m.sysml", "Run every linearization; table the outcomes"),
				usage.Ex("sysml -satisfy -json model.sysml", "Report the verdicts as JSON"),
			},
			Paragraphs: []string{
				"Check flags may be combined. -validate=<object> checks every " +
					"assertion about an object and the objects it holds: an object " +
					"named, #<id>, or a path such as car.engine. A usage no object " +
					"is held under is instantiated first, as -satisfy creates its " +
					"subjects; a definition still needs -instantiate. " +
					"-self-check applies the OpenSysML SysMLValidation constraints to " +
					"each reflectively classified element; underived reflective features " +
					"are reported as unevaluated, not as violations. " +
					"-self-check-package adds the constraint defs of a package the loaded " +
					"files declare to the same walk, as -self-check-package " +
					"Acme::ModelingRules: a rule is a constraint def whose first in " +
					"parameter is typed by a SysML or KerML metaclass, and it applies to " +
					"every element that metaclass conforms to. " +
					"-requirement and -satisfy report beside each verdict the verdict of " +
					"every verification case verifying the requirement. -analysis takes " +
					"arguments for the case's inputs and an object as its subject, as " +
					"-analysis \"Pkg::Case(3.0) Pkg::part\"; a verification case also " +
					"reports the verdict its body produced. -constraint and -requirement " +
					"take arguments for the element's in parameters and a subject the " +
					"same way, as -requirement \"Pkg::Under(limit = 5) Pkg::part\".",
				"-validate-all checks every assertion, as -validate=<object> does for one " +
					"object, about every usage a package declares, passing over one nothing " +
					"is asserted about, and -validate-all=<name> about the named usage or " +
					"those a named package declares; bare -validate reports diagnostics only.",
			},
		}, {
			Title: "Running actions and state machines",
			Topic: "run",
			Examples: []usage.Example{
				usage.Ex(`sysml -state "Mission rover1" -check-trace trace.jsonl m.sysml`, "Check an observed trace"),
			},
			Paragraphs: []string{
				"-action runs an action to completion and -state a state machine, both " +
					"on one shared clock that -advance runs for the given simulated time " +
					"units; without -advance a state machine takes only its initial " +
					"transition. Either names a definition or usage, or one followed by " +
					"the object to perform it on, as -action \"Drive rover1\".",
				"-check-trace compares an external JSON Lines trace to one untimed " +
					"state machine: an initial observation and then signals with observations " +
					"after each settles. Exit 0 if a model execution matches, 1 if none can " +
					"match, 2 if the input is invalid or the search is inconclusive. " +
					"-check-depth, -check-states and -check-timeout bound the search.",
				"-schedule is the policy every run resolves its choice points under — " +
					"concurrent tokens, overlapping guards, competing transitions: " +
					"declared, reverse (the default), seed:<n> for a reproducible " +
					"pseudo-random order, explore[:runs=N,depth=D] to run every " +
					"linearization within the budget and table the distinct outcomes, " +
					"or replay:<file> to follow a witness file's choice lines move for " +
					"move, then reverse.",
				"Under -schedule explore, -engine check, smt or all, each run creates " +
					"objects of its own before the behaviors start: one per -instantiate, " +
					"which a -state or -action named alone attaches to, and one per " +
					"-action or -state naming a definition or usage to create or a path " +
					"into one such as mission.rover. The declaration is created once per " +
					"run, so machines on sibling parts share it and its connectors.",
				"-jobs is how many runs of one check may go concurrently — the " +
					"linearizations of an exploration, the engines -engine all consults " +
					"— each on a worker of its own over the shared model, and how many " +
					"files of one load are parsed and validated at once; the result is " +
					"the same at any count. By default one per CPU, fewer where the memory " +
					"available leaves less than 512 MiB per worker.",
			},
		}, {
			Title: "Analysis engines",
			Topic: "engines",
			Examples: []usage.Example{
				usage.Ex("sysml -engines", "List engines, kind and status; nothing runs"),
				usage.Ex("sysml -engines -probe", "Also start each external engine once"),
				usage.Ex("sysml -metaclass-graph -o metaclasses.ttl", "Write the metaclass hierarchy as Turtle"),
				usage.Ex("sysml -metamodel-table -o metamodel.json", "Write the metamodel table as JSON"),
				usage.Ex("sysml -engine explore -action Drive m.sysml", "The same as -schedule explore"),
				usage.Ex("sysml -engine all -requirement R m.sysml", "Every engine that covers the question"),
				usage.Ex("sysml -engine run -json -constraint C m.sysml", "One engine; the plan in the report"),
			},
			Paragraphs: []string{
				"Every check is a question put to an analysis engine: run executes the " +
					"model once under -schedule, explore runs every linearization, sweep " +
					"runs the rows of -sweep, and solve puts condition sets to an SMT " +
					"solver. -engine auto (the default) picks the engine of highest " +
					"authority that covers the question and falls back to the next when " +
					"it refuses or covers nothing; -engine <name> puts the question to " +
					"that engine alone, and its refusal is the answer; -engine all puts " +
					"it to every engine that covers it, one after another in name order, " +
					"and composes their answers: a witnessed violation stands over any " +
					"universal claim, and a contradiction is reported as a disagreement " +
					"decided in the interpreter's favor.",
				"Every verdict is followed by its standing: the claim, the strength of " +
					"the evidence — observed (one run), witnessed (a replayed execution), " +
					"bounded (every case within a budget), proved (every case) — and what " +
					"earned it, as `holds (observed: 1 run under reverse)`. A budget the " +
					"engine reached lowers the strength and is named. Under -json each " +
					"check carries the plan and one results[] entry per engine that " +
					"answered, with its engine, claim, strength, bounds and witness.",
				"-engines lists each engine's name, kind (built-in, tool, engine, policy, " +
					"sampler), protocol, authority, the questions it answers and whether " +
					"its process is found, with the manifest entry and resolved command " +
					"of each external one; -probe also starts each external engine once " +
					"and checks its describe against its manifest entry field by field. " +
					"An engine is named run, explore, check, smt, sweep, solve, " +
					"tool:<name> from OPENSYSML_TOOLS, or as an external engine from " +
					"OPENSYSML_ENGINES. -engine explore is -schedule explore; -engine " +
					"check searches every schedule of each -action for a violation, " +
					"deadlock, failure or divergence; -engine smt decides each " +
					"-check-property over every schedule and every value of the action's " +
					"free inputs through an SMT solver; it is verified against z3 only " +
					"and is not covered under cvc5, which leaves some checks undecided.",
			},
		}, {
			Title: "Checking every schedule",
			Topic: "engines",
			Examples: []usage.Example{
				usage.Ex("sysml -engine check -action Go -check-property Safe m.sysml", "Search every schedule for Safe"),
				usage.Ex("sysml -engine check -action Go -check-diverge speed m.sysml", "Is speed schedule-dependent?"),
				usage.Ex("sysml -engine smt -action Go -check-input t -check-property Safe m.sysml", ""),
				usage.Ex("sysml -engine check -action Go -check-witness out m.sysml", "A witness file per finding"),
			},
			Paragraphs: []string{
				"-check-property evaluates a constraint or requirement at every stable " +
					"state of the action, on the performing object when there is one, " +
					"and reports a schedule at which it is false. -check-diverge reports " +
					"a feature sensitive when schedules leave it with different final " +
					"values — check searching the schedules, smt asking the solver for " +
					"two that end it apart — named as x, step.out for a performed node's " +
					"output or this.level for the performing object's (not covered under " +
					"smt); a name nothing holds is refused, and without it every " +
					"attribute of the action and of its performing object is checked, " +
					"the action's own when it has none.",
				"Under smt every input the model leaves unbound is free and every bound " +
					"one is pinned; -check-input leaves a bound feature free in its " +
					"declared domain, and a name that is not a feature the action reads " +
					"is refused. -check-assume assumes a constraint or requirement over " +
					"the initial state; a set no initial state satisfies is reported not " +
					"covered, never proved.",
				"-check-witness writes a file for each violation and each divergent " +
					"value — the inputs the solver chose, the schedule's choices, a blank " +
					"line, then the run's trace — which -schedule replay:<file> and " +
					"%replay follow. A bound is named when it is hit: -check-depth is the " +
					"most moves one schedule may make before the search backtracks, or " +
					"the moves smt unrolls the action to; -check-states the most distinct " +
					"states the search may visit, the same figure -engine all gives an " +
					"exploration as its runs; -check-unroll the most iterations of one " +
					"loop smt unrolls; -check-timeout the time the plan may run for and " +
					"the time each solver query may take in place of " +
					"OPENSYSML_SMT_TIMEOUT — a search it stops is reported incomplete " +
					"with the states and depth reached, not as a verdict.",
			},
		}, {
			Title: "Sweeping and sampling a parameter",
			Topic: "run",
			Examples: []usage.Example{
				usage.Ex(`sysml -calc Twice -sweep "n=1..8:2" m.sysml`, "One run per range value"),
				usage.Ex(`sysml -analysis C -sweep "m=1..3" -sweep "v=1..2" m.sysml`, "Every combination of the two"),
				usage.Ex(`sysml -analysis C -sweep "m=1..9" -samples 20 -seed 7 m.sysml`, "20 values drawn uniformly"),
				usage.Ex(`sysml -analysis C -sweep "m=1..3" -json m.sysml`, "Report the rows as JSON"),
			},
			Paragraphs: []string{
				"A sweep is orchestration over the ordinary run: each row is one " +
					"-analysis or -calc invocation with the swept parameter bound to " +
					"that row's value and every other argument as given, so nothing " +
					"about how a case executes changes. Name a single -analysis or " +
					"-calc; a parameter the case does not declare, one the invocation " +
					"already binds, a step of zero or one pointing away from the end " +
					"of the range is an error rather than a silent row.",
				"An endpoint and a step carry the syntax and the units an argument " +
					`carries ("mass=0.0 [SI::kg]..9.0 [SI::kg]:3.0 [SI::kg]"), and ` +
					"the end of the range is included where the step lands on it.",
				"The values are produced in the swept parameter's declared type, not " +
					"the literals': a Real parameter swept over 1..4:1 is bound to 1.0, " +
					"2.0, 3.0, 4.0 and an Integer one swept over 1.0..3.0:1.0 to 1, 2, 3, " +
					"while an endpoint or step no Integer parameter can take (:0.5) is " +
					"refused before any run, as is a range over a Boolean, String, " +
					"enumeration or non-scalar parameter. A parameter declaring no type " +
					"takes the range as written, and the table says so.",
				"A range between whole numbers steps by one where no :<step> is written; " +
					"one with a fractional endpoint needs one. A range read as reals takes " +
					"an Integer endpoint or step only where a Real holds it without rounding, " +
					"and steps only where the reals tell its rows apart. Rows come out in the order the " +
					"ranges were given, the first varying slowest, and a run that " +
					"failed is a row carrying its error rather than the end of the " +
					"table.",
				"-samples draws that many values uniformly from each range instead of " +
					"stepping through it — Integers inclusively for a parameter taking " +
					"Integers, reals in [<from>, <to>) for one taking reals — and needs " +
					"-seed: the same seed draws the same table on every platform. " +
					"Uniform is the only distribution " +
					"on offer — the bundled library states no probability " +
					"distributions — so a range must be written <from>..<to> rather " +
					"than as a named distribution.",
			},
		}, {
			Title: "Running an action many times",
			Topic: "run",
			Examples: []usage.Example{
				usage.Ex(`sysml -action Acquire -runs 100 -seed 7 m.sysml`, "100 runs, every feature"),
				usage.Ex(`sysml -action Acquire -runs 100 -seed 7 -observe elapsed m.sysml`, "One observable"),
				usage.Ex(`sysml -action Acquire -seed 7 m.sysml`, "One run, its draws seeded"),
				usage.Ex(`sysml -action Acquire -draws max m.sysml`, "Durations at their max"),
				usage.Ex(`sysml -action A -runs 9 -seed 7 -draws average m.sysml`, "Mean durations"),
				usage.Ex(`sysml -analysis "Mc obj" -runs 100 -seed 7 m.sysml`, "A MonteCarlo analysis case"),
			},
			Paragraphs: []string{
				"-runs runs one -action to completion that many times, each run on a " +
					"fresh context whose modeled randomness — the weighted decisions " +
					"@Probability states and the draws of uniform, uniformInteger, " +
					"triangular and normal — is seeded from a seed of its own derived " +
					"from -seed, so the same seed makes the same table on every platform " +
					"and a run can be replayed alone. -schedule stays the second, " +
					"independent knob: it decides the concurrency choices, which carry " +
					"no probability, in every run alike.",
				"-draws is the third knob, the duration policy: random (the default) " +
					"draws every RandomFunctions call from the seed; min, max and average " +
					"resolve each call to the least, greatest or mean value of its " +
					"distribution instead — the midpoint of a uniform, the mean of a " +
					"triangular — so a run whose only randomness is durations completes " +
					"deterministically and needs no -seed. normal has no least or greatest " +
					"value, so a run that calls it under min or max stops with an error. " +
					"Weighted decisions are not durations: they draw from the seed under " +
					"every policy, and an unseeded run takes the most probable branch. " +
					"The policy is written into every witness as `draws by <policy>`, " +
					"and -schedule replay: follows it.",
				"The table has one row per run, numbered, with each -observe feature " +
					"of the action — `clock` is the simulation time the run completed " +
					"at, never a feature of that name — and without -observe every " +
					"feature the action holds and the clock. Below it each numeric observable is summarised over the " +
					"completed runs: min, mean, max, the nearest-rank p50 and p90, and " +
					"a histogram; a non-numeric one is counted by value. A feature the " +
					"action does not hold is refused.",
				"-runs also runs an -analysis that specializes Simulation::MonteCarlo, " +
					"the OpenSysML library's analysis of repeated runs: each run performs " +
					"the case's steps on a fresh subject, seeded as an action's run is, and " +
					"reads the value the case binds as observed; the table has one row per " +
					"run with that value, and beneath its distribution the case is concluded " +
					"once over the sample — runs, mean, deviation (the sample standard " +
					"deviation) and outOfSpec (the runs in which a check of the case did not " +
					"hold) bound, and the case's own outputs and checks evaluated over them. " +
					"Each run makes its objects from their declarations, so a subject named " +
					"by `#id` alone is refused. Run once, without -runs, such a case leaves " +
					"its statistics unbound. -observe belongs to an action's runs, not a case's.",
			},
		}, {
			Title: "Conversion",
			Topic: "convert",
			Examples: []usage.Example{
				usage.Ex("sysml model.sysml -convert ttl", "SysML notation to RDF Turtle, on stdout"),
				usage.Ex("sysml model.ttl -convert sysml", "RDF Turtle to SysML notation"),
				usage.Ex("sysml model.sysml -convert ttl -o m.ttl", "Write the conversion to a file"),
				usage.Ex("sysml in.txt -convert ttl -from sysml", "Name the input format explicitly"),
				usage.Ex("sysml flexo://demo/main -convert sysml", "A Flexo branch as notation"),
				usage.Ex("sysml model.sysml -convert ttl -o flexo://demo/main", "Push the graph to the branch"),
				usage.Ex("sysml -stdlib -convert ttl -o flexo://lib/main", "Publish the standard library"),
			},
			Paragraphs: []string{
				"The input format is taken from the file extension (.sysml, .kerml, " +
					".ttl, .json, .fmu) unless -from names it: sysml, kerml, ttl, turtle, " +
					"rdf, api-json, or fmu for a Functional Mock-up Unit to import. " +
					"Converting to the format it is " +
					"already in rewrites the input: notation is reformatted, Turtle " +
					"is normalized.",
				"A SysML v1 model (.xmi, .uml, .mdzip) is refused: it is migrated, " +
					"not converted; see Migration.",
				"Either side may name a Flexo MMS project branch instead of a file: " +
					"http(s)://host[:port][/base]/projects/{project}/branches/{branch}, " +
					"or flexo://{project}/{branch}, both naming the endpoint " +
					"FLEXO_SYSMLV2_URL configures. A branch input is read as its head " +
					"commit's RDF graph; a branch -o takes the -convert ttl or api-json " +
					"graph as the branch's whole model graph, conditional on the branch's " +
					"etag, and refuses a head the sync state says has moved. Both need the " +
					"bearer token in FLEXO_INTEROP_TOKEN and record the head commit " +
					"in the sync state (-sync-state, or <output>.sync.json on a read / " +
					"<model>.sync.json on a push); FLEXO_TIMEOUT bounds one request " +
					"(60s unless set), and a whole-library graph needs minutes.",
				"-stdlib converts the bundled standard library instead — every KerML " +
					"and SysML file as one model, each element under its normative id — " +
					"to a file or to a branch, publishing the library as a project other " +
					"projects type against by id.",
				// Printed rather than restated, so the help cannot drift from what a
				// conversion reports.
				convert.ExperimentalNotice,
				"Every run that converts RDF says so on stderr. " +
					"Saving to .sysml or .kerml is stable.",
			},
		}, {
			Title: "Migration",
			Topic: "convert",
			Examples: []usage.Example{
				usage.Ex("sysml Model.mdzip -migrate sysml -o Model.sysml", "A Cameo project as notation"),
				usage.Ex("sysml Model.mdzip -migrate sysml -o Model.sysml -migration-report Model.report.txt", ""),
				usage.Ex("sysml Model.xmi -migrate ttl -o Model.ttl", "A v1 XMI export as RDF Turtle"),
				usage.Ex("sysml Model.mdzip -migrate sysml -layout Model_mtip.xml", "Views laid out from MTIP"),
				usage.Ex("sysml Model.mdzip -migrate sysml -migration-results runs.json", "Index the tool's results"),
				usage.Ex("sysml Model.sysml -compare-results runs.json", "Then compare with the tool's"),
				usage.Ex("sysml export.xml -from xmi -migrate sysml", "Name the v1 form explicitly"),
			},
			Paragraphs: []string{
				"A SysML v1 model — UML XMI 2.5.1 with the SysML profile applied, an " +
					"Eclipse UML2 .uml file, or a Cameo/MagicDraw .mdzip archive — is " +
					"migrated to SysML v2, not converted: the migration is ledgered, " +
					"not lossless. Every v1 element gets one of three verdicts, mapped " +
					"(written as the v2 construct it corresponds to), approximated " +
					"(written as the nearest v2 construct, with a note saying what " +
					"differs) or unmapped (left behind, with the reason); profile, " +
					"library and notation content nothing refers to is skipped. The " +
					"one-line summary of the verdicts goes to stderr; -migration-report " +
					"writes the element-by-element ledger to a file, JSON when it ends " +
					"in .json in any letter case, text otherwise. -convert refuses a v1 model for this reason.",
				"-from names the v1 form (xmi, uml or mdzip) when the extension does " +
					"not; -migrate writes sysml, kerml, ttl, turtle, rdf or api-json, " +
					"and refuses an input that is not v1, which -convert handles. " +
					"-layout names an MTIP export of the same project, whose diagram " +
					"geometry is written into the migrated views as DiagramLayout " +
					"metadata; -image-base-url resolves the relative <img src> of a " +
					"comment to the server serving it; -migration-results writes the " +
					"simulation tool's run configurations and the result snapshots it " +
					"stored as a JSON sidecar, which -compare-results on the migrated " +
					"model runs against; -strict writes only notation a pinned SysML v2 " +
					"production admits, reporting a construct whose only v2 form is an " +
					"OpenSysML extension as unmapped. The images a document's Image " +
					"blocks carry are written beside -o, so a migration that wrote any " +
					"needs -o a local file path.",
				convert.MigrationNotice,
				"Every run that migrates a v1 model says so on stderr.",
			},
		}, {
			Title: "Native compilation",
			Topic: "compile",
			Examples: []usage.Example{
				usage.Ex("sysml model.sysml -compile Pkg::Fib -o fib", "Compile a calc def to a C executable"),
				usage.Ex("sysml model.sysml -compile Pkg::Fib -target go -o fib", "...via Go"),
				usage.Ex("sysml model.sysml -compile Pkg::Fib -source -o fib.c", "Write the generated source only"),
			},
			Paragraphs: []string{
				"The executable takes the calc's parameters as arguments and prints " +
					"its result; it computes what sysml -calc computes, or fails with " +
					"the same error. Only the scalar subset compiles (Integer, Real, " +
					"Boolean; see docs/project/native-compilation.md).",
			},
		}, {
			Title: "Syncing against a repository",
			Topic: "sync",
			Lead:  []string{"A dry run unless -sync-apply:"},
			Examples: []usage.Example{
				usage.Ex("sysml model.sysml -sync-diff repo.ttl", "Show the change set and exit"),
				usage.Ex("sysml model.sysml -sync-diff repo.ttl -sync-base last-seen.ttl", ""),
				usage.Ex("sysml model.sysml -sync-diff repo.ttl -sync-confirm-deletes", ""),
				usage.Ex("sysml model.sysml -sync-diff repo.ttl -sync-mint-ids -sync-annotate out.sysml", ""),
				usage.Ex("sysml model.sysml -sync-diff http://localhost:8083", "Against the live API; no writes"),
				usage.Ex("sysml model.sysml -sync-apply http://localhost:8083", "Write the change set as a commit"),
			},
			Paragraphs: []string{
				"The diff correlates elements by their effective id — an @ElementId " +
					"annotation, or the encoded qualified name — so a rename, move or " +
					"retype is an update, never a delete plus a create. " +
					"Repository-only elements are reported as deletes but applying " +
					"them needs -sync-confirm-deletes; conflicts — a declared id the " +
					"branch no longer has, or a repository change since the last-seen " +
					"commit — exit 1 and are never resolved silently.",
				"The last-seen commit is tool state in <model>.sync.json (or " +
					"-sync-state), never written into the notation. -sync-apply " +
					"refuses a change set the dry run would have flagged, sends each " +
					"update under its retained id, and records the resulting commit; " +
					"the token comes from " + syncTokenEnv + ".",
				"A model of several projects, each under its own @ProjectRef, syncs " +
					"every project with its own branch: the state keeps one last-seen " +
					"commit per project, and unless every project's changes can be " +
					"applied none is. An edit to an element another project's view " +
					"shows needs a declared @ElementId, may not change which variant is " +
					"selected, and needs -sync-confirm-view-exits when no view would " +
					"show the element any more.",
			},
		}, {
			Title: "Refactoring the model",
			Topic: "refactor",
			Examples: []usage.Example{
				usage.Ex("sysml model.sysml -fix", "apply the fixes analysis knows"),
				usage.Ex("sysml model.sysml -fix -enable-lint missing-doc -dry-run", "as a diff"),
				usage.Ex("sysml model.sysml -extract-definition Vehicle::engine", ""),
				usage.Ex("sysml model.sysml -extract-definition Vehicle::engine=Motor -dry-run", ""),
				usage.Ex("sysml model.sysml -inline-definition Vehicle::Engine", "the inverse"),
				usage.Ex("sysml model.sysml users.sysml -rename Vehicle::Engine=Motor", ""),
			},
			Paragraphs: []string{
				"-extract-definition rewrites part engine : A { … } as part def " +
					"Engine :> A { … } followed by part engine : Engine; and " +
					"-inline-definition is its inverse. -dry-run prints the change " +
					"as a diff and writes nothing.",
				"These rewrite the files named, in place, and touch only the " +
					"text they change: comments, blank lines and indentation stay. " +
					"The refactorings of one run are one edit, written whole or not " +
					"at all, and each is refused, naming the reference, when a " +
					"name anywhere in the files given would reach another element " +
					"than it does, or when the rewritten model would have an error " +
					"the original had not.",
				"-fix applies the fix of every diagnostic that has one to apply " +
					"unprompted, its preferred fix or its only one, and analyzes " +
					"again until a round fixes nothing: a file that did not parse " +
					"is analyzed further once it does. A naming-convention finding " +
					"is fixed by -rename, since its fix reaches other files.",
			},
		}, {
			Title: "Rendering a view",
			Topic: "render",
			Examples: []usage.Example{
				usage.Ex("sysml model.sysml -render Views::vehicleView", "ASCII text at a terminal"),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form markdown", ""),
				usage.Ex("sysml model.sysml -render Views::vehicleView -o view.mmd", ""),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form dot", ""),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form mermaid -render-palette okabe-ito", ""),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form dot -render-unplaced strip", "unpositioned nodes in a strip below"),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form mermaid -render-style cameo", "drawn in Mermaid's Cameo approximation"),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form dot -render-style cameo", "drawn as Cameo draws it"),
				usage.Ex("sysml model.sysml -render Views::loopView -render-form dot -render-ports full", "every port of every part, typed"),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form dot -render-lines ortho", "edges as axis-parallel segments"),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form plantuml -o view.puml", ""),
				usage.Ex("sysml model.sysml -render Views::vehicleView -render-form d2 -o view.d2", ""),
				usage.Ex("sysml model.sysml -render Views::partsTable -render-form csv -o parts.csv", ""),
				usage.Ex("sysml types.sysml model.sysml -render Views::vehicleView", "several files, loaded as one model"),
				usage.Ex("sysml model.sysml -render-all rendered", ""),
			},
			Paragraphs: []string{
				"The rendering is the one the view's render member states, and a " +
					"containment tree where it states none. It is tool-defined " +
					"output: SysML v2 specifies the notation, not how a tool draws " +
					"it. Notices — an empty view, an element the rendering cannot " +
					"represent — go on stderr. Every file named is loaded as one " +
					"model, so a view may expose elements a sibling file declares. " +
					"-render-form names the form written — text, mermaid, markdown, dot, " +
					"plantuml, d2, drawio, csv or tsv; by default -render writes text on a terminal and the " +
					"kind's machine form into a file or a pipe — the extension of -o selects no form — and " +
					"-render-all writes each kind's machine form, one file per view named " +
					"by its qualified name with :: as . and every byte unsafe in a filename " +
					"(/, \\, :, ., %, control characters, what Windows reserves) as %XX; " +
					"a name past 255 bytes is cut and tagged ~ and a hash of the whole. " +
					"A graph-shaped rendering defaults to Mermaid. DOT writes tree, " +
					"interconnection, state, action, case, mixed, requirement, definition and " +
					"package renderings; PlantUML writes those kinds and sequence. D2 writes " +
					"tree, interconnection, state, action, sequence, requirement, definition " +
					"and package renderings; case and mixed renderings refuse D2 with a typed " +
					"error. drawio writes the kinds DOT writes as an uncompressed diagrams.net file that " +
					"draw.io desktop, diagrams.net and the VS Code draw.io extension open and edit; a view " +
					"that states no layout is laid out there in layers by Graphviz's dot (OPENSYSML_DOT, " +
					"else PATH), and without one sits on a grid until Arrange › Layout, or the drawio " +
					"command line's --normalize --layout '[{\"layout\":\"elkLayered\"}]', arranges it. " +
					"Table and matrix renderings refuse graph forms with a typed error. Neither " +
					"Graphviz, PlantUML, D2 nor draw.io is needed to write graph forms. A table or matrix is " +
					"written as a " +
					"Markdown table by default, and as comma- or tab-separated values with " +
					"-render-form csv or tsv: a header record of the columns, then a record " +
					"per row, quoted as RFC 4180 quotes a field. DOT defaults to Blueprint with the semantic Okabe–Ito palette. " +
					"-render-style selects Blueprint, Editorial, Pilot or Cameo for DOT, and Pilot or Cameo for Mermaid. " +
					"-render-palette selects a separate palette (" + view.PaletteNames() + "). " +
					"OPENSYSML_RENDER_STYLE and OPENSYSML_RENDER_PALETTE set CLI defaults; explicit flags override them. " +
					"Use -render-style pilot -render-palette none for the previous DOT default. An interconnection or mixed rendering draws on " +
					"each part the ports its interconnection edges end at, each a small " +
					"square on the part's border " +
					"named beside it; -render-ports full draws every port a part has, " +
					"labelled name : Type. -render-lines routes the edges of the DOT and " +
					"PlantUML forms: splines (default), each engine's curved routing, ortho, " +
					"axis-parallel segments, or polyline, straight segments, as the Pilot " +
					"visualizer's ORTHOLINE and POLYLINE styles do; Mermaid and D2 note the " +
					"routing. Under ortho the DOT form lays the drawing out itself, with " +
					"Graphviz's dot (OPENSYSML_DOT, else PATH) or on a grid, and routes every " +
					"edge to its port, writing a positioned graph for neato -n2 to draw. " +
					"-render-direction names the direction a graph-shaped form flows in: TB, LR, " +
					"RL or BT. " +
					"A DiagramLayout Style on a member colours it over " +
					"either look, and a Note is drawn beside the member it is about. " +
					"A view whose members carry DiagramLayout positions draws the placed " +
					"members and the edges between them in every graph form, and leaves a " +
					"member with no position undrawn: the DOT form pins each at its stated " +
					"place, so nothing lands on a positioned box, while Mermaid, PlantUML and D2 " +
					"lay the same members out themselves and drawio puts them on a grid for draw.io to arrange. -render-unplaced strip draws the " +
					"unplaced members too, in rows in a strip below a DOT drawing. " +
					"The same setting shapes the diagrams of -render-document and " +
					"-render-documents.",
			},
		}, {
			Title: "Listing documents and views",
			Topic: "documents",
			Examples: []usage.Example{
				usage.Ex("sysml model.sysml -list documents", "the names -render-document reads"),
				usage.Ex("sysml model.sysml -list views", "the names -render reads, with their kinds"),
				usage.Ex("sysml model.sysml -list diagrams -list-kind state,action", ""),
				usage.Ex("sysml model.sysml -list all -list-form json", ""),
			},
			Paragraphs: []string{
				"-list documents lists the document definitions the loaded model declares, " +
					"-list views its views with the rendering kind each states, a view whose kind " +
					"this build does not produce marked unsupported with the reason, -list diagrams " +
					"the graph-shaped views — tree, interconnection, state, action, case, mixed, " +
					"sequence, requirement, definition and package, the kinds a document draws as " +
					"a diagram — -list pseudo-views the pseudo-views a document declaring no view " +
					"is rendered through, and -list all the documents followed by the views. " +
					"Each name is the qualified name as the notation writes it, every segment " +
					"quoted that needs it and a line break escaped as \\n, so it is passed back " +
					"unchanged to -render-document or -render.",
				"-list-kind keeps the views of the comma-separated kinds it names. -list-form " +
					"text (default) writes one aligned line per item; tsv writes a header record " +
					"category, kind, supported, file, line, name and reason, then a record per item; " +
					"json writes an array of objects with those fields, each omitted when empty. " +
					"file is the path the declaration was loaded from and line its 1-based line. " +
					"A model declaring nothing to list writes nothing.",
			},
		}, {
			Title: "Rendering a document",
			Topic: "documents",
			Examples: []usage.Example{
				usage.Ex("sysml model.sysml -render-document Reports::MassReport", "Markdown on stdout"),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -o report.md", ""),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -doc-form pdf -o report.pdf", ""),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -doc-form html -o report.html", ""),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -doc-form asciidoc -o report.adoc", ""),
				usage.Ex("sysml model.sysml -render-documents rendered", "every document, linked"),
				usage.Ex("sysml model.sysml -render-documents site -doc-form html -html-css theme.css", ""),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -doc-form html -html-theme report -o report.html", "a bundled theme"),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -doc-form html -html-mermaid cdn -o report.html", "diagrams drawn in the browser"),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -doc-form html -html-math cdn -o report.html", "formulas typeset in the browser"),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -diagram-form dot -o report.md", "diagrams as Graphviz DOT"),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -diagram-form plantuml -o report.md", "diagrams as PlantUML"),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -diagram-form d2 -o report.md", "diagrams as D2"),
				usage.Ex("sysml model.sysml -render-document Reports::MassReport -doc-form pdf "+
					"-pdf-engine pandoc -doc-title-page -doc-toc -doc-number-sections -o report.pdf", ""),
				usage.Ex("sysml -html-default-css -o sysml-document.css", "the default stylesheet"),
				usage.Ex("sysml -html-default-css -html-theme modern -o modern.css", "a theme's full sheet"),
			},
			Paragraphs: []string{
				"A document is a part def specializing DocumentQueries::Document. Its " +
					"queries are bound in the model and run against it, and the " +
					"result is written as CommonMark-compatible Markdown. Its diagram " +
					"blocks are chosen per diagram: a view some DiagramLayout::Layout or Route " +
					"positions is drawn by Graphviz where it states, as inline SVG when dot " +
					"is installed and as a dot fence otherwise, and every other graph-shaped " +
					"view is Mermaid source; with Graphviz absent a positioned view falls " +
					"back to Mermaid under a notice saying so. -diagram-form mermaid, dot, " +
					"plantuml or d2 writes every graph-shaped one in that form instead, in " +
					"Markdown and HTML alike, while a table or matrix view stays a table. D2 " +
					"writes tree, interconnection, state, action, sequence, requirement, " +
					"definition and package renderings, and refuses case and mixed diagrams. Neither " +
					"Graphviz, PlantUML nor D2 is needed to write a fence.",
				"-doc-form html writes semantic HTML instead, carrying each element's " +
					"identity and kind, styled by a stylesheet in a cascade layer your " +
					"own CSS overrides without !important.",
				"-doc-form pdf lays that HTML out with a print stylesheet through an " +
					"external converter named by -pdf-engine — weasyprint (default) or " +
					"prince, or pandoc, which reads the Markdown instead — run as " +
					"a subprocess, never linked in; diagrams are pre-rendered to SVG " +
					"with mermaid-cli (mmdc). -html-theme, -html-css and " +
					"-html-no-default-css style the PDF as they style the page. None of " +
					"these tools is needed until PDF output is asked for; " +
					"scripts/download-doc-pdf-toolchain.sh provisions pinned copies.",
				"HTML output needs nothing external and loads nothing by default: -html-theme " +
					"picks one of the bundled looks (default, acm, ieee, modern, nasa, print, report; " +
					"acm, ieee and nasa follow those bodies' manuscript conventions), -html-css adds " +
					"your own stylesheets, -html-no-default-css drops the default one, " +
					"-html-fragment writes the document element alone to embed in a " +
					"page of yours, and -html-default-css writes the default sheet out " +
					"— or, with -html-theme, a theme's whole sheet — to start from. -html-mermaid " +
					"cdn has the page load a pinned Mermaid release from jsDelivr so a " +
					"browser draws the Mermaid diagrams, or names a URL of your own to load it from.",
				"Mathematics is LaTeX: a Span styled math is an inline formula, a Formula " +
					"block a display one. Markdown writes them between $ and $$ delimiters, HTML " +
					"in \\( \\) and \\[ \\] inside sysml-math elements, left as source until " +
					"-html-math cdn has the page load a pinned MathJax release from jsDelivr, or " +
					"a URL of your own; PDF typesets them with KaTeX (katex) as it pre-renders " +
					"diagrams with mermaid-cli.",
			},
		}, {
			Title: "Flag order",
			Topic: "general",
			Paragraphs: []string{
				"Flags may be written before or after the model they apply to. A file " +
					"named like a flag is read as a file after --, which ends the " +
					"flags: sysml -trace -- -m.sysml",
			},
		}, {
			Title: "Reading from standard input",
			Topic: "general",
			Examples: []usage.Example{
				usage.Ex("cat model.sysml | sysml -validate -", "A lone - names standard input"),
				usage.Ex("cat model.sysml | sysml - -convert ttl -from sysml", ""),
			},
			Paragraphs: []string{
				"What was read from standard input is called <stdin> in diagnostics, " +
					"and a file really named \"-\" is read by naming it ./- instead.",
			},
		}, {
			Title: "Profiling a run",
			Topic: "general",
			Examples: []usage.Example{
				usage.Ex("sysml -validate -memstats model.sysml", "Report what the run cost, on stderr"),
				usage.Ex("sysml -validate -memprofile heap.out model.sysml", "Write a heap profile for go tool pprof"),
				usage.Ex("sysml -validate -cpuprofile cpu.out model.sysml", "Write a CPU profile for go tool pprof"),
			},
		}, {
			Title: "Exit status",
			Topic: "general",
			Lead:  []string{"Every run that is not a prompt exits:"},
			Items: []usage.Item{
				usage.Entry("0", "It did what was asked."),
				usage.Entry("1", "The model answered false for a check."),
				usage.Entry("2", "What was asked could not be carried out at all — an unreadable "+
					"file, a model that did not analyse cleanly, an unresolved name, a "+
					"failed conversion, or an inconclusive -check-trace search."),
				usage.Entry("3", "Part of what was asked was carried out: a -render-documents set "+
					"in which some document could not be rendered. The others were "+
					"written, a page stating the error stands in for each that was not, "+
					"and each failure is reported with the document's qualified name. "+
					"Or a -migrate that wrote the output and report but nothing of the "+
					"model, none of its elements being mapped or approximated."),
				usage.Entry("130, 143", "SIGINT or SIGTERM ended the run, at a prompt too: the command "+
					"under way was stopped and the external engines it started were "+
					"ended with their children first. A command that has not ended "+
					"5 seconds after the signal is left, and every engine still running "+
					"is ended with its children. On Windows a console close, a logoff "+
					"or a shutdown, which arrive as SIGTERM, waits 2 seconds instead. "+
					"A second signal exits at once and leaves them running."),
			},
		}, {
			Title: "Output streams",
			Topic: "general",
			Paragraphs: []string{
				"What was asked for is reported on stdout and what went wrong on " +
					"stderr, prefixed \"sysml: \" unless it locates a finding in the " +
					"source.",
			},
		}, {
			Title:      "Environment",
			ManOnly:    true,
			Items:      append(append(append(usage.BudgetEnvironment(), usage.LoadJobsEnvironment()...), usage.ToolEnvironment()...), append(referenceEnvironment(), solverEnvironment()...)...),
			Paragraphs: []string{usage.LegacyPrefixNote, usage.BudgetScopeNote},
		}, {
			Title:   "Files",
			ManOnly: true,
			Items: []usage.Item{
				usage.Entry("$XDG_STATE_HOME/sysml/history", "Prompt history, when XDG_STATE_HOME is set and writable."),
				usage.Entry("~/.sysml_history", "Prompt history otherwise. When neither can be written the history is kept for the session only."),
			},
		}, {
			Title:   "Reporting bugs",
			ManOnly: true,
			Paragraphs: []string{
				"Report bugs at https://github.com/Open-MBEE/OpenSysML/issues.",
			},
		}},
		SeeAlso: []string{"sysml-lsp(1)", "sysml-grpc(1)", "https://github.com/Open-MBEE/OpenSysML"},
	})
}

// referenceEnvironment describes the variable the reference flags read, in a build that has them.
func referenceEnvironment() []usage.Item {
	if !referenceFeature.linked {
		return nil
	}
	return []usage.Item{
		usage.Entry("OPENSYSML_REFERENCE_REMOTE", "Set to 1 or true to let -reference-release name a SysML v2 / KerML release other than the bundled one: it is downloaded by its tag from the pilot implementation repository on GitHub and cached under the user cache directory. Unset, only the bundled release is answered and no network is used."),
	}
}

// solverEnvironment describes the variables of the solving
// extension, which the solver commands and the smt engine read.
func solverEnvironment() []usage.Item {
	return []usage.Item{
		usage.Entry("OPENSYSML_SMT", "Executable the %check, %explain, %solve, %configure and %optimize commands drive as their SMT solver, speaking SMT-LIB2 on standard input. Unset looks for z3, then cvc5, on PATH. The smt engine (-engine smt) reads it too, and is verified against z3 only: it is not covered under cvc5."),
		usage.Entry("OPENSYSML_SMT_DIALECT", "How the solver is started to read SMT-LIB2 from standard input: z3, cvc5, or stdin for an executable that needs no arguments. Unset, an executable whose name contains z3 or cvc5 is started as that solver and any other with no arguments; another value is refused."),
		usage.Entry("OPENSYSML_SMT_TIMEOUT", "How long one solver query may take, as a Go duration. Default 10s, after which the verdict is unknown; a check's -check-timeout takes its place for the smt engine's queries."),
		usage.Entry("OPENSYSML_SMT_CORE_BUDGET", "How long %explain may spend reducing an unsat core to a minimal one, as a Go duration. Default 30s."),
		usage.Entry("OPENSYSML_SMT_MAX_CONFIGURATIONS", "How many variant selections %configure ... all may report before saying the enumeration was cut short. Default 32."),
	}
}

// registerFlags declares the command's flags on fs; each flag's group and
// placeholder live in optionGroups, and a flag missing there fails the tests.
func registerFlags(fs *flag.FlagSet) {
	const helpUsage = "Show the short help and exit; -help=<topic> shows the options and notes of one topic it lists, -help=all every one"
	fs.Var(&helpAsked, "help", helpUsage)
	fs.Var(&helpAsked, "h", helpUsage)
	fs.BoolVar(&showVersion, "version", false, versionHelp)
	fs.BoolVar(&showVersion, "v", false, versionHelp)
	fs.BoolVar(&showMan, "man", false, "Write this command's manual page, in roff, to stdout and exit")

	fs.Var(&evalExprs, "eval", "Evaluate this expression, against the model when one is loaded, and exit (repeatable)")
	fs.Var(&evalExprs, "e", "Evaluate this expression, against the model when one is loaded, and exit (repeatable)")
	fs.StringVar(&queryText, "query", "", "Evaluate this OSLC Query text against the model and exit")

	fs.Var(&explainCodes, "explain", "Explain a diagnostic code: what it means, how to resolve it and the clause or constraint behind it; bare, list every code with a one-line summary; a code may also follow the flag (repeatable)")
	fs.Var(&modelChecks.validate, "validate", "Report the model's diagnostics and exit, nonzero on an error; -validate=<object> checks instead every assertion about that object, instantiating a usage no object is held under (repeatable)")
	fs.Var(&disabledLints, "disable-lint", "Leave this lint out of the model's diagnostics: undeclared-signal, deferred-keeper-unmarked, rounded-real-literal, unused-definition, missing-doc, naming-convention, empty-enum, untyped-usage, unused-parameter, redefinition-outside-inheritance or unit-precedence, comma-separated or repeated")
	fs.Var(&enabledLints, "enable-lint", "Report this opt-in lint, off by default, in the model's diagnostics: rounded-real-literal, unused-definition, missing-doc, naming-convention, empty-enum, untyped-usage, unused-parameter, redefinition-outside-inheritance or unit-precedence, comma-separated or repeated; -disable-lint wins")
	fs.Var(&libraryRoots, "library-root", "Look for the installed projects a loaded file's project uses under this directory too, besides the well-known ones in the project (.sysand/lib); separated as PATH is or repeated, added to OPENSYSML_LIBRARY_ROOTS")
	fs.BoolVar(&noRecordCache, "no-record-cache", false, "Parse every file loaded and hold it loaded, reading no interface record from the record cache and writing none; default off, or OPENSYSML_RECORD_CACHE=0")
	fs.BoolVar(&strictMode, "strict", false, "Judge the model as conforming SysML v2: notation no pinned production admits is an error, not a warning; a SysML v1 migration writes none of it and refers to no OpenSysML library")
	fs.Var(&modelChecks.constraints, "constraint", "Evaluate this constraint and exit, with arguments for its in parameters and an object as its subject, as -constraint \"Pkg::Fits(3.0) Pkg::part\" (repeatable)")
	fs.BoolVar(&modelChecks.selfCheck, "self-check", false, "Apply the SysMLValidation constraints to every reflectively classified model element and exit")
	fs.Var(&modelChecks.selfCheckPackages, "self-check-package", "Apply this package's constraint defs with the SysMLValidation ones, as -self-check-package Acme::ModelingRules; implies -self-check (repeatable)")
	fs.Var(&modelChecks.requirements, "requirement", "Evaluate this requirement, and every verification case verifying it, and exit; takes arguments and a subject as -constraint does (repeatable)")
	fs.Var(&modelChecks.satisfy, "satisfy", "Evaluate every satisfaction assertion, or with -satisfy=<name> those the named element states, and exit (repeatable)")
	fs.Var(&modelChecks.evalAll, "eval-all", "Evaluate every attribute value the model states, under each definition and usage holding it, or with -eval-all=<name> those under the named element, and exit: a value whose inputs nothing binds is reported undetermined, one that cannot be evaluated fails the run (repeatable)")
	fs.Var(&modelChecks.calcs, "calc", "Invoke this calculation and report its result, as -calc \"Fall(3, 4)\" (repeatable)")
	fs.Var(&modelChecks.analyses, "analysis", "Run this analysis or verification case and report its outputs and verdict, as -analysis \"Pkg::Case(3.0) Pkg::part\" (repeatable)")
	fs.Var(&modelChecks.toolDryRuns, "tool-dry-run", "Show what the external tool the case's or action's ToolExecution names would be given — manifest, executable, argv, environment, standard input and reply mapping — without starting it, and discards what the run did; repeatable")
	fs.Var(&modelChecks.records, "record-run", "Run this analysis case as -analysis does and record the run into the model as AnalysisRecords elements, one record per -sweep value or -runs run (repeatable)")
	fs.StringVar(&modelChecks.recordInto, "record-into", "", "Record -record-run runs into this package instead of a Records package beside the case's")
	fs.Var(queryFlag{queries: &modelChecks.queries}, "run-query", "Execute this document query and report its rows, as -run-query \"Heavy root=telescope\" (repeatable)")
	fs.Var(queryFlag{queries: &modelChecks.queries, inline: true}, "run-inline-query", "Execute this query expression — the body of a document query, written in place — and report its rows, as -run-inline-query 'Project(WhereType(Descendants(Named(\"Vehicles\")), \"PartUsage\"), (\"name\", \"mass\"))' (repeatable)")
	fs.StringVar(&asViewPath, "as-view", "", "Write the answer of each -run-query, -run-inline-query or -query into this file as a QVTSView::QueryResult view, or with - print it in place of the rows: the selected elements exposed, or a path or model error's frontier and finding elements, with the query, source, outcome and provenance")
	fs.Var(&modelChecks.instantiate, "instantiate", "Create an object of this definition or usage before the checks, so a verdict is about it (repeatable)")
	fs.BoolVar(&modelChecks.jsonOut, "json", false, "Report checks as one JSON document rather than as lines")
	fs.StringVar(&modelChecks.format, "format", "", "Report checks as text, json, sarif or junit; json is -json, and sarif (SARIF 2.1.0) and junit (JUnit XML) carry -validate's diagnostics to a CI service")
	fs.StringVar(&modelChecks.baseline, "baseline", "", "A JSON report (as -validate -json -o wrote) whose diagnostics are known: a finding with the same code, file and message is suppressed, whatever its line")
	fs.BoolVar(&modelChecks.warningsAsErrors, "warnings-as-errors", false, "Exit nonzero on a warning as on an error; the report keeps the warning's severity")

	fs.Var(&modelChecks.actions, "action", "Run this action to completion, as -action \"Drive rover1\" to run it on an object (repeatable)")
	fs.Var(&modelChecks.states, "state", "Run this state machine, as -state \"Mission rover1\" to run it on an object (repeatable)")
	fs.StringVar(&modelChecks.checkTrace, checkTraceFlag, "", "Check a recorded JSON Lines trace against one untimed machine named with -state; compare observations after each signal settles")
	fs.Var(&modelChecks.advance, "advance", "Simulated time units to run the -action and -state behaviors for, on one shared clock; without it a state machine takes only its initial transition under every schedule and engine")
	fs.Var(&schedule, "schedule", "Policy every run resolves its choice points under: declared, reverse (default), seed:<n>, explore[:runs=N,depth=D] or replay:<file>")
	fs.Var(&modelChecks.seed, "seed", "Seed the model's own draws — weighted decisions, random functions — and those of -samples and -runs; the same seed draws the same run or table")
	fs.Var(&modelChecks.draws, "draws", "How every run resolves the draws of RandomFunctions: random (default) draws from -seed; min, max and average take each call's least, greatest or mean value and need no seed; weighted decisions draw from -seed whatever the policy")
	fs.Var(&modelChecks.clockStep, "clock-step", "The step, in seconds, the clock of every run ticks by: a wait comes due at the first multiple of it not before the wait ends; 0 (default) is a continuous clock. With -compare-results, replaces every configuration's stepSize")
	fs.Var(&modelChecks.runs, "runs", "Run the -action, or the Simulation::MonteCarlo -analysis, this many times, each run seeded from -seed, and table the -observe features or the case's observed value; needs -seed unless -draws is min, max or average")
	fs.Var(&modelChecks.observe, "observe", "Report this feature of the -runs action, or clock for the time it completed at; default every feature it holds and the clock. With -compare-results, the stored observable to compare, or <observable>=<feature> to read it from another feature of the run (repeatable)")
	fs.Var(&modelChecks.sweeps, "sweep", "Run the -analysis or -calc once per value of this range, as -sweep \"n=1..8:2\"; several ranges run their cartesian product (repeatable)")
	fs.Var(&modelChecks.samples, "samples", "Draw this many values uniformly from each -sweep range instead of stepping through it; needs -seed")
	fs.Var(&jobsFlag, "jobs", "Runs of one check that may go concurrently, each on a worker of its own, and files of one load that are parsed and validated at once; the result is the same at any count. Default OPENSYSML_JOBS, else one per CPU, fewer where the memory available leaves less than 512 MiB per worker")

	fs.BoolVar(&metamodelTable, "metamodel-table", false, "Write the pinned pilot metamodel's table as JSON — every metaclass with its parents and the qualified name the bundled reflective library declares it under, every property with its defining class, kind, range, bounds and flags, every enumeration with its qualified name, and the pilot tag, commit and metamodel date — to stdout or -o, without a model, and exit")
	fs.BoolVar(&metaclassGraph, "metaclass-graph", false, "Write the SysML metaclass hierarchy of the pinned pilot metamodel as Turtle (rdfs:Class, rdfs:subClassOf, sysx:abstract) to stdout or -o, without a model, and exit")
	fs.BoolVar(&listEngines, "engines", false, "List the analysis engines this build knows and their status, spawning nothing, and exit")
	fs.BoolVar(&probeEngines, "probe", false, "With -engines, also start each external engine once and report the outcome as its status")
	fs.Var(&engine, "engine", "Analysis engine every check is put to: auto (default), all, or one by name — run, explore, check, smt, sweep, solve, tool:<name> or an external engine")

	fs.Var(&modelChecks.checker.properties, "check-property", "Evaluate this constraint or requirement at every stable state of the action and report a schedule at which it is false (repeatable)")
	fs.Var(&modelChecks.checker.diverge, "check-diverge", "Report this feature sensitive when schedules leave it with different final values, as x, step.out or this.level; default every attribute (repeatable)")
	fs.Var(&modelChecks.checker.inputs, "check-input", "Under smt, leave this feature of the action free in its declared domain although the model binds it (repeatable)")
	fs.Var(&modelChecks.checker.assume, "check-assume", "Under smt, assume this constraint or requirement over the initial state of the action (repeatable)")
	fs.StringVar(&modelChecks.checker.witness, "check-witness", "", "Write a witness file for each violation and each divergent value to this directory, for -schedule replay:<file> and %replay to follow")
	modelChecks.checker.depth.flag, modelChecks.checker.states.flag, modelChecks.checker.unroll.flag = checkDepthFlag, checkStatesFlag, checkUnrollFlag
	fs.Var(&modelChecks.checker.depth, checkDepthFlag, "The most moves one schedule may make before the search backtracks, or the moves smt unrolls the action to (default 10000 for check, 40 for smt, 512 for -check-trace)")
	fs.Var(&modelChecks.checker.states, checkStatesFlag, "Under check, the most distinct states the search may visit (default 1000000); with -check-trace, the most state visits (default 10000)")
	fs.Var(&modelChecks.checker.unroll, checkUnrollFlag, "Under smt, the most iterations of one loop the solver unrolls before it stops (default 4)")
	fs.Var(&modelChecks.checker.timeout, "check-timeout", "The time the check plan may run for, as 30s or 2m, and each smt query may take in place of OPENSYSML_SMT_TIMEOUT; -check-trace search defaults to 30s")

	fs.StringVar(&bundleDir, "bundle", "", "Write this project directory as a project interchange archive (KerML 1.0 §10.3), to -o or to <name>-<version>.kpar; the archive is the same bytes on every run")
	fs.StringVar(&unbundleFile, "unbundle", "", "Write this project interchange archive (.kpar) out as a project directory, to -o or to <name>-<version>, which must be new or empty")
	fs.StringVar(&convertFormat, "convert", "", convertUsage())
	fs.StringVar(&libraryReferencesPath, "library-references", "", "With -convert api-json, write the referenced standard-library name table to this JSON side file; the element array stays unchanged")
	fs.BoolVar(&includeLibraryStubs, "include-library-stubs", false, "With -convert api-json, restore pre-0.11.0 ownerless library stubs for legacy readers (default off)")
	fs.BoolVar(&inheritedMembers, "inherited-members", false, "With -convert api-json, also write on every Namespace and Type the derived lists that repeat its inherited and imported members (membership, member, inheritedMembership, importedMembership, featureMembership, feature, inheritedFeature); off, an element carries its owned structure (default off)")
	fs.Var(&unitSystem, "unit-system", "Report every computed quantity in one unit system, `si` or `us-customary`: sums, products, quotients and powers are reported in the system's unit for their dimension, where the default leaves a sum in its left operand's unit and reduces the others to coherent SI units. Only the report changes: the model evaluates as without the flag, so no value read bare and no verdict depends on it. Under us-customary a result is reported in the US customary unit preferred for its quantity kind (ft, lb, lbf, ft², ft/s, lbf/in² and the like; a declared EnergyValue or MomentOfForceValue decides between ft⋅lbf and lbf⋅ft) and in the coherent SI unit where there is none. Literals keep the unit they are written in, and ConvertQuantity still chooses a unit for one result")
	fs.BoolVar(&includeImplied, "include-implied", false, "With -convert ttl or api-json of a model in the notation, include the model's implied relationships (KerML 8.3.2.1): each implied specialization, redefinition, type featuring and binding connector is written as an element stating isImplied, with the elements held for it, and every element states isImpliedIncluded. With -o naming a file, a provenance record is written beside it as <output>.prov.ttl: a PROV-O document naming, for each included relationship, the semantic constraint that requires it, its specification and the constrained element, bound to the output by digest; a later conversion to that file without the option removes the record unless the output is still the model it describes; output to stdout gets a notice instead. With -convert sysml or kerml they are left out, which a notice says: the notation has no form for an implied relationship. Not with -interchange, whose document carries no marker to read them back by; -interchange likewise refuses a graph written with this option (default off)")
	fs.Var(&rdfProfile, "rdf-profile", "With -convert ttl, the convention metamodel properties are stated in, `flexo` or `ontology`: flexo states each under its unqualified name (sysml:declaredName), as Flexo's SysML v2 graphs do; ontology states each under the IRI of the metaclass that declares it (sysml:Element_declaredName), as the SysML v2 OWL ontology names it, and moves a statement the ontology has no property for to this tool's extension namespace under the name prefixed flexo_ (sysx:flexo_target). An ontology-profile graph is for OWL tooling: it is written and not read back, so it is refused as input, with -include-implied and as output to a repository branch; the flag, either profile named, is refused on any other target (default flexo)")
	fs.BoolVar(&interchangeForm, "interchange", false, "With -convert api-json, write each element as the normative OMG SysML.json describes it (KerML 10.4): only the properties of its metaclass, every derived one stated (an empty one as [] or null), the inherited members included, and uuid ids for a model in the notation unless -id says otherwise (a graph read from Turtle, API JSON or a repository branch keeps its ids); the mapping's own sysx: keys are left out, a source note (sysx:Note) is not written, and a pseudostate, which the mapping types outside the metamodel as sysx:Pseudostate, is written as the default form writes it, so the document is for exchange, not for reading back as written. A graph read in an external writer's element form gets its derived properties from the statements it carries: one resting on an implied element the graph omits is written empty, and a property the graph owns but does not state stays absent. A property this implementation does not derive stays absent (default off)")
	fs.BoolVar(&refuseUnverifiedImplied, "refuse-unverified-implied", false, "With -convert of a ttl or api-json input that includes implied relationships, refuse the input unless the provenance record beside it, <input>.prov.ttl, vouches for it: the record describes this written model and these implied relationships by digest, and was written against this standard library, these specification versions and by this version of the tool. Without the option such an input whose record is missing or stale is analyzed again, and a warning says why it is not verified and which included elements differ from those the model implies; the output keeps what the input states (default off)")
	fs.BoolVar(&keepLineBreaks, "keep-line-breaks", false, "With -convert sysml or kerml, keep the author's line breaks and fix indentation and spacing only, instead of laying statements out one per line; given, it overrides an .editorconfig's sysml_keep_line_breaks (default off)")
	fs.BoolVar(&formatCheck, "check", false, "With -convert sysml or kerml, write nothing: name each file whose text is not what the conversion would write, and exit 1 if there is one (default off)")
	fs.StringVar(&fromFormat, "from", "", fromUsage())
	fs.Var(&dataImports, "import", "Set the feature values a CSV, TSV, JSON or JSON Lines file assigns, one row per element, before -convert writes the model; an element column names the element and each other column a feature, as `mass [kg]` (repeatable)")
	fs.StringVar(&importAs, "import-as", "values", "What -import makes of each row: values, which sets the features of the element the row names")
	fs.Var(&importMap, "import-map", "Read the -import before it onto elements and features as this JSON mapping file says")
	fs.Var(&importFormat, "import-format", "Read the -import before it as csv, tsv, json or jsonl rather than as its extension says")
	fs.BoolVar(&importDryRun, "import-dry-run", false, "Report the values -import would set, changing and writing nothing")
	fs.BoolVar(&stdlibModel, "stdlib", false, stdlibUsage())
	fs.StringVar(&idForm, "id", "", "With -convert ttl or api-json, how derived element ids are spelled: qualified (default) derives each from its qualified name; uuid mints name-based uuids under each root package, as the library convention does")
	fs.StringVar(&outputPath, "output", "", outputUsage())
	fs.StringVar(&outputPath, "o", "", outputUsage())
	fs.StringVar(&modelChecks.compare, "compare-results", "", "Run every configuration this -migration-results file indexes — or those -action names — with its recorded runs and duration mode, or the -runs and -draws given, seeded from -seed, and table the tool's and OpenSysML's min, mean, p50, p90 and max of each observable with their relative difference")

	fs.StringVar(&renderView, "render", "", "Render this view of the model instead of running it, in the form its render member states; #<kind> renders every file loaded and #<kind>:<element> one element, kind being tree, interconnection, state, action, case, mixed, sequence, table or matrix, without a declared view")
	fs.StringVar(&renderAllDir, "render-all", "", "Render every declared view into this directory")
	fs.StringVar(&importDiagramPath, "import-diagram", "", "Import this diagrams.net (draw.io) file, written by -render-form drawio and edited in draw.io, back into the model: what moved, resized, folded, re-routed, recoloured or re-sized the page becomes DiagramLayout metadata in the view's body, a retyped name renames the element and its references, a retyped note or a picture pointed at another file updates the annotation, all written through the model editor; cells the rendering lacks, a label edited beyond its name, an invalid or conflicting name, an emptied note and a picture source no file under the view's directory carries are reported, never created, deleted or guessed unless -import-structure is given")
	fs.StringVar(&importView, "view", "", "The view -import-diagram imports, when the file has several pages, and the view -import-structure draws a page into that was drawn in draw.io from scratch; default the one page's view")
	fs.BoolVar(&drawioLibrary, "drawio-library", false, "Print the OpenSysML shape library for diagrams.net (draw.io) and exit: save it as a file and open it with File > Open Library; each shape is stamped with its kind, so -import-structure declares a named shape of it whatever its label reads")
	fs.BoolVar(&importStructure, "import-structure", false, "With -import-diagram, let the file author the model as well: a shape drawn in draw.io labelled `«kind» name` or `kind name`, a named shape of the -drawio-library (or a copy of an exported shape retyped to a new name) declares that element in the element it is drawn inside, a line drawn between two elements declares a connection (a transition between states, a succession between actions, or the kind its label states as `«kind» name`), and an element or declared line whose cells were deleted is deleted from the model, never cascading: what the model editor refuses is reported and the rest is imported. Nothing is deleted from a file that does not record the render options this import renders with — one written with -render-depth or by an earlier version — whose missing cells are reported instead. The file is read against the model as it is now, so import a file exported from this model; check the result first with -dry-run")
	fs.BoolVar(&dryRun, "dry-run", false, dryRunUsage())
	fs.StringVar(&graphsSubject, "graphs", "", "Write the lowered graph of this action or state machine, and of every behavior it performs, as the canonical graphs:1 JSON an external analysis engine is sent, to stdout or -output")
	fs.StringVar(&renderForm, "render-form", "", "Form -render, -render-all or -render-run writes: text, mermaid, markdown, dot, plantuml, d2, drawio, csv or tsv (csv and tsv for a table or matrix; svg and svg-animated for -render-run); D2 writes tree, interconnection, state, action, sequence, requirement, definition and package renderings, not case or mixed; drawio writes the graph-shaped kinds but sequence as a diagrams.net file; default for -render: text on a terminal, else the kind's machine form whatever the -o extension; for -render-all: each kind's machine form")
	fs.StringVar(&renderPalette, "render-palette", "", "Palette for -render and -render-all: "+view.PaletteNames()+". Blueprint and Editorial DOT default to semantic Okabe–Ito; none switches the palette off. Set OPENSYSML_RENDER_PALETTE for a persistent CLI preference")
	fs.StringVar(&renderLink, "render-link", "", "Source link template for -render, -render-all, -render-document, -render-documents and -render-run. Placeholders: {file}, {line}, {col}, {qname}, {id}; {file} is the path as loaded (use absolute paths for vscode:// or file:// links)")
	fs.StringVar(&renderStyle, "render-style", "", "Drawing style for -render, -render-all and document diagrams: blueprint (DOT default), editorial (DOT), pilot (Mermaid default and old DOT look) or cameo (DOT and Mermaid). Set OPENSYSML_RENDER_STYLE for a persistent CLI preference")
	fs.StringVar(&renderLines, "render-lines", "", "How the dot or plantuml form of -render or -render-all routes its edges: splines (default), each engine's curved routing, ortho, axis-parallel segments (the dot form laid out with Graphviz's dot, OPENSYSML_DOT else PATH, or on a grid, and routed to its ports for neato -n2 to draw), or polyline, straight segments; the Pilot visualizer's ORTHOLINE and POLYLINE styles. Mermaid and D2 note the routing as not represented")
	fs.StringVar(&renderDirection, "render-direction", "", "Direction a graph-shaped form of -render or -render-all flows in: TB, top to bottom, LR, left to right, RL or BT; unset leaves each kind's default. Mermaid, DOT and D2 draw all four, PlantUML notes RL and BT as not represented, draw.io follows it where Graphviz lays an unplaced view out and otherwise keeps its positions, text and the tables ignore it")
	fs.StringVar(&renderPorts, "render-ports", "", "How much of a part's ports -render or -render-all draws on an interconnection or mixed rendering: minimal (default), the ports its interconnection edges end at and the ports a part usage declares itself, each a small square on the part's border named beside it, or full, every port, labelled name : Type")
	fs.StringVar(&renderShow, "render-show", "", "Optional notation elements -render, -render-all and document diagrams draw besides the default (port symbols, compartments and keywords), comma-separated: parameter-symbols, port-symbols, compartments, edge-labels, keywords, multiplicities, typings, qualifiers, or all; a view's own rendering adds its elements too")
	fs.IntVar(&renderDepth, "render-depth", 0, "How many levels of nested elements -render and -render-all draw below each exposed element of a tree or interconnection rendering, overriding the depth the view states; 0 (default) draws every level the view's own depth allows")
	fs.StringVar(&renderOverlay, "render-overlay", "", "What -render or -render-all draws over a requirement rendering's structure: verdicts runs the verification cases verifying each requirement and colours and labels it by their verdicts; default none, a purely structural drawing")
	fs.StringVar(&renderUnplaced, "render-unplaced", "", "Where a graph form of a view some Layout positions puts the nodes none does: omit (default) leaves them undrawn in every form, strip draws them, in rows below the dot drawing; applies to -render, -render-all and document diagrams")
	fs.StringVar(&renderCompartments, "render-compartments", "", "How a tree rendering of -render, -render-all or a document diagram folds a node's owned members into compartment rows of its box: positioned (default) folds only the members without a Layout of a tree some Layout positions, most folds every owned usage that no Layout, nested definition or package keeps a node (the pilot's COMPMOST), ports folds the port usages with the ports nested under them (COMPTREE)")
	fs.StringVar(&renderRoles, "render-roles", "", "How -render, -render-all or a document diagram draws the actors and subjects of cases: separate (default) draws each role of each case as a node of its own, as the notation does; shared draws the actors, and the subjects, that have the same name and type in several cases as one node associated with each of them")

	fs.StringVar(&renderDoc, "render-document", "", "Compile this document definition, run its queries and write the rendered document")
	fs.StringVar(&listWhat, "list", "", "List the model's documents, views, diagrams (the graph-shaped views), pseudo-views or all of them, by the qualified names -render-document and -render read: documents, views, diagrams, pseudo-views or all")
	fs.StringVar(&listKinds, "list-kind", "", "Comma-separated view kinds -list views, diagrams or all keeps, as state,action")
	fs.StringVar(&listForm, "list-form", "", "Form -list writes: text (default), one aligned line per item, tsv or json")
	fs.StringVar(&renderDocsDir, "render-documents", "", "Render every document definition, linked to one another, into this directory; a document that cannot be rendered gets a page stating why and the run exits 3")
	fs.StringVar(&docForm, "doc-form", "", docFormUsage())
	fs.StringVar(&diagramForm, "diagram-form", "", "Form the documents' graph-shaped diagrams are written in: mermaid, dot, plantuml or d2; D2 writes tree, interconnection, state, action, sequence, requirement, definition and package renderings, not case or mixed; unset, a positioned view is dot and any other mermaid; a table or matrix view is a table either way")
	fs.BoolVar(&docNumberFigures, "doc-number-figures", false, docNumberFiguresUsage())

	fs.BoolVar(&debugMode, "debug", false, "Report every diagnostic over the whole session buffer, with the pass that produced it")
	fs.BoolVar(&quietMode, "quiet", false, "Report errors only, suppressing warnings")
	fs.BoolVar(&traceMode, "trace", false, "Report each execution step: expression evaluation, calc invocation, action tokens, state transitions")
	fs.IntVar(&renderLimit, "render-limit", 0, "The most spans or messages a -render-run rendering draws; 200 by default. A rendering cut short says so in a notice")
	fs.Var(&renderRuns, "render-run", "Render the trace of a run as timeline or sequence into path (`-` is stdout); form comes from -render-form or the path extension")
	fs.BoolVar(&memStats, "memstats", false, "Report on stderr what the run cost: wall time, memory allocated, memory taken from the OS")

	declareFeatureFlags(fs)
}

// helpTopics are the parts -help=<topic> prints, in the order -help lists them.
func helpTopics() []usage.Topic {
	return []usage.Topic{
		{Name: "general", Summary: "Help, evaluation, diagnostics, standard input, exit status"},
		{Name: "check", Summary: "Validation, constraints, requirements, calcs, analyses, queries"},
		{Name: "run", Summary: "Actions and state machines, schedules, sweeps, repeated runs"},
		{Name: "engines", Summary: "Analysis engines; checking every schedule of a behavior"},
		{Name: "convert", Summary: "Conversion between formats, bundles",
			Also: []usage.Aspect{{Flag: "migrate", Text: "SysML v1 migration"}}},
		{Name: "compile", Summary: "Compiling a calc to a native executable"},
		{Name: "render", Summary: "Rendering views as diagrams and tables"},
		{Name: "documents", Summary: "Listing views and documents, rendering documents",
			Also: []usage.Aspect{{Flag: "html-theme", Text: "HTML styling"}}},
		{Name: "sync", Summary: "Syncing a model against a repository"},
		{Name: "refactor", Summary: "Rewriting the model files in place: fixes, rename, extract and inline"},
		{Name: "reference", Summary: "Looking up the SysML v2 and KerML language reference"},
	}
}

// commonOptions are the flags -help lists; the rest are under the topics.
func commonOptions() []usage.Brief {
	return []usage.Brief{
		{Name: "eval", Text: "Evaluate an expression and exit"},
		{Name: "validate", Text: "Report the model's diagnostics and exit"},
		{Name: "explain", Text: "Explain a diagnostic code"},
		{Name: "constraint", Text: "Evaluate a constraint and exit"},
		{Name: "requirement", Text: "Evaluate a requirement and exit"},
		{Name: "analysis", Text: "Run an analysis or verification case"},
		{Name: "action", Text: "Run an action to completion"},
		{Name: "state", Text: "Run a state machine"},
		{Name: "convert", Text: "Convert the model to another format"},
		{Name: "render", Text: "Render a view"},
		{Name: renderDocumentFlag, Text: "Render a document"},
		{Name: "output", Text: "Write the result to a file, not stdout"},
		{Name: "json", Text: "Report the checks as JSON"},
		{Name: "version", Text: versionHelp},
	}
}

// helpFlag is -help: bare it asks for the short help, with =<topic> for one
// topic's options and notes.
type helpFlag struct {
	given bool
	// named is whether a topic was written, which an empty one is too.
	named bool
	topic string
}

func (h *helpFlag) String() string { return h.topic }

// IsBoolFlag makes the topic optional, so the flag alone is accepted.
func (h *helpFlag) IsBoolFlag() bool { return true }

// Set reads every spelling of a boolean as the bare flag did before it took a
// topic (-help=1, -help=0); any other value names a topic.
func (h *helpFlag) Set(value string) error {
	if on, err := strconv.ParseBool(value); err == nil {
		*h = helpFlag{given: on}
		return nil
	}
	*h = helpFlag{given: true, named: true, topic: value}
	return nil
}

// optionGroups lays the flags out by task, each with the placeholder its
// argument is shown as, in the order the help and the man page list them.
func optionGroups() []usage.OptionGroup {
	return []usage.OptionGroup{{
		Title: "General",
		Topic: "general",
		Options: []usage.Option{
			usage.Opt("help", "[=<topic>]", "h"),
			usage.Opt("version", "", "v"),
			usage.Opt("man", ""),
		},
	}, {
		Title: "Evaluating",
		Topic: "general",
		Options: []usage.Option{
			usage.Opt("eval", "<expr>", "e"),
			usage.Opt("query", "<text>"),
		},
	}, {
		Title: "Reading the language reference",
		Topic: "reference",
		Options: []usage.Option{
			usage.Opt("reference-releases", ""),
			usage.Opt("reference-lookup", nameArg),
			usage.Opt("reference-search", "<text>"),
			usage.Opt("reference-release", "<tag>"),
			usage.Opt("reference-limit", "<n>"),
			usage.Opt("reference-form", "text|json"),
		},
	}, {
		Title: "Checking a model",
		Topic: "check",
		Options: []usage.Option{
			usage.Opt("validate", "[=<object>]"),
			usage.Opt("validate-all", "[=<name>]"),
			usage.Opt("explain", "[<code>]"),
			usage.Opt("strict", ""),
			usage.Opt("disable-lint", "<code>"),
			usage.Opt("enable-lint", "<code>"),
			usage.Opt("library-root", "<dir>"),
			usage.Opt("no-record-cache", ""),
			usage.Opt("constraint", nameArg),
			usage.Opt("self-check", ""),
			usage.Opt("self-check-package", "<package>"),
			usage.Opt("requirement", nameArg),
			usage.Opt("satisfy", "[=<name>]"),
			usage.Opt("eval-all", "[=<name>]"),
			usage.Opt(checkTraceFlag, fileArg),
			usage.Opt("calc", callArg),
			usage.Opt("analysis", callArg),
			usage.Opt("tool-dry-run", callArg),
			usage.Opt("record-run", callArg),
			usage.Opt("record-into", "<package>"),
			usage.Opt("run-query", "<query>"),
			usage.Opt("run-inline-query", "<expression>"),
			usage.Opt("as-view", fileArg),
			usage.Opt("instantiate", nameArg),
			usage.Opt("json", ""),
			usage.Opt("format", "<format>"),
			usage.Opt("baseline", "<file>"),
			usage.Opt("warnings-as-errors", ""),
		},
	}, {
		Title: "Running behaviors",
		Topic: "run",
		Options: []usage.Option{
			usage.Opt("action", nameArg),
			usage.Opt("state", nameArg),
			usage.Opt("advance", "<time>"),
			usage.Opt("schedule", "<policy>"),
			usage.Opt("seed", "<n>"),
			usage.Opt("draws", "<policy>"),
			usage.Opt("clock-step", "<seconds>"),
			usage.Opt("runs", "<n>"),
			usage.Opt("observe", featureArg),
			usage.Opt("sweep", "<range>"),
			usage.Opt("samples", "<n>"),
			usage.Opt("jobs", "<n>"),
			usage.Opt("unit-system", "<system>"),
		},
	}, {
		Title: "Analysis engines",
		Topic: "engines",
		Options: []usage.Option{
			usage.Opt("engines", ""),
			usage.Opt("probe", ""),
			usage.Opt("engine", nameArg),
		},
	}, {
		Title: "Checking every schedule (-engine check, smt or all)",
		Topic: "engines",
		Options: []usage.Option{
			usage.Opt("check-property", nameArg),
			usage.Opt("check-diverge", featureArg),
			usage.Opt("check-input", featureArg),
			usage.Opt("check-assume", nameArg),
			usage.Opt("check-witness", "<dir>"),
			usage.Opt(checkDepthFlag, "<n>"),
			usage.Opt(checkStatesFlag, "<n>"),
			usage.Opt(checkUnrollFlag, "<n>"),
			usage.Opt("check-timeout", "<duration>"),
		},
	}, {
		Title: "Converting and migrating",
		Topic: "convert",
		Options: []usage.Option{
			usage.Opt("convert", formatArg),
			usage.Opt("library-references", fileArg),
			usage.Opt("include-library-stubs", ""),
			usage.Opt("inherited-members", ""),
			usage.Opt("interchange", ""),
			usage.Opt("keep-line-breaks", ""),
			usage.Opt("check", ""),
			usage.Opt("include-implied", ""),
			usage.Opt("rdf-profile", "<profile>"),
			usage.Opt("refuse-unverified-implied", ""),
			usage.Opt("stdlib", ""),
			usage.Opt("metaclass-graph", ""),
			usage.Opt("metamodel-table", ""),
			usage.Opt("migrate", formatArg),
			usage.Opt("from", formatArg),
			usage.Opt("import", fileArg),
			usage.Opt("import-as", "<shape>"),
			usage.Opt("import-map", fileArg),
			usage.Opt("import-format", formatArg),
			usage.Opt("import-dry-run", ""),
			usage.Opt("id", nameArg),
			usage.Opt("bundle", "<dir>"),
			usage.Opt("unbundle", fileArg),
			usage.Opt("output", fileArg, "o"),
			usage.Opt("migration-report", fileArg),
			usage.Opt("migration-results", fileArg),
			usage.Opt("layout", fileArg),
			usage.Opt("image-base-url", "<url>"),
			usage.Opt("portable", ""),
			usage.Opt("project-id", nameArg),
			usage.Opt("compare-results", fileArg),
		},
	}, {
		Title: "Compiling natively",
		Topic: "compile",
		Options: []usage.Option{
			usage.Opt("compile", "<calc>"),
			usage.Opt("target", "<backend>"),
			usage.Opt("source", ""),
		},
	}, {
		Title: "Refactoring the model",
		Topic: "refactor",
		Options: []usage.Option{
			usage.Opt("fix", ""),
			usage.Opt("rename", "<element>=<name>"),
			usage.Opt("extract-definition", "<usage>[=<name>]"),
			usage.Opt("inline-definition", "<definition>"),
		},
	}, {
		Title: "Rendering views",
		Topic: "render",
		Options: []usage.Option{
			usage.Opt("render", "<view>"),
			usage.Opt("render-all", "<dir>"),
			usage.Opt("import-diagram", fileArg),
			usage.Opt("view", "<view>"),
			usage.Opt("import-structure", ""),
			usage.Opt("drawio-library", ""),
			usage.Opt("dry-run", ""),
			usage.Opt("graphs", nameArg),
			usage.Opt("render-form", formArg),
			usage.Opt("render-palette", "<palette>"),
			usage.Opt("render-link", "<template>"),
			usage.Opt("render-unplaced", "<placement>"),
			usage.Opt("render-compartments", "<folding>"),
			usage.Opt("render-roles", "<drawing>"),
			usage.Opt("render-style", "<style>"),
			usage.Opt("render-ports", "<display>"),
			usage.Opt("render-lines", "<routing>"),
			usage.Opt("render-direction", "<direction>"),
			usage.Opt("render-show", "<elements>"),
			usage.Opt("render-depth", "<levels>"),
			usage.Opt("render-overlay", "<overlay>"),
		},
	}, {
		Title: "Listing documents and views",
		Topic: "documents",
		Options: []usage.Option{
			usage.Opt("list", "<what>"),
			usage.Opt("list-kind", "<kinds>"),
			usage.Opt("list-form", formArg),
		},
	}, {
		Title: "Rendering documents",
		Topic: "documents",
		Options: []usage.Option{
			usage.Opt("render-document", nameArg),
			usage.Opt("render-documents", "<dir>"),
			usage.Opt("doc-form", formArg),
			usage.Opt("diagram-form", formArg),
			usage.Opt("doc-title-page", ""),
			usage.Opt("doc-toc", ""),
			usage.Opt("doc-number-sections", ""),
			usage.Opt("doc-number-figures", ""),
			usage.Opt("pdf-engine", "<converter>"),
		},
	}, {
		Title: "Styling HTML documents",
		Topic: "documents",
		Options: []usage.Option{
			usage.Opt("html-theme", "<theme>"),
			usage.Opt("html-css", "<file|url>"),
			usage.Opt("html-no-default-css", ""),
			usage.Opt("html-fragment", ""),
			usage.Opt("html-default-css", ""),
			usage.Opt("html-mermaid", "cdn|<url>"),
			usage.Opt("html-math", "cdn|<url>"),
		},
	}, {
		Title: "Syncing against a repository",
		Topic: "sync",
		Options: []usage.Option{
			usage.Opt("sync-diff", "<repo>"),
			usage.Opt("sync-apply", "<url>"),
			usage.Opt("sync-base", fileArg),
			usage.Opt("sync-state", fileArg),
			usage.Opt("sync-confirm-deletes", ""),
			usage.Opt("sync-confirm-view-exits", ""),
			usage.Opt("sync-mint-ids", ""),
			usage.Opt("sync-annotate", fileArg),
		},
	}, {
		Title: "Diagnostics and profiling",
		Topic: "general",
		Options: []usage.Option{
			usage.Opt("debug", ""),
			usage.Opt("quiet", ""),
			usage.Opt("trace", ""),
			usage.Opt("render-run", "<kind>=<path>"),
			usage.Opt("render-limit", "<count>"),
			usage.Opt("cpuprofile", fileArg),
			usage.Opt("memprofile", fileArg),
			usage.Opt("memstats", ""),
		},
	}}
}

// docFlags is a flag set holding the command's flags, for rendering the help or
// the man page without a command line to parse.
func docFlags() *flag.FlagSet {
	fs := flag.NewFlagSet("sysml", flag.ContinueOnError)
	registerFlags(fs)
	return fs
}
