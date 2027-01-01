# REPL meta-commands

Every command `sysml` accepts at the prompt. The session model behind them (what a submission
replaces, what it drops) is explained in [guide chapter 4](../guide/04-repl.md).

Document-query projections may compute a column with exactly one of
`Column(name = "...", expression = <expr>)`, `Column(name = "...", cell = { in row : <Type>; ... })`,
or `Column(name = "...", path = "<member.path>")`. Expressions run in query scope, cells receive
each row as a typed parameter, and paths read dotted members from each row; see the
[query cookbook](../manual/query-cookbook.md#computed-columns). A cell's direct `row.feature`
reference compiles as a row-property read; deeper chains compile as row-member reads. A path uses
the same member-path parser as `Project` and `OrderBy`. A cell over a metadata row reads its direct
features only.

Every command that takes a `<name>` accepts the quoted spelling the notation uses, including a
quoted segment containing a space and a quoted segment in the middle of a chain:
`%instantiate 'My Pkg'::Car`, `%features Top::'My Pkg'::Car`. A name holding a character no
basic name can — `'SA-506'`, `'HLR-R001'`, `'My Pkg'` — is typed with its quotes. A command
reading a `<name>` alone also finds the declaration under the bare spelling, but an `<object>`
reference and an expression read only the identifier it starts with: `T::SA-506` is `T::SA`
followed by `-506`, and where an expression is expected, the subtraction `T::SA - 506`. When
that identifier names nothing but is the start of a declared name that does need quotes, every
command's failure says so, offering the quoted spelling:

```
sysml> %instantiate T::SA
error: unresolved reference: T::SA — did you mean T::'SA-506'? Names containing '-' must be quoted.
```

The offer is drawn from what is declared — a name in scope, or one of the kinds the command acts
on, whose unquoted spelling starts with what was typed — never from the rest of the text; the
characters named are the ones those declarations hold (`Names containing ' ' or '-' must be
quoted.`), and a plain misspelling is still offered its nearest declared name.

Every command that takes an `<object>` — `%features`, `%invoke`, `%eval in`, and the object
`%action` and `%state` are performed by or attached to — reads one
[object reference](#object-references): the name an object was instantiated under
(`car`, `Demo::car`), its id as `%instantiate` printed it (`#3`), or either followed by a path
into the parts it holds (`car.fl.hub`, `#3.fl`, `car.wheels[2]`). Every surface spells a
held object by the declaration it materializes: the feature's name, indexed from 1 for an
element of a collection, and — for an object a subsetting usage declares, gathered into the
collection it subsets — that usage (`assembly.small`, `assembly.smalls[2]`), never its position
in the subsetted collection.

| Command | Description |
|---------|-------------|
| `%help` | Show help message |
| `%list` | List all declarations in current session |
| `%clear` | Clear session (reset all declarations) |
| `%workspace` | Show the directory a root namespace a submission leaves unresolved is looked for under — the directory the REPL was started in, the notebook's directory in Jupyter, the `root` a `session_open` named over MCP — or that there is none. A `.sysml`/`.kerml` file under it declaring the name loads as `%load` would ([Imports from files beside the prompt](../guide/04-repl.md#imports-from-files-beside-the-prompt)) |
| `%load [--cells <sel>] <path>...` | Submit the contents of files, directories or globs. A `.ipynb` notebook loads its code cells in order, each a source named `<notebook> cell <n>`; the cells' `%` command lines and expressions are skipped and counted in the report, a cell tagged `skip-load` is skipped, and `--cells 1,3-5` or `--cells tag:<tag>` picks cells by position among the code cells or by tag ([Reusing another notebook](../guide/12-jupyter.md#reusing-another-notebook)) |
| `%load [--id=<project id>] [--name=<name>] [--branch=<branch>] [<name>]` | Load a repository project's model into the session: the project named, or given by `--id` or `--name`, at the branch named by `--branch` (name or id) or its default branch. The elements at the branch head are read as SysML v2 API JSON and submitted as notation, so later input refers to the loaded names; the session remembers the project, branch and commit, and a `%publish` of the loaded element commits on that branch. A name two projects share is refused naming both ids. A lone name that is a path on disk — a separator, a `.sysml`/`.kerml`/`.ipynb` extension, a wildcard, or a file that exists — loads the files; a project whose name reads as one is loaded by `--name` ([Working with a repository](#working-with-a-repository)) |
| `%print [name]` | Print the session model as SysML notation at the prompt, or only the named element and its body (`%print 'My Pkg'::Car`). Comments are kept, since the same writer `%save` writes notation with is used, and what is printed can be typed back in. Notation only: nothing about RDF is reported. Reading the model materializes nothing and leaves a debugging session running |
| `%save <file>` | Write the session model to a file: `.sysml` notation (comments preserved), `.ttl` RDF or `.json` the API's element form, which are [experimental](rdf-mapping.md#status-experimental) and reported as such on each save |
| `%import-diagram <file> [view <name>] [inline] [structure] [dry-run]` | Write the edits of a draw.io file back into the model: a file `%render <view> drawio` wrote and a user edited in draw.io. A moved, resized, restyled or rerouted cell becomes the view's `DiagramLayout` metadata and a retyped label a rename; a rename the model refuses is reported and the other edits are imported. `view` picks the page of a file with several, `inline` writes each placement on its element so it holds in every view, `structure` lets the file author the model as the CLI's `-import-structure` does (a shape or line drawn in draw.io is declared, an element whose cells were deleted is deleted), and `dry-run` lists the edits without changing the model. The session's text is edited, so `%save` writes the result. Same import as the CLI's [`-import-diagram`](cli.md) and the service's `ImportDiagram` |
| `%refactor rename <element> <name>` \| `extract <usage> [as <name>]` \| `inline <definition>`, then `[dry-run]` | Rewrite the model by one refactoring and show what changed as a diff: `rename` an element and every reference to it; `extract` a usage into a definition of its kind that carries its types and body, followed by the usage defined by it (`part engine : A { … }` becomes `part def Engine :> A { … }` and `part engine : Engine;`), named `as` given or as the usage with its initial in upper case; `inline` a definition into the one usage it defines, the inverse. Each is refused when a reference would no longer reach what it does, and `dry-run` shows the change and leaves the model as it was. See [Refactoring the model](cli.md#refactoring-the-model) The RE build ([`sysml_re`](wasm.md#building)), the browser REPL included, leaves `%refactor` out to stay within its download budget; the default build has it. |
| `%import <file> [as values] [map <file>] [format csv\|tsv\|json\|jsonl] [dry-run]` | Set the feature values a CSV, TSV, JSON or JSON Lines file assigns, one row per element: an `element` column names the element and each other column a feature, with a unit as `mass [kg]`. A declared value is replaced and an inherited one redefined; an empty cell leaves a value as it was. The file is checked whole first, and a row, value or unit the model refuses imports nothing. `map` names a JSON mapping file, `format` overrides the extension, and `dry-run` prints the values without changing the model. Same import as the CLI's [`-import`](cli.md#importing-data); see [Importing data into a model](../manual/importing-data.md) |
| `%query [-as-view] <oslc-query>` | Identify model elements using OSLC Query text; with `-as-view`, print the answer as a `QVTSView::QueryResult` view instead of the matches |
| `%verbosity [level]` | Show or set output level: `quiet` (errors only), `normal`, `debug` (every diagnostic over the whole buffer) |
| `%trace [on\|off\|record]` | Show or set execution tracing: each evaluation, calc invocation, action step and state transition, and each `choice` the executor made among alternatives the library leaves unordered — several steppable tokens, several holding decision guards, several enabled transitions out of one state for one event, several regions of one parallel state reacting to one event, two tokens writing one feature in one step, two executors due at one instant of the clock — naming the alternatives and the one taken, and each `unevaluable guard` it read only to report one and could not evaluate ([Choice points](../guide/06-behavior.md)). `%step`, `%continue` and `%advance` end with a count of the choices they made and of the guards they could not evaluate (`1 choice point; 1 guard not evaluable`) whether or not tracing is on. `%trace record` records the same trace without printing it, for `%render-run` and the `Events` query to read; `%trace on` after it keeps what was recorded and prints what follows |
| `%schedule [<policy>]` | Show or set the scheduling policy the executors resolve their [choice points](../guide/06-behavior.md) under: `reverse` (the default: reverse token order, first holding guard, first enabled transition), `declared` (spawn and declaration order), `seed:<n>` (a pseudo-random order the non-negative integer `n` fixes, so the same seed replays the same run) or `replay:<file>` (the choice lines of a witness, followed move for move and then `reverse`'s picks one token a step — a header of `no choice points` follows the one run there is; a move the run cannot make is a `replay refused` error naming it — [Running one witness again](../guide/06-behavior.md#running-one-witness-again)). Applies to runs started from then on — `%action`, `%state`, `%analysis`; a calc's body performs nothing, so `%calc` has no choice to make — while a debugging session already under way keeps the policy it started with; every choice point a run reaches is reported and the `took …` of each `choice` line is what the policy took. A spelling naming no policy (an unknown name, `seed` or `seed:` without a number, `seed:-1`, `seed:abc`, a malformed `explore:` option, `replay:` without a readable file of choice lines, one that is empty or has a line spelling no choice) is refused and the policy is left as it was. `explore[:runs=N,depth=D]` is refused at the prompt too, as a typed error saying why: it replays a behavior from the start once per linearization, which `%action` and `%state`, stepping one run, cannot do — run `sysml -schedule explore -action <name>` (or `-state`, `-analysis`, `-calc`) for the outcome table ([Exploring every linearization](cli.md#exploring-every-linearization)), or send a request with that `schedule` over the wire |
| `%strict [on\|off]` | Show or set strict conformance: report notation no SysML v2 production admits, and a namespace whose memberships are indistinguishable, as errors, and reprint the session's diagnostics under the new mode ([Strict conformance](../guide/03-command-line.md#strict-conformance)) |
| `%explain-code [<code>...]` | Explain a [diagnostic code](diagnostics.md): what it means, how to resolve it and the specification clause or validation constraint behind it; bare, list every code with a one-line summary. The same lookup as the CLI's `-explain`. Distinct from `%explain <name>`, which asks the solver about an element's conditions. |
| `%lint [<code> on\|off]` | List the [lints](diagnostics.md), each on or off, or switch one by its code and reprint the session's diagnostics without (or with) its findings. An unknown code or setting is refused and the lints left as they were |
| `%budget` | Show the bounds one run may spend, each with the variable that raises it |
| `%jobs [<n>]` | Show or set how many runs of one check asked from then on may go concurrently — the linearizations a check explores under `%schedule explore`, the engines `%engine all` consults — the rows of a `%sweep` or `%samples` — each on a worker of its own over the session's model — and how many files of one `%load` are parsed and validated at once; `OPENSYSML_JOBS`, else one per CPU the memory available allows, until set. The result of a check is the same at any count. The count bounds a plan's runs, not the session: the held context, its objects and a debugging session under way are untouched by setting it. A value that is not a positive integer is refused and the count left as it was ([Running in parallel](cli.md#running-in-parallel)) |
| `%engines [probe]` | List the analysis engines of the build in name order — the kind of each, the protocol it is spoken by, the authority it carries, the question kinds it answers and its status (`ready`, `ready (z3 at …)` for one whose process was found, `unavailable: <why>`), then one line per manifest entry naming its file and command — as the CLI's [`-engines`](cli.md#analysis-engines) does, starting nothing. `%engines probe` also starts each [external engine](external-engines.md) once, checks its `describe` against its manifest entry field by field and reports the outcome as its status, as `-engines -probe` does; any other argument is refused |
| `%engine [<name>\|auto\|all]` | Show or set the analysis engine every question asked from then on — `%constraint`, `%requirement`, `%satisfy`, `%validate`, `%calc`, `%analysis`, `%sweep`, `%samples`, `%check` and the other solver commands — is put to. `auto` (the default) picks the engine of highest authority covering the question and advances past one that refuses or answers *not covered*; a name puts it to that engine alone, whose refusal is then the verdict (`smt` is verified against z3 only and is not covered under cvc5, which leaves some of its questions `not covered`); `all` puts it to every covering engine, one after another in name order, and composes their answers, naming a disagreement in the interpreter's favor. Every verdict is followed by a `standing:` line — the claim, the strength of the evidence (*not covered*, *observed*, *witnessed*, *bounded*, *proved*) and what earned it — and under `all` each engine's part. A name no engine is registered under is refused and the selection left as it was. `explore` is refused at the prompt as `%schedule explore` is, since the debuggers step one run; the `%action` and `%state` debuggers keep the schedule `%schedule` set whatever the engine ([Analysis engines](cli.md#analysis-engines)). `%engine check` is the one selection that changes what `%action` does by itself: it puts the action to the `check` engine, which searches every schedule for a violation, a deadlock, a failure or a divergence and prints the verdict, instead of starting a debugging session; `%engine all` does the same, the exploration beside the checker, once a `%check-*` setting is made ([Checking every schedule](#checking-every-schedule-of-an-action-or-a-state-machine)) |
| `%tool <case\|action>[(<args>)] [<object>]` | Show what the external tool a case's or action's `ToolExecution` names would be given — manifest, executable, argv, environment, working directory, standard input, input file and reply mapping — with the model's current values and the invocation's arguments bound, without starting the process, then discards everything the run did — the session is as the preview found it — as `-tool-dry-run` does ([External tools](external-engines.md)). A run reaching no `ToolExecution`-annotated action reports that; a manifest fault, an unregistered tool or an input the call does not send reports the typed error the real run would fail with. Refused under an exploring schedule, which runs many linearizations while a preview shows one run's first call |
| `%check-property [<name>...\|off]` | Show or set the constraints and requirements the `check` engine evaluates at every stable state of a checked action, on its performing object where there is one; `off` (the default) names none |
| `%check-diverge [<feature>...\|off]` | Show or set the features whose final values are compared across schedules, which makes the checked action's question one of *sensitivity*, answered by the `check` engine's divergence search or the `smt` engine's two-copy query, whichever `%engine` names, and by both under `%engine all` — `x` for the action's attribute, `step.out` for an output of a node it performs, `this.level` for the performing object's, a name nothing holds refused; `off` (the default) names none, and the `check` engine then compares every attribute of the action and of its performing object (an action run without one on its own attributes only). The CLI's [`-check-diverge`](cli.md#deciding-whether-the-schedule-decides-a-feature) |
| `%check-input [<feature>...\|off]` | Show or set the features of a checked action the `smt` engine leaves free in their declared type's domain although the model binds them — a default, a value the performing object holds; `off` (the default) frees only the inputs the model leaves unbound and pins every bound one at its value. A name that is not a feature the action reads is refused naming it when the action is checked. The CLI's [`-check-input`](cli.md#deciding-a-property-over-the-inputs) |
| `%check-assume [<name>...\|off]` | Show or set the constraints and requirements the `smt` engine asserts over the initial state of a checked action, so its claim ranges over the inputs they admit; `off` (the default) assumes none. A set no initial state satisfies is reported *not covered*, never *proved*. The CLI's [`-check-assume`](cli.md#deciding-a-property-over-the-inputs) |
| `%check-witness [<dir>\|off]` | Show or set the directory the `check` and `smt` engines write a witness file into for each violation and each divergent value, created if absent; `off` (the default) writes none, and the verdict names each divergent value and violation without a path. A witness of the `smt` engine's opens with the input values the solver chose, one `input <feature> = <value>` line each, ahead of the choice lines |
| `%check-bounds [depth=<n>] [states=<n>] [unroll=<n>] [timeout=<duration>] \| off` | Show or set the bounds the `check` and `smt` engines search within: `depth` is the most moves of one schedule (default 10 000 under `check`, 40 under `smt`, where it is the moves the action is unrolled to), `states` the most distinct states (default 1 000 000), `unroll` the most iterations of one loop the `smt` engine unrolls (default 4), `timeout` the wall clock the check may run for and the time each of the `smt` engine's solver queries may take in place of `OPENSYSML_SMT_TIMEOUT` (unbounded by default, the queries at `OPENSYSML_SMT_TIMEOUT`); each takes a positive integer or a duration such as `30s` (a zero or a negative one is refused and the bounds left as they were), the ones not named keep their values, and `off` restores every default. The CLI's [`-check-depth`, `-check-states`, `-check-unroll`, `-check-timeout`](cli.md#command-reference) |
| `%replay <witness>` | Install the schedule a witness file fixes, as `%schedule replay:<file>` does, so the next `%action` or `%state` starts the run the witness records — its `input` lines pinned before the run starts — and `%step`/`%continue` step it, each choice taken as the witness took it; the debugger refuses where a run departs from its witness, and an input line naming a feature the action does not have is refused naming it. A file that is not a witness is refused and the schedule left as it was |
| **Library Discovery** | |
| `%search <substring>` | List the declared and library symbols whose qualified name contains the substring, with the kind of each |
| `%builtins` | List the library functions the runtime implements directly (`sqrt`, `abs`, `max`, `floor`, `x->isEmpty()`, `x->sum()` …), each with the package an `import` must name for its bare name to resolve; the qualified name (`RealFunctions::sqrt(2.0)`) resolves anywhere |
| `%view <name>` | Show what a view exposes: its own `expose` relationships plus the protected ones of the views it specializes, the views nested in it (each with its own exposed set), and its conformance to every viewpoint it satisfies. Conformance is a verdict of `conforms`, `violated` or `unevaluable` per viewpoint and per framed concern, with the reason, the exposed element a concern's condition failed for, and `(from <view>)` where the `satisfy` is inherited. Asking about an element that is not a view says so |
| `%graphs <name>` | Export the lowered graph of an action or state machine, and of every behavior it performs, as the canonical `graphs:1` JSON an external analysis engine is sent ([the `graphs:1` model form](external-engines.md#the-graphs1-model-form)) — what `sysml -graphs <subject>` writes. Asking about an element that is no behavior, or a name nothing declares, says so |
| `%render <name> [form] [palette] [style] [ports] [lines] [overlay] [show=<elements>] [depth=<levels>] [compartments=<folding>] [roles=<drawing>] [link=<template>]` | Render a view's exposed set in the kind its `render` member states: a containment tree with nested views as subtrees, an interconnection diagram of the exposed parts and their connections, a state machine's states and transitions, an action's nodes and successions, case-family nodes and their actors, subjects, objectives and relationships, a mixed canvas combining structural, behavioral and case content, or a table of exposed elements and what they declare. A view without a `render` member renders as a tree. Output is indented text by default or the machine-readable form of the kind: Mermaid with `mermaid`, Markdown with `markdown`, CSV or TSV with `csv` or `tsv`; notices follow under `not represented:`. `dot` writes Graphviz DOT, `plantuml` writes PlantUML and `d2` writes D2, the last two including sequences, D2 refusing case and mixed renderings; `drawio` writes an uncompressed diagrams.net file for every graph-shaped kind but a sequence. Mermaid, DOT, PlantUML, D2 and draw.io each accept the documented palettes. DOT accepts Blueprint (default), Editorial, Pilot and Cameo; Mermaid accepts Pilot (default) and Cameo; PlantUML and D2 report the style as not represented. `dot` and `plantuml` take an edge routing in any order with the palette, style and port display: `splines` (the default) leaves the engine's curved routing unstated, `ortho` lays the `dot` drawing out (Graphviz's `dot` through `OPENSYSML_DOT` or `PATH`, else a grid, noticed) and routes it itself so every edge ends on its port, written positioned for `neato -n2`, and writes `skinparam linetype ortho` for PlantUML; `polyline` writes `splines=polyline` / `skinparam linetype polyline`; `mermaid` and `d2` note the routing as not represented. A GeneralView whose filters select a requirement, definition and usage, package, or case view renders as that graph ([which filters](../project/view-rendering-forms.md#generalview-graphs)), and `verdicts` after the form runs the verification cases verifying each requirement a requirement graph draws and labels and colours it by their verdicts, refused on another kind. `link=<template>` links diagram elements to their source and accepts `{file}`, `{line}`, `{col}`, `{qname}` and `{id}`; `{file}` is the path as loaded. A form the kind cannot use is refused with its supported form. The command is read-only and leaves `%action`/`%state` debugging sessions running. Empty views and unsupported kinds or elements are reported rather than substituted or dropped `compartments=positioned\|most\|ports` folds a tree's owned members into compartment rows of their owner as `-render-compartments` does, `positioned` (the default) the layout-less members of a positioned tree alone. |
| `%viz [--view=<VIEW>] [--style=<STYLE>...] [<form>] [show=<elements>] <name> [<name>...]` | Draw the named elements on demand, with no view declared, in the OMG pilot kernel's `%viz` grammar. `VIEW` is `DEFAULT`, `TREE`, `INTERCONNECTION`, `STATE`, `ACTION`, `SEQUENCE`, `MIXED` or `CASE` in any letter case; `DEFAULT` (the view when none is named) chooses the kind from what the names resolve to — state defs and usages a state diagram, action and calc defs and usages an action diagram (a calculation is an action with parameter pins, its `return` the `result` pin), case defs and usages a case diagram, a structural usage holding a connection an interconnection diagram, definitions, packages and other usages a tree, and names calling for different kinds a mixed diagram. Several names draw in one diagram. Each `--style` is a direction (`TB`, `LR`, `RL`, `BT`), a drawing style (`blueprint`, `editorial`, `pilot`, `cameo`), a palette or a port display; `ORTHOLINE` and `POLYLINE` route the `dot` and `plantuml` forms' edges as `%render`'s `ortho` and `polyline` do (`mermaid` and `d2` note the routing); a pilot style no form here draws (`COMPTREE`, `SHOWINHERITED`, …) is accepted and noted as not drawn; `PUMLCODE` asks for the `plantuml` form. `COMPMOST` folds every owned usage of a tree node that has no `Layout`, nested definition or package into a compartment row of its owner's box and `COMPTREE` the port usages alone, the ports nested under them, as `-render-compartments most` and `ports` do (both together fold as `COMPMOST`); the pilot's remaining styles (`SHOWINHERITED`, `SHOWLIB`, …) are accepted and noted in the diagram as not drawn. The form is any `%render` form, `text` when none is named; an unquoted word spelling a form is the form. `%viz --view STATE P::Lamp mermaid` writes what `%render #state:P::Lamp mermaid` writes |
| `%render-run <timeline\|sequence> [text\|mermaid\|plantuml\|svg\|svg-animated\|dot] [link=<template>] [limit=<count>]` | Render the current session's recorded run as state occupancy over time or as ordered messages; text is the default. Requires `%trace on` or `%trace record` before the run, accepts Mermaid, PlantUML, a self-contained SVG drawing (`svg`) or the same drawing replaying the run with SMIL animation (`svg-animated`, [what it draws](../project/view-rendering-forms.md#svg-and-animation)), and refuses DOT. `link=<template>` links sequence object participants and PlantUML and SVG timeline lanes and single-state spans; Mermaid gantt and messages remain unlinked. `limit=<count>` is the most spans or messages drawn, 200 when omitted; a rendering cut short says so in a notice naming the instants not drawn. It leaves the session and its trace unchanged |
| **Instantiation & Inspection** | |
| `%instantiate <name>` | Create an object of a part definition and start the behaviors its type exhibits or performs. Each object runs its own machine, initialized after its feature values are built and run until it is quiescent. A second `%instantiate` of the same name creates a new object, and the name then refers to that one. A later submission keeps the object's identity but restarts its behaviors from their initial states, and says so |
| `%features <object> [all\|depth <n>] [json]` | Show what an object holds for each feature of its type. The object is named, addressed by id, or reached by a path: `%features car`, `%features #3`, `%features car.fl.hub`, `%features car.wheels[2]`. A feature with no value reads `<unset>`. The features of an object a feature holds are listed beneath its row; a feature holding several objects heads each one's features with its place in the collection — the index an [object reference](#object-references) reaches it by, `car.wheels[2]` — and the object it is (`[2] Instance(ID: 3)`). States and actions hold no value, so they are listed after the values under a `Behaviors:` heading with what the object is doing with each: the current active state of a machine it exhibits (the state `%current` reports), the execution state of an action it performs, `not running` for a state or action it neither exhibits nor performs, or, for a named transition, the step it declares (`toggle: transition, modes.closed → modes.opened`). A behavior a redefinition renamed (`exhibit state fancyModes :>> modes`) is one execution under two names, and both rows report it. The values a running behavior owns — the attributes of the machine's own occurrence, an action's parameters and outputs — are listed under its row (`modes: exhibited state machine, current state running` followed by `count = 1`), apart from the performer's own values, and are bounded like any nested object; the occurrences of a behavior performed several times are each headed as the objects of a multi-valued feature are. Reading a feature value builds the objects it holds, so the listing is bounded by default — 200 lines, nesting 8 deep — and a listing cut short says which form shows the rest. `all` lifts both bounds — the size and the nesting depth — and reads the tree out to where a type contains its own kind: a part whose type an object on the path to it already has (`part def Node { part next : Node; }`) is never expanded, since such a tree has no last object, and neither `all` nor `depth <n>` lifts that stop; `depth <n>` bounds nesting at `n` levels and lifts the size bound, naming what it did not expand (`machine : Machine (not expanded: depth 1)`). `json` writes the object and everything reachable from it as one document in the shape the API's `Instantiate` returns (`instance`, `instances`, `diagnostics`), bounded by default at 1000 objects and nesting 8 deep. A graph cut short names, in a feature value, an object by an id `instances` does not hold, and says so with one `warning` diagnostic per reason, each counting the objects left out and naming the first eight references to them from the listed object (`mids[25].leaves[15] -> #1016`): `graph-object-bound` and `graph-depth-bound`, which `all` lifts (`depth <n>` lifts the object bound and sets the depth), and `graph-recursive-type`, which no option lifts — `%features <object>.<path> json` reads on from a reference it names. A document with no such warning is the whole graph. `all`/`depth` and `json` combine (`%features ctx all json`); `all` and `depth` together, a missing or negative depth, and an unknown word are errors naming the usage |
| `%instances` | List all created objects: the named ones, and the ones a second `%instantiate` of their name displaced, which stay reachable by id (`#3 (ID: 3, displaced from Demo::car)`) |
| `%eval <expr>` | Evaluate expression, in the last namespace the session declared; a qualified name in it is resolved from there as KerML 8.2.3.5.1 resolves one in a model, so a member that carries the package's own name hides the package (`part def Rover` in `package Rover`), and the root is reached with the global scope qualifier `$::` (`%eval $::Rover::rangeKm(600, 12)`) or by pinning the context (`%eval in Rover : rangeKm(600, 12)`); a library function is reached by its bare name only where that namespace imports its package, as the checker resolves it, and by its qualified name anywhere. The read is model-level, over what the declarations state: a feature the model leaves open — one with no value, or one whose count `[1..*]`/`[0..2]` the model does not fix — is the value `<undetermined>`, as is any expression whose answer depends on it, while what the model fixes still answers (`(u > 3) and false` is `false`, `size(slots)` of a `part slots[3]` is `3`). `<undetermined>` is a value, not an error; see `%eval in` for the object-level reading |
| `%eval in <name> : <expr>` | Evaluate expression in the named element's own namespace, or, when the name is an [object reference](#object-references) (`car`, `#3`, `car.fl`), on that object, so that a feature reads the value it holds after its behaviors ran (`%eval in #1 : recv.got`, `%eval in ctx.recv : got`). In the declaration's own namespace the read is model-level: a feature the declarations give no value to — a multi-valued `part wheels : Wheel[4]` or an attribute with no default, and a chain through one such as `wheels.radius` — reads `<undetermined>`, and so does an expression over it (`unsetMass + 1`) unless a constant operand fixes the answer (`(unsetMass > 1) and false` is `false`); a feature whose count the model leaves open (`[1..*]`, `[0..2]`) has an `<undetermined>` `size`, while what its bounds fix answers (`notEmpty` of a `[1..*]` is `true`). On an object the same feature reads `<unset>`, an expression over it fails naming the feature that has no value, and multiplicity minimums are materialized. `unresolved reference` is reserved for a name nothing declares. The separator is the first `:` outside a quoted name that is not part of a `::`, so `%eval in Demo : Vehicle::mass` works |
| `%metadata <element-or-object>` | List the metadata annotating a model element or an object, with each annotation's metadata type and the value of every feature of it. Naming a definition or a usage (`%metadata Fleet::Car`, `%metadata Fleet::car`) lists the annotations of that element: the ones written in its body or as a `#` prefix, and the ones stated elsewhere with `about`, which name the file that states them. A feature the annotation's body does not bind shows the metadata type's default, marked `(default)`, or `<unset>` when there is none. Naming an object — by the name it was instantiated under, by id, or by a path (`%metadata car`, `%metadata #3`, `%metadata car.fl`, `%metadata car.wheels[2]`) — lists what annotates the model elements the object is made from, one heading per element: the usage it is an instance of, that usage's definition, and each annotated type those specialize. An object carries no annotations of its own, so nothing is listed as the object's. An alias lists the annotations of the element it names, and says so (`Element: Fleet::Car (partDef), which Fleet::C is an alias for`). An element with nothing annotating it reads `(no annotations)`; a target that names neither an element nor an object is an `error:`. An annotation with a value that cannot be evaluated is listed with the failure in place of its values (`<error: …>`), beside the annotations that can be read |
| **Behavioral Execution** | |
| `%calc <name> [args...]` | Invoke calculation with arguments |
| `%analysis <name>[(<args>)] [<object>]` | Run an analysis or verification case — a calculation performed as an action — and print its `out` and `return` values with their units, then the verdict of its `objective` and of each `assert constraint` in its body: `satisfied`, `not satisfied` with the violated condition, or `undecided` with the reason the condition could not be evaluated. An objective typed by a requirement def binds the def's subject as a requirement usage does (`subject = ship;`, `subject s = ship;` or `subject :>> s = ship;`), reading the case's subject, parameters and steps' outputs; one binding none checks the case's result, the library's default for it (`Cases::Case::obj`), and is `undecided` naming the type when that result is not of the subject's type. Arguments in parentheses bind the case's `in` parameters, positionally (`%analysis An::Case(3.0)`) or by name (`%analysis An::Case(limit = 3.0)`), evaluated at the prompt like `%calc`'s; an [object reference](#object-references) after them is the case's `subject` (`%analysis An::CostAnalysis An::barge`). A usage that binds its subject (`subject s = ship;`) needs no object; a definition, or a usage that binds none, is refused by name without one, as `%requirement` refuses an unbound subject. A usage nested in a part runs as a feature of the object the session holds for that part (`%instantiate An::holder`, then `%analysis An::Holder::inner`); one a part definition owns runs on the object named after it, which is then the object it is a feature of rather than its subject (`%instantiate P::product`, then `%analysis P::Definition::costTest P::product`; a subject the case declares and leaves unbound is bound to it too), and without one on the single object of that definition the session holds — several are refused as ambiguous, and none makes a verification case `inconclusive` saying it `needs an object of <Definition>: none is instantiated`, as a definition's `satisfy` asks for one, while an analysis case is refused with the same message. The body's `action` steps, sequenced by `then` or by declaration order, run as an action does, later steps reading earlier steps' outputs; a step that fails, a body that deadlocks or exhausts the step budget, a case that runs itself, and an `in` parameter with no argument and no default are errors naming the case; a case recursing without bound through a nested `analysis` step reports the depth limit on one line, its repeated frames collapsed to a count as `%calc`'s are. `%calc` refuses an analysis case and says to run it this way. A `verification def` or `verification` usage runs the same way and reports in addition the `VerdictKind` its body produced: `pass`/`fail` from the library's own `VerificationCases::PassIf` calculation, a `VerdictKind` literal the body bound, `inconclusive` for a body producing no verdict value, or `error` with the reason a body's run could not be carried out; each nested verification step is reported on its own line, marked `(subcase)`, the library stating no roll-up. A `TradeStudies::TradeStudy` runs the same way — the library's own expressions apply the case's `evaluationFunction` to each alternative the subject lists, in subject order, and `selectOne` returns the first scoring the objective's `best` — and the report adds each evaluation the run made of the case's own calc as a value, with `[selected]` on the alternative returned and `[tied]` on a later one scoring the same; an evaluation that fails is listed with its error and leaves the objective `undecided`, a subject listing no alternative or redeclared `[1]` and bound to several is a `multiplicity violation` ([Trade studies](../guide/06-behavior.md#trade-studies)) |
| `%record <name>[(<args>)] [<object>] [into <package>]` | Run an analysis case as `%analysis` does — the same verdict lines and the same bindings — and record the run into the model as `AnalysisRecords` elements: a record definition named for the case (`TimedRun` for `Demo::timed`) specializing `AnalysisRecords::AnalysisRun`, in a `Records` package beside the case's enclosing package or the one `into` names, and one part per run carrying a redefinition of each input bound and output produced, `caseName`, `kind`, `iteration`, a `ref` to the subject, `VerdictRecord`/`EvaluationRecord` parts for the verdicts and evaluations it made, and `@AnalysisRecords::RecordedRun` provenance metadata (`runAt`, `tool`, `command`, `kind`). The last line names what was recorded (`recorded Records::timed_run1 (Records::TimedRun)`); recording again of the same case numbers the part on (`timed_run2`), including after a `%save` and reload. The record submission is atomic: a run that fails, a record definition that does not specialize `AnalysisRecords::AnalysisRun`, a declared feature that collides with a reserved one, or a merge that would drop or produce diagnostics leaves the session's model untouched and reports the error. The records are ordinary elements — `%save` writes them with the model, and a `%run-query`/`%render-document` reads them by `WhereMetadata('metadata' = "AnalysisRecords::RecordedRun")`, `WhereFeature` and `Project`. Same recording as the CLI's [`-record-run`](cli.md#recording-analysis-runs); sweeps and Monte Carlo samples are recorded through `-record-run` with `-sweep`/`-runs`. See [Recording analysis runs](../manual/recording-analysis-runs.md) |
| `%run-query [-as-view] <name> [<p>=<expr>...]` | Execute a document query (a `calc def` specializing `DocumentQueries::Query`) and print its rows and projected cells, or with `-as-view` the answer as a `QVTSView::QueryResult` view. A projection lists declared property names and may add computed columns using exactly one of `Column(name = "<column>", expression = <expr>)`, `Column(name = "<column>", cell = { in row : <Type>; ... })`, or `Column(name = "<column>", path = "<member.path>")`. Expressions run in query scope, cells receive each row as a typed parameter, and paths read dotted members from each row. A column expression that fails (including a reference that resolves to no value and has no `??` default) fails the query with a typed error rather than producing an empty cell. A `RelatedColumn(name, relationshipKind, direction, maxDepth, aggregate = "list")` entry derives a column from the elements `RelatedElements` reaches from each row — the elements themselves as a multi-valued cell (`[a, b]`, `(none)` when there are none), their `"count"` or `"any"` of them — and `WhereFeature`/`OrderBy` read it by name ([Traceability matrix](../manual/query-cookbook.md#traceability-matrix)). Each binding is written as `<parameter>=<expression>`; a name binds the object the session holds under it while it holds one (`car` after `%instantiate car`; `#2` and `car.wheels[2]` bind an object by id and by path), else the element it refers to, and anything else is evaluated as an expression. Over an object the operations read what the session holds: its parts as `OwnedElements`/`Descendants`, the values it holds now as its properties, and `Objects(type = "<type>")` enumerates every object held that is of the type ([Objects the session holds](../manual/query-cookbook.md#objects-the-session-holds)). `Verdicts(source = <rows>)` checks the object behind each row as `%validate` does — the held object, or the element's declared object — and answers one verdict row per assertion about it and the objects it holds, printed as `<assertion> on <path>: <verdict>`; `Project`, `WhereFeature` and `OrderBy` read its `path`, `kind`, `verdict`, `condition`, `reason` and `verification` beside the assertion's own properties ([Which constraints and requirements hold](../manual/query-cookbook.md#which-constraints-and-requirements-hold)). `States(source = <rows>)` answers the state each object's machine is in now, one row per active leaf (`<object>.<machine> in <statePath>`, with `machine`, `name`, `statePath`, `region` and `enclosing`), `InState(name = "<state>")` the held objects in that state, and `Events(source, kind, since, before)` the trace the session records — `%trace on` first, or the query is refused — as rows (`t=<instant> <object>.<machine>: <text>`, with `kind`, `time`, `state`, `from`, `to`, `target`, `event`, `payload`, `alternatives`, `taken`), `[since, before)` inclusive at the start and exclusive at the end ([Where the objects stand and what they did](../manual/query-cookbook.md#where-the-objects-stand-and-what-they-did)). A parameter left unbound takes its declared default (`in root : Element = telescope;`, `in pattern : String default "m";`) under the same rule: a name binds the element it refers to, anything else is evaluated once in the query that declared it, and a redefining parameter's default replaces the inherited one. Named query invocation and relationship traversal (`RelatedElements` over specialization, subsetting, redefinition, typing, connection, allocation, satisfaction and verification edges, outgoing or incoming) are supported. See the [query cookbook](../manual/query-cookbook.md) |
| `%documents` | List the document definitions the session's model declares, one line per document, by the qualified names `%render-document` reads — every segment quoted that needs it and a line break in a name written as `\n` — in the text form `sysml -list documents` writes (see [Listing documents and views](cli.md#listing-documents-and-views)). Prints `(no documents)` when there are none |
| `%views [diagrams] [<kind>...]` | List the views the session's model declares with the rendering kind each states, by the qualified names `%render` reads, in the text form `sysml -list views` writes; a view whose kind this build does not produce is listed with `(unsupported: <reason>)`. `diagrams` keeps the graph-shaped views (`tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `sequence`, `requirement`, `definition` and `package`), and each kind named keeps the views of that kind; an unknown kind is refused with the kinds there are. Prints `(no views)` when none is left |
| `%render-document <name> [mermaid\|dot\|plantuml\|d2 [blueprint\|editorial\|pilot\|cameo]]` | Compile a document definition (a `part def` specializing `DocumentQueries::Document`), run its queries against the model — and against the objects the session holds, a parameter bound to a usage's name binding the object held under it while one is — and print the rendered Markdown. A document binds its queries' parameters in the model, so the name is the whole invocation apart from the optional diagram form: `mermaid`, `dot`, `plantuml` or `d2`, the form every graph-shaped diagram block of the document is written in — D2 writes `tree`, `interconnection`, `state`, `action`, `sequence`, `requirement`, `definition` and `package` renderings; case and mixed blocks are refused with a typed unrenderable-form error — omitted, a view some `DiagramLayout::Layout` or `Route` positions is `dot`, drawn by Graphviz where it states (inline SVG when `dot` is installed, Mermaid under a visible notice naming the missing tool when it is not), and every other graph-shaped view is `mermaid` — and after it the optional drawing style the `dot` and `mermaid` blocks are drawn in, `blueprint` (DOT default), `editorial` (DOT), `pilot` (Mermaid default), or `cameo`. The output is deterministic CommonMark: the title and sections as ATX headings; paragraphs from text runs (`Span` runs with a `plain`/`emphasis`/`strong`/`code` style, `Link` runs to a URL, `Ref` runs linking to another content block's anchor, and query-produced values styled through nested `SpanColumn`/`LinkColumn` column runs); GitHub-flavored pipe tables with the projected column names (one subtable per group value when the table has a `groupBy` column); bullet and numbered lists; diagram blocks as fenced ` ```mermaid ` blocks rendered through the view engine (` ```dot ` blocks of Graphviz DOT with the `dot` form, ` ```plantuml ` blocks with `plantuml`, ` ```d2 ` blocks with `d2`; a table or matrix view as a pipe table whichever form), with an optional caption and `TB`/`LR`/`BT`/`RL` flow direction. Markdown metacharacters in content are escaped. Markdown is the only form the REPL writes; the CLI's `-doc-form html` renders the same document tree as semantic HTML ([Rendering a document as HTML](cli.md#rendering-a-document-as-html)) and `-doc-form pdf` converts the Markdown to PDF ([Rendering a document as PDF](cli.md#rendering-a-document-as-pdf)). See the [document generation manual](../manual/README.md) |
| `%sweep <name>[(<args>)] [<object>] <parameter>=<from>..<to>[:<step>] ...` | Run an analysis case or a calc once per value of a range and print the runs as a table: one row per run, carrying the values bound for it, the run's `out`/`return` values, the verdict of its `objective` where it has one, and the wall time of that run. The invocation is written as `%analysis`/`%calc` writes it — arguments in parentheses, an [object reference](#object-references) after them as the case's `subject` — and each range that follows names a parameter the case declares and the arguments do not bind. Endpoints and step are expressions evaluated at the prompt, units included (`speed=0.0 [SI::'m/s']..10.0 [SI::'m/s']:2.0 [SI::'m/s']`), converted to the unit `<from>` carries; `<to>` is included where the step lands on it. The values are produced in the parameter's declared type, not the literals' — a `Real` or `Rational` parameter swept over `1..4:1` is bound to `1.0`, `2.0`, `3.0`, `4.0` and shown so; an `Integer`, `Natural` or `Positive` parameter swept over `1.0..3.0:1.0` to `1`, `2`, `3`, and an endpoint or step of it that is no Integer, or below what a `Natural` or `Positive` holds, is refused naming the parameter and its type before any run; an `attribute def` specializing a scalar takes that scalar's values; a quantity-typed parameter is typed through its `num` (`Number` in the library, so its magnitudes are read as written; `Integer` where a model redefines it so, a `Natural` or `Positive` one refusing a magnitude below what it holds and one holding no number refusing the range) and takes the unit `<from>` carries; a `Number`-typed parameter and one declaring no type take the range as written — Integers between Integer literals, reals otherwise — and an untyped one is noted under the table; a `Boolean`, `String`, enumeration or non-scalar parameter refuses a range naming its type. A range between whole numbers with no `:<step>` steps by one, up or down as its endpoints direct; a range with a fractional endpoint and no step is refused. A range read as reals takes an Integer endpoint or step only where a Real holds it without rounding, and steps only where the reals tell its rows apart, so a range whose rows would repeat one value is refused rather than run. Several ranges run their cartesian product, the first written varying slowest, and rows come out in that order. A run that fails is a row numbering its typed error, printed in full under the table, rather than an abort of the table. A parameter whose name needs the quotes of an unrestricted name is swept under that name, quotes included (`'launch mass'=1..3`). A step of zero, a step whose sign never reaches `<to>`, an endpoint that is no number or is not finite, incompatible units, an undeclared parameter, the case's subject, one the arguments already bind — by name or by holding the position it is bound from — and a plan asking for more runs than `OPENSYSML_MAX_SWEEP_RUNS` allows are errors naming what was asked for. A trade study's rows carry an `evaluations` column, each run's evaluations of its alternatives with the one selected marked, a failed row keeping the ones it made. Each row is a run in a context of its own — the subject and the `self` of a nested case instantiated there, the arguments evaluated once at the prompt (a held feature a run wrote reads as written) and their values carried in, an argument naming a held object bound to the object the row makes for it — so no row sees another's writes; rows run `%jobs` at a time, and the table is in range order whatever order they finish in, the `time` column alone varying with the count. A sweep on an object the session holds runs each row on an object of its own that is the held object as the sweep found it, and leaves the held object as it was: a fresh object of the held object's declaration (one reached through a feature of another, `fleet.flagship`, on the like of `fleet` walked to its `flagship`) while the object is as the declaration made it, the behaviors its type exhibits or performs still as their start left them — as one fresh from `%instantiate` is; otherwise — named by `#<id>`, a feature of it written by a run, a signal sent to it, its state machine moved or its performed action past a wait — a copy from one image of the held object and what it holds, taken as the sweep begins and made in each row's context under the same identities, executors and posted signals included. One destroyed, or in a state no copy carries (a body paused mid-statement, a debugger inside a step), is refused naming the reason, never swept on shared state; an argument naming a held object binds the row's copy of it, and is refused naming the argument when no copy can be made or its value is bound to the run that made it. Same tables as the CLI's [`-sweep`](cli.md#sweeping-a-parameter) |
| `%samples <n> <seed> <name>[(<args>)] [<object>] <parameter>=<from>..<to> ...` | Draw `n` values for each range instead of running every value of it, uniformly over `[<from>, <to>]` for a parameter taking Integers and `[<from>, <to>)` for one taking reals — the parameter's type decides, so an `Integer` parameter sampled over `1.0..4.0` draws the Integers 1 to 4 and a `Real` parameter sampled over `1..4` draws reals in `[1, 4)` — and print the rows in draw order with the seed in the table header. The generator is `math/rand/v2`'s `PCG` seeded from `<seed>`, so the same seed draws the same values on every platform; a sampled range needs no step and stating one is refused. Sampling is uniform because the bundled standard library states no probability distribution — a range written as a named distribution (`n=normal(1.0, 0.2)`) is an error naming what is missing rather than an approximation |
| `%runs <n> [<seed>] <action> [<observable>...]` | Run an action to completion `n` times, each run on a fresh context with a model seed of its own derived from `<seed>` and the run number — so the same seed makes the same table on every platform — and print the runs as a table: one row per run, numbered, with each named observable, a feature the action holds or `clock` for the simulation time the run completed at (the name is the clock's, so a feature called `clock` is not reported); without observables every feature the action holds and the clock. Below the table each numeric observable is summarised over the runs that completed — min, mean, max, the nearest-rank p50 and p90, and a histogram — and a non-numeric one is counted by value. The model seed is what a `@Probability`-weighted decision and a `RandomFunctions` call draw from ([When a model states its own odds](../guide/06-behavior.md#when-a-model-states-its-own-odds)); `%schedule` stays the second knob and resolves the concurrency choices, which carry no probability, in every run alike, `replay:<file>` being one run and refused. The runs are the rows of a `%sweep` plan with no range, `%jobs` at a time, bounded by `OPENSYSML_MAX_SWEEP_RUNS`, a failed run a numbered row with its error under the table; a part or item the action holds exactly one of is observed through its attributes (`target.total`). The seed is left out under `%draws min`, `%draws max` or `%draws average`, whose runs draw nothing at random (`%runs 20 Sys::align clock`), or when `%seed` is set, which the runs then derive their seeds from; under `%draws random` with no `%seed` a `%runs <n> <action>` is refused naming the seed and `%draws`; an observable the action does not hold, one named twice, and a count or seed that is not a whole number are refused. Same tables as the CLI's [`-runs`](cli.md#running-an-action-many-times) |
| `%seed [<n>\|off]` | Show or set the model seed the runs started from then on — `%action`, `%state`, `%analysis`, a `%sweep` row — draw their modeled randomness from, whatever `%schedule` is: the branch a `@Probability`-weighted decision takes, the value a `RandomFunctions` call returns. `off` (the initial state) leaves it to the schedule: under `%schedule seed:<n>` the model draws from `n` on a stream of its own, and under any other schedule a run that must draw a value is refused naming the call and this command, while a weighted decision takes its most probable branch. The seed is applied to the context the session holds as well, so a debugging session started after `%seed 7` draws from `7`; a value that is not a non-negative whole number or `off` is refused and the seed left as it was |
| `%draws [<policy>]` | Show or set how the runs started from then on — `%action`, `%state`, `%analysis`, a `%runs` row, the debugger's session — resolve the draws of `RandomFunctions` (`uniform`, `uniformInteger`, `triangular`, `normal`): `random` (the initial state) draws each call from the model seed; `min`, `max` and `average` resolve each call to the least, greatest or mean value of its distribution instead and need no seed (`min` and `max` read a bounded call's interval closed at both ends, so `uniform(lo, hi)` is `lo` or `hi`), so a run whose only randomness is its durations completes deterministically; `normal` with a positive deviation has no least or greatest value, so a run that calls it under `min` or `max` stops with an error naming the call and the policy (`normal(m, 0)` is `m` under every policy, `random` included, and needs no seed). Weighted decisions are not durations: they draw from the seed under every policy, and unseeded take their most probable branch. The policy is applied to the context the session holds as well, so a debugging session started after `%draws max` draws at the max, while a run under way — a paused debugging session included — keeps the policy it started under; a spelling that is none of the four, or more than one word, is refused and the policy left as it was. Every witness `%check-witness` writes records a fixed policy as `draws by <policy>`, which `%replay` runs under. Same policy as the CLI's [`-draws`](cli.md#running-an-action-many-times) |
| `%clock-step [<seconds>]` | Show or set the step the clock of the runs started from then on — `%action`, `%state`, `%analysis`, a `%runs` row, the debugger's session — ticks by, as a simulation tool's fixed-step clock does: a wait comes due at the first multiple of the step not before the instant it ends, so under `%clock-step 1` a wait of `2.3 [s]` set at `t=0` comes due at `t=3.0`; `0` (the initial state) is a continuous clock, on which a wait comes due exactly when it ends. The step is applied to the context the session holds as well, so a debugging session's waits set after `%clock-step 10` come due on tens, while a wait already queued keeps its instant; a step that is no finite, non-negative number, or more than one word, is refused and the step left as it was. Every witness `%check-witness` writes for a stepped run records it as `clock steps by <seconds>`, which `%replay` runs on. Same step as the CLI's [`-clock-step`](cli.md#running-an-action-many-times) |
| `%unit-system [si\|us-customary\|off]` | Show or set the unit system computed quantities are reported in from then on: `si` reports in coherent SI units, `us-customary` in preferred US customary units (falling back to coherent SI), and `off` (the initial state) leaves each result in the unit its operation gives. Same setting as the CLI's `-unit-system` |
| `%constraint <name>[(<args>)] [<object>]` | Evaluate constraint (assert/assume). Arguments in parentheses bind the constraint's `in` parameters, positionally in declaration order (`%constraint Pkg::Between(3)`) or by name (`%constraint Pkg::Between(low = 3, high = 4)`), evaluated at the prompt like `%calc`'s; an [object reference](#object-references) after them is the subject the verdict is about (`%constraint Pkg::Fits(3.0) Pkg::part`), the object the session holds for the constraint's carrier otherwise. A name no parameter has, more positional arguments than parameters, a parameter left without an argument or default, or a value not of the parameter's type is refused naming it |
| `%invoke <object> <op> [<expr>... \| <p>=<expr>...]` | Invoke an operation of an object's type (an action it owns), performed by that object, given as an [object reference](#object-references) (`%invoke car start`, `%invoke #3 start`, `%invoke car.engine start`), with arguments given as a positional list or as `<parameter>=<expression>` pairs; mixing named and positional forms is refused. Assignments in the body write that object's feature values; declared outputs are reported. An operation given as a `calc` or `constraint` is not supported through this command |
| `%requirement <name>[(<args>)] [<object>]` | Evaluate requirement (subject/assume/require/actor), reporting beside its verdict the `VerdictKind` the body of every verification case verifying it produced. Arguments for its `in` parameters and an object as its subject are written as for `%constraint` (`%requirement Pkg::Under(limit = 5) Pkg::part`) |
| `%satisfy [name]` | Evaluate satisfaction assertions of the model, or of one element, reporting beside each verdict the `VerdictKind` the body of every verification case verifying the requirement produced. Where there is none to evaluate it says so and where an `assert constraint` is checked instead (`no satisfaction assertion in the session (an assert constraint is checked by %validate <usage>, -validate=<usage> on the command line)`) |
| `%eval-all [name]` | Evaluate every attribute value the model states, under each structure definition and each namespace-level usage that holds it, or under the named definition, usage or package: one `✓` line per context followed by `name = value` for each value, the name being the expression `%eval` reads it by. A formula is evaluated with the redefinitions its context states, so a value a definition leaves open is `<undetermined>` there and evaluated under each definition or usage that binds its inputs; a value that cannot be evaluated (a division by zero, incommensurable quantities, a cyclic dependency) is reported `?` with the error. No object is kept ([Evaluating every value](cli.md#evaluating-every-value)) |
| `%validate <object>` | Evaluate every assertion about an object and the objects it holds in turn, given as an [object reference](#object-references) (`%validate car`, `%validate #3`, `%validate car.wheels[2]`): each `assert constraint` the carrier's type declares or inherits, each requirement usage it carries, and each `satisfy` assertion whose subject is in the tree — one verdict per assertion per object, root first and then each held object as the walk reaches it, each naming its object by the path from the one validated (`Demo::car.wheels[2]`, indexes counted from 1; an object a subsetting usage declares is named by that usage, `Demo::assembly.small`, as `%constraint` and `%satisfy` name it, not by its position in the collection it subsets), then one verdict about the object as a whole with its `standing:`. An assertion that could not be evaluated is `?` undecided with the reason, not `✗`; the object is valid only when every assertion holds and every held object was reached, so an undecided assertion, or a walk cut short by an object graph without end, leaves it `not shown valid` rather than valid, and an object no assertion is about `states no assertion to validate` and is not shown valid either. A constraint declared without `assert` is not swept; `%constraint` checks it by name. Verifying verification cases are reported beside a requirement's verdict as `%requirement` reports them. A usage no object is held under is the object another one already reached by reference, or else is instantiated first, and is kept under its name, as `%satisfy` finds and keeps the subjects of its assertions (the usage a path starts from, so `%validate car.engine` instantiates `car`); a definition no object is held under is refused (`no instance of "Demo::Car" (use %instantiate first)`) |
| `%validate-all [name]` | Evaluate every assertion about every usage a package declares, or about the named usage or the usages a named package declares: each part, item, occurrence, port, connection, interface or allocation usage is validated as `%validate` validates one object, in declaration order, the usages nested in it reached as the objects it holds. A usage nothing is asserted about is passed over, and a model in which none states an assertion answers `✓ The model states no assertion about a declared usage`. A usage no object is held under is instantiated first and the object is kept, as `%validate` keeps it ([Validating every usage](cli.md#validating-every-usage)). The RE build ([`sysml_re`](wasm.md#building)), the browser REPL included, leaves `%validate-all` out to stay within its download budget; the default build has it. |
| `%check <name>` | Ask an external SMT solver whether a constraint, requirement or satisfaction assertion *can* be satisfied, and on `sat` print an assignment. Reports `sat`, `unsat` or `unknown`, kept distinct. A value bound with `=` (`attribute limit : Real = 1.0;`) is fixed as declared, since the feature holds it at all times (KerML 1.1 §7.3.4.5), and a *derived* one, an expression over other features of the same element (`attribute volume : VolumeValue = height * width * length;`), is asserted as the defining equation of its variable and listed under `Defined by the model:`, so the assignment's `volume` is the product of the `height`, `width` and `length` it chose — on a part, a constraint or a requirement alike, an equation a redefinition supplies for an inherited feature included. A `default` value (`attribute limit : Real default 1.0;`) or an initial one (`:=`) is not asserted — the question is what the conditions permit where it is overridden — so the answers over one do not move. A value declared through a chain rooted in one of the element's own features (`attribute :>> ok = s.amount > 2.0;` with `s` the requirement's subject, a parameter of it by SysML v2 §7.21.2) is derived too when no object is held for the root, so `=` binds it to the expression's result (KerML 1.1 §7.3.4.5); when an object is held for the root, the chain is read through it and the value it gives is fixed. A feature read as one value that declares and inherits no multiplicity — the usual default `0..*` governs it (KerML 1.1 §7.4.12), as it does a bare `in x : Real` parameter, which SysML v2 §7.6.3 leaves out of the implicit `[1..1]` — is listed under `Assuming … holds one value`: the verdict is about the case where it holds one, and no count is asserted; a feature whose stated, inherited or implicit multiplicity admits several values is refused. Needs `z3` or `cvc5` on `PATH` (or `OPENSYSML_SMT`; see [installing a solver](../guide/01-install.md#installing-a-solver-optional)) and reports an error rather than a verdict when none is installed. Satisfiability is not evaluation: use `%constraint`/`%satisfy` to find out what holds for an object |
| `%explain <name>` | When `%check` answers `unsat`, ask the solver *which* conditions conflict. Prints an unsat core, reduced to a minimal one where `OPENSYSML_SMT_CORE_BUDGET` allows (past it the solver's own core is printed, said not to be necessarily minimal), as the role, the condition (printed as the tree that was checked, an operand parenthesised only where its operator binds looser than the enclosing one: `x > 1.0 and (x < 0.0 or x > 5.0)`), the declaring element and `file:line:col`, in the query's order. A declared domain (a `Natural` being non-negative), a division well-definedness guard, a value bound with `=` (`fixed value: \`BoundLiteral::bound::limit == 1.0, declared by the model\``) or the defining equation of a derived declared value (`defining equation: \`Box::Crate::volume == height * width * length, declared by the model\``, at the declaration's position) can be one of the conflicting conditions. On `sat` there is no conflict to explain and `%check` gives the assignment; on `unknown` no explanation is available. Same solver requirements as `%check` ([installing a solver](../guide/01-install.md#installing-a-solver-optional)); `OPENSYSML_SMT_CORE_BUDGET` bounds the reduction |
| `%solve <name>` | Ask the solver for values that satisfy a constraint, requirement or satisfaction assertion, keeping what is already fixed: the values an object holds, or failing that the literal values the model declares — bound with `=` or given as a `default`, since a declared `default` is the value the object would hold — stay fixed and the rest are synthesised. A *derived* declared value — an expression over other features of the same element, `attribute volume : VolumeValue = height * width * length;` — is neither fixed nor free: its defining equation is asserted, listed under `Defined by the model:`, so the `volume` synthesised is the product of the `height`, `width` and `length` synthesised with it; once the object has materialized the value, it is fixed as held like any other. A declared value that could not be read (a feature it reads holds nothing and no equation can state it) is listed under `Left free, since their declared value could not be read:` with the reason. Prints what was fixed (and by what), what is defined by the model, the values chosen, and a reminder that they are *one* witness of possibly many. `unsat` here means no values exist that are consistent with what is fixed, and names the fixed values and the conditions — a defining equation among them — that conflict. Same solver requirements as `%check` |
| `%configure <name> [<variation>=<variant>...] [all [<count>]] [-json]` | Ask which variants a constraint, requirement or satisfaction assertion permits — or, named a part or definition (a variation family or one of its configurations), which variants every assertion about its objects permits together: its owned and inherited asserted constraints, carried requirements and satisfactions, the collection `%validate` checks, with the values its own features bind with `=` fixed, a `default` left to what the assertions permit, and a derived declared value (`volume = height * width * length`) asserted as its defining equation. With no argument, one consistent selection is synthesised. With `<variation>=<variant>`, the chosen selection is checked and the conflict is named when it is not consistent. With `all`, the consistent selections are enumerated up to `OPENSYSML_SMT_MAX_CONFIGURATIONS` (`all <count>` for a smaller bound), and the report says whether the list is complete or was cut short, either at the bound or because the solver stopped deciding or ran out of time; the selections found so far are still reported. An element that reads no variation point is an error pointing at `%check`; a part or definition asserting nothing about its objects is an error too. A carried requirement applies its required conditions only where its assumptions hold (SysML v2 §7.21.2), and a satisfaction's requirement reads the feature `by` names as its subject, so the values that part declares are fixed too. What a nested part's own objects assert — through the feature, its type or a variant of either — is in the query too, read through the holding feature (`engine.autoPort`), a variant's assertion applying only where the holding variation selects that variant (`engine == '6cylEngine' implies …`), as deep as `%validate` reaches. A variation point declared for one variant alone (`'6cylEngine'`'s `variation port :>> autoPort`) exists only where that variant is selected: it is enumerated and listed under that variant only, and choosing it selects the variant that has it — choosing it against a variant that lacks it is an error naming the selection it needs; a nested part the query cannot read as one object (one that may hold several or none, whose type recurs, or whose assertion is outside the solver's subset) is refused by name with the reason — `%instantiate` and `%validate` an object to check it. A refused selection names the assertion refusing it and where it is declared. Every name in the report — a variation point, the variant fixed or chosen for it, the values in a conflict and the condition, grouped as it was evaluated — is written as the notation does, quoted where it needs quoting (`'Cfg Space'::'Engine Choices'::'4cyl'`). `-json` writes the answer as [one JSON document](#solver-reports-as-json) instead. Same solver requirements as `%check` |
| `%optimize <name> [-json]` | Ask the solver for the best values an `analysis def` (or an analysis usage) admits. Each `objective` is improved as the trade-study definition typing it says (`TradeStudies::MinimizeObjective` or `MaximizeObjective`), over the value its redefinition of the library's `eval` calculation returns (`subject :>> selectedAlternative; in calc :>> eval { expression }`), within the conditions the case requires or assumes and the ones the objective states itself. An objective that instead gives the library's bound `best` a value of its own (`attribute :>> best = expression;`, the spelling earlier releases read) is a validation error, and `%optimize` refuses it pointing at the `eval` spelling. A case states one objective, so a further one to improve lexicographically is the objective of an analysis nested in the case (`analysis thenMargin { objective widest : MaximizeObjective { ... } }`): the case's own objective first, then each nested analysis's in declaration order, inherited ones first; an objective or nested analysis restating an inherited one (by name or `:>>`) stands in its place with the value stated there. A nested analysis is performed as part of the case, so what it asserts holds for the case: every nested analysis's conditions bound the one region all the objectives are improved within, and its own attributes are values of its own, shadowing the case's for its conditions and objective. Prints each optimum with its declared unit and the assignment that attains it. An objective that improves without limit, or a bound no assignment attains, is reported as such and never as a number, and every optimum is verified before it is reported. **Needs `z3`**: optimization is a z3 extension, and a backend without it (cvc5) is an error rather than a plain satisfiability check presented as an optimum. Otherwise the same solver requirements as `%check`. `%optimize` answers a different question from running the case: it finds the best *values* the case's conditions admit over a continuous domain, where `%analysis` executes what the model says over the alternatives it lists. A `TradeStudies::TradeStudy` whose objective applies the case's `evaluationFunction` to listed alternatives is therefore refused, pointing at `%analysis`/`-analysis`/`RunAnalysis`, which evaluate every alternative and report the one selected ([Trade studies](../guide/06-behavior.md#trade-studies)). `-json` writes the answer as [one JSON document](#solver-reports-as-json) instead |
| **Action debugging** ([guide chapter 6](../guide/06-behavior.md)) | |
| `%action <name> [<object>]` | Start an action debugging session, optionally performed by an instantiated object, given as an [object reference](#object-references) (`%action tally car`, `%action tally #3`). `%action <action> <object>` first looks at what the object already performs: naming an action it performs — one that *is* or is *typed by* `<action>` (`%action Robot::run robot`, `%action Run robot`) — attaches to that running performance, with a note saying so, rather than performing it a second time against the same feature values, so the object never runs two of them; `%step`, `%continue` and `%advance` then drive that performance, and `%features` shows what it wrote. A definition the object performs as the body of several usages names no one performance, so `%action` refuses and names the performed usages to name instead. Only an action the object does not perform is started as a fresh performance on it. Under `%engine check`, or `%engine all` with a `%check-*` setting made, the action is checked instead of stepped ([Checking every schedule](#checking-every-schedule-of-an-action-or-a-state-machine)) |
| `%step` | Advance one token step; a token waiting only on the clock (`accept after`, `accept at`) is not stepped, and the report names the `%advance` that would move it |
| `%continue` | Run the action to completion |
| `%tokens` | Show the active tokens |
| `%break <node>` | Set a breakpoint at a node |
| `%stop` | Stop the current debugging session |
| **State machine debugging** ([guide chapter 6](../guide/06-behavior.md)) | |
| `%state <name> [<object>]` | Debug the machine an object exhibits (`%state <object>` after `%instantiate` attaches to that object's own running machine, whether the object is named, `#3`, or `car.controller`), or start a state machine — named, or the object of one the session holds (`%state #2`, `%state monitor.modes`), which exhibits none and so runs afresh — optionally performed by an instantiated object, given as an [object reference](#object-references). `%state <machine> <object>` first looks at what the object already runs: naming a machine it exhibits — one that *is* or is *typed by* `<machine>` (`%state Rover::modes rover`) — attaches to that running machine too, with a note saying so, rather than performing it a second time against the same feature values, so the object never runs two of them; only a machine the object does not exhibit is started as a detached performance, and the report says that too. Naming an exhibited machine alone (`%state Rover::modes`, or its short name `modes`) attaches to the running machine of the one held object exhibiting it — the object `%instances` and `%features` show. Held objects are the ones the session has built: a nested part counts once something has reached it (`%features driver`), and `%state` builds none itself. When no held object exhibits it, or several do, `%state` refuses and names the objects (or, with none held, the types exhibiting it), so that you name one with `%state <object>` or `%state <machine> <object>`; it never guesses, and never performs a machine a type exhibits detached from any object. The machine is addressed by any binding on the way to its body — the exhibited usage, a usage it references, or the definition typing it — so `%state Blink` finds the object exhibiting `spare : Blink`. A machine no type exhibits (a `state def` alone) is started as a detached performance, as there is no object's performance of it to attach to. A definition the object exhibits as the body of several usages names no one machine, so `%state` refuses and names the exhibited usages to name instead. `%step`, `%advance`, `%current` and `%events` then drive that object's machine, and `%features` shows what it wrote. Under `%engine check`, or `%engine all` with a `%check-*` setting made, the machine is checked instead of stepped, up to its initial transition as `%state` alone takes it, `%advance` then searching it up to a horizon ([Checking every schedule](#checking-every-schedule-of-an-action-or-a-state-machine)) |
| `%send <signal>[(<p>=<expr>, ...)] [to <object>]` | Send a signal to an object through the runtime's own message bus, as `send <signal>(...) to <object>` from an action would, for any behavior the object runs to take: a state machine it exhibits, or an action it performs (a top-level `perform`, or one nested in it) whose token is parked at a matching `accept`; the object is an [object reference](#object-references) (`to bulb`, `to #1`, `to rack.lamp`). `<signal>` is a definition the model declares (an `attribute def`, `item def` or other signal-like definition; qualified names allowed). A transition written `when <name>` can also match a bare injected signal by name; `accept <name>` names a declared type. Each argument is written `<parameter>=<expression>` as for `%invoke`, evaluated at the prompt, and must name a feature the signal carries with a value that feature admits (its type and multiplicity, checked before anything is sent); a feature left out is left unset. Without `to`, the target is the object whose machine the current `%state` session is debugging, or failing that the object an `%action <name> <object>` session performs its action on behalf of (the very object it materialized); with no session, or an `%action` session on no object, the command says so rather than guessing. An object that runs no behavior at all is refused. The signal is refused, with each behavior's standing (the machine's current state, the accept the action is parked at or the state of its run), when no behavior of the object accepts it there, or when the guard of every transition it triggers is false — decided as the dispatch would decide it, the payload bound, so a guard that reads it is honoured; a guard that cannot be evaluated is an error. A signal an active state's do behavior is parked at an `accept` for is sent too, though no transition fires on it, reported as `the do behavior of state <s> goes on from its accept`; the step dispatching it lets the behavior go on. A signal a performed action is parked at an `accept` for is sent and reported as `Accepted by performed action "main" waiting at accept g` (an accept in a nested action is placed: `accept h of inner`; an action whose parallel tokens are parked at several accepts for the signal is reported with all of them, `waiting at accept l and at accept r; the step dispatching it lets one of them take it`, as which one goes on is the step's scheduling to decide); the action goes on from the accept when the object's behaviors next run — at the next `%advance`, from any debugging session of the runtime, or the next `%step` or `%continue` of an `%action` session stepping that very execution; only a session drives the runtime, so the report ends with the one to use (`Use %advance <time> to dispatch it`), or, with none open, says to open a `%state` or `%action` session first (so does a session a declaration left running on the runtime of an earlier model: it neither hears the signal nor drives the object). Otherwise it is in flight (shown by `%events`) until `%step` or `%advance` dispatches it, and the transition it triggers fires as it would for a send from an action; should the state or the data a guard reads change before the dispatch, the step that drops the signal says so. An object running several behaviors is sent the signal as a whole: `%send` reports each machine that would fire on it and each action that goes on from its accept, a machine whose guards would drop it leaves it in flight for a sibling that would not, and the report says when the machine being debugged is such a one |
| `%occurrence <name>` | Perform an occurrence definition as the interaction its body states: each message transferred between its lifelines in the order their events admit, reported as the transfers a run of the interaction produces |
| `%events` | Show the event queue and the signals in flight |
| `%current` | Show the current state and configuration |
| `%advance <time>` | Advance the runtime's simulation clock by `<time>` seconds (`SI::s`) — a number, which `s`, `[s]` or `[SI::s]` may follow (`%advance 30`, `%advance 30s`, `%advance 2.5 [s]`, `%advance 30 [SI::s]`); any other text after it is refused — running every state event, action token, change-condition poll and do behavior that comes due, in due order. The clock is the session's, not one debugger's: an `%action` parked at `accept after` and a `%state` machine both move, and the report covers each. A state's do behavior whose action body waits (`do action poll { action wait accept after 3 [SI::s]; then … }`) is parked on the clock too, listed under `Waiting on the clock` and resumed when its instant comes; a transition that leaves the state first ends it, its wait leaving the clock. Two executors due at the same instant run in the order the scheduling policy picks — the one started last first under the default `reverse` — and the pick is a choice point, as is which of two regions' do behaviors due together acts first in a round ([Choice points](../guide/06-behavior.md)). Under `%engine check` there is no run to advance: `%advance` searches the behavior last checked again, up to that instant as its horizon |
| **Control** | |
| `%quit` | Exit the REPL |

**Repository** — the SysML v2 API server the session talks to ([Working with a repository](#working-with-a-repository)):

| Command | Description |
|---------|-------------|
| `%repo [<base path>]` | Show or set the base URL of the SysML v2 API server the repository commands address, seeded from `FLEXO_SYSMLV2_URL` (default `http://localhost:8083`). A bearer token, when the server wants one, is read from `FLEXO_INTEROP_TOKEN`; it is never printed, and nothing is persisted. A plaintext `http://` URL off this machine is refused unless `FLEXO_ALLOW_PLAIN_HTTP=1`, whether `%repo` names it or `FLEXO_SYSMLV2_URL` does; and the token stays on the server it was given for: a redirect or a next-page link to another host, another port or plaintext is refused, not followed with the token |
| `%projects` | List the repository's projects, `<name> (<id>)` one per line, every page of them; `no projects` for an empty repository |
| `%publish [-d] [--project=<project name>] [--branch=<branch name>] <name>` | Publish the elements rooted in `<name>` — a qualified name resolved in the session — as SysML v2 API JSON: when no project is named after it (or after `--project`) a project is created and its first commit made, otherwise a commit on the branch `--branch` names, or the default branch, holding what differs from the branch head under that root — elements under other roots are left in place, and elements are deleted only from a branch the session loaded or published: the commit id and the counts of elements created, updated and deleted are reported, with what was left in place, `nothing to publish` when none differ. An option given twice is a usage error. `-d` sends every derived property the exporter computes; without it the ones the reader recomputes are left out. A project with the same name twice is refused naming both ids |
| `Tab` | Complete meta commands, symbol names (after `%print`, `%instantiate`, `%features` …; a name that needs quoting is offered in quotes, `Q::'the ra` completing to `Q::'the rack'`), object references where a command takes one (`#` offers the ids there are; `car.` offers the object-holding features of `car` — the same ones a path may pass through — a multi-valued one as `car.wheels[1]`, `car.wheels[2]` …; completing reads and materializes nothing, so a part no command has reached yet is offered by type, and only the elements reading it would hold: those the features subsetting it contribute, then anonymous ones up to its lower bound — so an optional part (`spare : Wheel[0..1]`) or an abstract one, which hold only what subsets them, is offered only once something does), the form after `%render <name>` and the palette after `%render <name> dot`, file paths after `%load` and `%save`, and the flags of `%load` and `%publish` with the repository's project names after `--name=`, `--id=` and `--project=` and after `%load` |
| `Ctrl-C` | Discard the line being typed, and any continuation buffered before it; at an empty `sysml>` prompt, exit REPL |
| `Ctrl-D` | Exit REPL |

### Rendering a run

Start a behavior with `%state` or `%action`, or advance an active run, then use `%render-run`:

```text
%render-run timeline
%render-run sequence mermaid
%render-run timeline plantuml link=https://example.test/src/{file}#L{line}
%render-run sequence svg-animated
```

The command reads the current trace and clock without changing either. Enable `%trace on` before
the run to record it; accepted forms are text, Mermaid and PlantUML. `link=<template>` follows the
CLI's `-render-link` placeholders. It links sequence object participants to their type declarations,
and PlantUML timeline lanes and single-state spans to their declarations. Mermaid gantt timelines
and messages are not linked.
Tab completes the run kind, a form or the `link=` option; it does not complete the URL template.

The five solving commands (`%check`, `%explain`, `%solve`, `%configure`, `%optimize`) follow the
design of the `ConstraintSolverService` in OpenMBEE's [HMF](https://github.com/hivecore-dev/hmf)
(Apache 2.0); see [Acknowledgements](../../README.md#acknowledgements). `%check` asks a solver
whether an assertion *can* be satisfied; it is not the `check` engine, which `%engine check`
selects and the next section describes.

### Solver reports as JSON

`%optimize <name> -json` and `%configure <name> ... -json` write one JSON document and no prose,
so a tool reads the answer rather than the report's wording. `-json` may stand anywhere after the
command. Without it the text report is what it always was.

```json
{
  "command": "optimize",
  "reports": [
    {
      "subject": "SolverDemo::MassBudget",
      "status": "sat",
      "solver": "z3",
      "values": [
        { "name": "SolverDemo::MassBudget::mass", "value": "780000.0", "unit": "gram", "dimension": "M" }
      ],
      "optima": [
        {
          "objective": "lightest", "direction": "minimize", "expression": "mass",
          "status": "attained", "value": "780000.0", "feasible": "780000.0",
          "unit": "gram", "dimension": "M"
        }
      ],
      "lines": ["✓ Analysis MassBudget is optimized (z3, 10ms)", "..."]
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `command` | `optimize` or `configure` |
| `reports` | one report per element answered about; always present |
| `subject` | the element, as it was named |
| `status` | `sat`, `unsat`, `unknown`, `unbounded` (an objective improves without limit), `no-optimum` (a bound no assignment attains) or `unavailable` (no answer: the name did not resolve, the element is outside the solver's subset, or no solver ran) |
| `solver` | the solver that answered, `""` when none did |
| `values` | the assignment the solver answered with, `[]` when it gave none: each a `name` and a `value` as the notation writes them, a quantity's `value` being its magnitude with `unit` and `dimension` beside it, and `raw: true` marking a value written as the solver wrote it |
| `optima` | `%optimize` only: per objective, in the order they are improved, its `objective` name, `direction` (`minimize`/`maximize`), `expression`, `status` (`attained`, `bounded`, `unbounded`, `unverified`, `undecided`), the optimum `value`, a `bound` approached and never attained, the `feasible` value the reported assignment attains, `unit`, `dimension`, and the `detail` saying why no optimum was reported |
| `selections` | `%configure` only: the consistent selections found, each a list of variation point `name` and variant `value`. One for a synthesised or checked selection (the same as `values`), every one found under `all` |
| `truncated` | `%configure ... all` only: `true` when the enumeration stopped before showing there is no further selection |
| `lines` | the text report's lines, which carry the explanation — the conflict and the assertion refusing a selection, the reason a solver gave for `unknown`, the error for `unavailable` |

Fields other than `optima`, `selections`, `truncated` and the optional parts of a value or an
optimum are always written. The `sysml` command's exit status is unchanged by `-json`.

## Checking every schedule of an action or a state machine

The `%action` and `%state` debuggers step one run under the schedule `%schedule` set; `%engine
check` puts the behavior to the explicit-state model checker instead, which searches every
schedule the library leaves open — an action's token orders and branches, a machine's
transitions, region orders and the events due together — and reports the first violation,
deadlock or failure it reaches or the features whose final value the schedule decides — the
CLI's [`-engine check`](cli.md#checking-every-schedule-of-an-action-or-a-state-machine), with
the same verdicts and the same bounds. Each violation's line ends `(probability <mass>)`: the
sum of the path probabilities of the search paths reaching it, `≥`-prefixed when the search was
bounded, revisited a state or its reduction left a move out. A machine is searched with its clock run until nothing
more is due; `%advance <time>` after it searches the same behavior again up to that horizon,
and the CLI's `-action` and `-state` with `-advance` (the session's `RunFor`) search the
behaviors named as one invocation on one clock, an action's wait and a machine's timer due
together being a choice the search draws. `%check-property`, `%check-diverge`, `%check-input`, `%check-assume`,
`%check-witness` and `%check-bounds` hold the settings the CLI's `-check-*` flags carry, each
shown with no argument and kept for the session, and `%replay` steps the run a witness records.
A check runs in contexts of its own, so the object it performs on is named as a run can build
it — a declaration to instantiate (`%state Rover::modes Rover::rover`) or a path from one into a
part it holds (`%state Comms::Ground::listen Comms::pair.ground`), the declaration instantiated
once per run for every path under it — not as an object the session holds: `%instantiate`'s
object, `#2` and a path from it are refused naming the rule, the CLI's [Objects an exploration
runs on](cli.md#objects-an-exploration-runs-on). An unknown usage in the path or an index a
single-valued usage takes none of is refused before the search; a part a run finds unbuilt is
that run's error.
Under `%engine all`, `%action` searches once any of them is set — the checker beside the
exploration, `states=<n>` being the one figure each bounds in its own unit — and steps again
once every one is `off`:

```text
sysml> %engine check
engine: check
sysml> %check-witness witnesses
check-witness: witnesses
sysml> %check-bounds depth=3
check-bounds: depth=3, states=1000000 (default), unroll=4 (default), timeout=off
sysml> %action Mission::race
? Action Mission::race: no violation within bounds (5 states, 4 moves, depth 3; bounds hit: depth)
  standing: outcomes (bounded over schedules: 5 states, 4 moves searched, depth=3 (reached))
sysml> %check-bounds off
check-bounds: depth=10000 (default), states=1000000 (default), unroll=4 (default), timeout=off
sysml> %action Mission::race
✗ Action Mission::race: divergent (11 states, 10 moves, depth 6)
  divergent: x ends as 1 or 2
    x = 1 (witness witnesses/Mission.race-x-1.witness)
    x = 2 (witness witnesses/Mission.race-x-2.witness)
  outcome: leftRan = true; rightRan = true; x = 1
  outcome: leftRan = true; rightRan = true; x = 2
  standing: sensitive (witnessed: 11 states, 10 moves searched, witness of 1 choice replayed)
sysml> %engine auto
engine: auto
sysml> %replay witnesses/Mission.race-x-1.witness
schedule: replay:witnesses/Mission.race-x-1.witness
Use %action or %state to start the run the witness records, then %step or %continue
sysml> %action Mission::race
✓ Started action executor for "Mission::race"
```

`%engine smt` puts the action to the symbolic engine instead, which
decides the `%check-property` constraints over every schedule and every value of the free
inputs with an SMT solver (z3: the engine is not covered under cvc5, which leaves some of its
questions `not covered`) — the CLI's
[`-engine smt`](cli.md#deciding-a-property-over-the-inputs): `%check-input` frees a feature the
model binds, `%check-assume` narrows the initial states the claim ranges over, and a violation's
witness names the values the solver chose and replays through `%replay` with them pinned:

```text
sysml> %engine smt
engine: smt
sysml> %check-property Gate::open::positive
check-property: Gate::open::positive
sysml> %check-input limit
check-input: limit
sysml> %action Gate::open
✗ Action Gate::open: at step 0: requirement positive: require condition evaluated to false: n + limit > 0
  inputs: n = 1, limit = -1
  standing: violated (witnessed: witness of 1 input replayed, inputs chosen from their domains: limit = -1)
sysml> %check-assume Gate::open::wide
check-assume: Gate::open::wide
sysml> %action Gate::open
✓ Action Gate::open: holds
  inputs: n = 1, limit : Integer free
  assumed: constraint wide
  standing: holds (proved over schedules and inputs: inputs free in their domains: limit : Integer free, assumed constraint wide)
```

`%check-diverge` under `%engine smt` asks whether the schedule decides a feature — the CLI's
[`-check-diverge`](cli.md#deciding-whether-the-schedule-decides-a-feature): a *sensitive*
verdict names the two final values, the step at which the two schedules part and the move each
took there, and writes a witness per schedule, `-A` and `-B`, either of which `%replay` steps
under `%engine auto`; a feature every schedule ends alike is *holds*, *proved* when no schedule
was cut by the bounds and *bounded* otherwise:

```text
sysml> %engine smt
engine: smt
sysml> %check-witness witnesses
check-witness: witnesses
sysml> %check-diverge x
check-diverge: x
sysml> %action Debug::race
✗ Action Debug::race: sensitive: x ends as 1 or 2; the schedules part at step 3: step 3: 2@left first of 2@left, 3@right against step 3: 3@right first of 2@left, 3@right
  inputs: x = 0
  witness A: witnesses/Debug.race-x-A.witness
  witness B: witnesses/Debug.race-x-B.witness
  standing: sensitive (witnessed: witness of 1 choice replayed, inputs as written)
sysml> %check-diverge y
check-diverge: y
sysml> %action Debug::race
✓ Action Debug::race: holds
  standing: holds (proved over schedules: inputs as written)
sysml> %engine auto
engine: auto
sysml> %replay witnesses/Debug.race-x-B.witness
schedule: replay:witnesses/Debug.race-x-B.witness
```

Each engine reads its own settings: `states=<n>` is the `check` engine's, `%check-input`,
`%check-assume` and `unroll=<n>` the `smt` engine's, and the rest — `%check-diverge` included —
both. A setting made that the engine selected alone does not read is refused when the action
is checked, naming the setting and the engine that reads it, rather than dropped; under
`%engine all` any `smt` setting, like a `%check-property`, puts the action to the `check` and
`smt` engines as a question of what holds.

A check leaves no debugging session behind — `%step` after it reports no active session — and
changes nothing about the debuggers: `%action` under any other engine (`all` included, until a
`%check-*` setting is made), `%step` and `%continue` step one run as before, `%schedule explore` and `%engine explore` are refused at the prompt as
they were, and a declaration unrelated to a running debugger still leaves it running. `%replay` under
`%engine check` says so: `%action` would search again, so it names `%engine auto` as the
selection under which the next `%action` steps the replayed run. A witness of behaviors checked
on one clock replays the same way: `%replay`, then `%action` and `%state` on the one object,
then `%advance` to the horizon, the due order taken as the witness took it.

## Object references

An object reference names one object the session holds. It is one of:

| Form | Denotes |
|------|---------|
| `car`, `Demo::car` | the object `%instantiate car` created, by the name it was created under (unqualified or qualified, quoted segments included) |
| `#3` | the object whose id `%instantiate` printed as `ID: 3`. Ids count up from 1 and never change: an object keeps its id when a later submission carries it over, and when a second `%instantiate` of its name creates a new object — the name then denotes the new one, and `#3` is how the old one is reached (`%instances` lists it as `#3 (ID: 3, displaced from Demo::car)`) |
| `car.fl`, `#3.fl`, `car.fl.hub` | a path from a named object or an id through the features that hold objects, one nested object per segment: parts, ports, connectors, and structured attributes (an attribute typed by an `attribute def` with attributes of its own, which `%features` shows as `Instance(ID: n)`). An attribute holding a plain value ends a path with an error. `.` and `::` are interchangeable in a path, so `car::fl` and `car.fl` are the same object. They differ only in how the root is found: a segment after `.` is always a feature of the object before it, while `::` may also continue the declared name, so the longest `::`-run naming an object the session holds is the root (`Demo::car::fl` is the object `%instantiate Demo::Car::fl` created, if there is one; `Demo::car.fl` is always car's `fl`). A package before `.` is an error naming the `::` spelling to use |
| `car.wheels[2]` | one element of a multi-valued feature (`part wheels : Wheel[4]`), counted from 1 in the order the feature holds them |

Reading a path materializes the nested objects it passes through, exactly as `%features car` does.

A command reports an object under the reference that reaches it — `Demo::car.fl`, `#3.wheels[2]` —
with every name spelled as the notation writes it, so what is printed can be typed back and reaches
the same object: walked features are written after `.`, which is only ever a feature, even where the
`::` spelling would name a declaration an object was created under. A declared name that only looks
like an id or an index is quoted (`Demo::'#3'`, `car.'hub[2]'`), where a generated id or index is not;
`#3` is always an id and `[2]` always an index. A name holding `::` inside its quotes stays one
quoted segment (`Demo::'left::right'`, `#1.'in::ner'`) rather than flattening into a qualification
that would read back as two names.

Every command reports a bad reference in the same words:

```
sysml> %features #9
error: no object #9 in this session: nothing materialized has that identity (the objects are #1, #2)
sysml> %features car.nope
error: Demo::car has no feature "nope" (its features are fl, mass, wheels, and 13 more the library declares)
sysml> %features car.mass
error: mass of Demo::car holds a value (1500.0), not an object
sysml> %features car.wheels
error: wheels of Demo::car holds 4 objects: pick one by index, wheels[1] to wheels[4]
sysml> %features car.wheels[5]
error: wheels of Demo::car holds 4 objects, so wheels[5] names none (indexes run from 1 to 4)
sysml> %features Wheel
error: no instance of "Demo::Wheel" (use %instantiate first)
sysml> %features car.spare
error: spare of Demo::car could not be materialized: multiplicity violation …
sysml> %features T::SA-506
error: "T::SA-506" is not an object reference: "-506" cannot follow SA: segments are separated by . or :: — did you mean T::'SA-506'? Names containing '-' must be quoted.
```

The `Wheel` and `car.spare` failures are typed errors: a name nothing was instantiated under, and a
segment whose feature value the runtime could not materialize, which keeps the runtime's reason as
its cause and is recorded among the session's materialization failures like any other command's.
The last is a reference the notation could not read to its end — a segment is an identifier or a
quoted name, so a bare `SA-506` stops at `SA` — and, as for a `<name>`, the failure offers the quoted
declaration the segments read so far are the start of, when there is one.

A name nothing was instantiated under says what to instantiate when related objects exist. A usage
whose definition alone has an object (`%instantiate Rover` when `%state … rover` wanted the usage) is
reported as `no instance of the usage "Demo::rover": object #1 of "Demo::Rover" is of its definition
"Demo::Rover", not of the usage — use %instantiate Demo::rover to create the usage's object, or name
Demo::Rover to address it`; a definition whose only objects are of usages typed by it names those
objects the same way (`no instance of the definition "Demo::Rover" itself: objects #2 of
"Demo::garage.bays[1]", #3 of "Demo::garage.bays[2]" are typed by it — name Demo::garage.bays[1] or
Demo::garage.bays[2] to address one of them, or use %instantiate Demo::Rover to create an object of
the definition`). A usage reaches its definition through the usages it subsets. Only objects the
session already holds are named, the first five of many (`… (3000 in all)`): the error
materializes nothing to find them.

An id denotes an object the session holds: one it named, one a materialized feature of such an object
holds, an anonymous connector `%features` has shown (`(anonymous connector) = Instance(ID: 4)` — `#4`
is the only way to name it), or one a second `%instantiate` of its name displaced. Instantiating a
name a second time makes a new object and says so — `Demo::car now denotes this object; object #1 is displaced from that name
and stays reachable as #1` — and `#1` goes on reaching the first object on every command, listed by
`%instances` as `#1 (ID: 1, displaced from Demo::car)`. A debugging session over the displaced object
keeps running: the same `%instantiate` notes that it now follows the object as `#1` (or as a path
from that id, `#1.r`, for a nested object), and `%step`, `%advance` and `%continue` go on driving it.
The displaced object is still an object of its definition: `%requirement` and `%satisfy` run a
verification case or `satisfy` the definition owns on it as on the named one, its verdict
labelled `on #1 (displaced from Demo::car)`, and `%constraint` or `%requirement` of a condition
the definition owns names both objects as carriers (`Demo::car, #1`) until one of them is given.
Looking an id up materializes nothing: an id the runtime never issued is `no object #9 in this
session: nothing materialized has that identity (the objects are #1, #2)`, and so is one of an object
made in passing — by `%eval in` on a usage nothing was instantiated under, say — which `%instances`
does not list and `#<id>` completion does not offer. A connector is the one object a submission sets
aside: a declaration that leaves its owner's shape alone keeps the owner and attaches the connector's
ends again when it is next read, and the id `%features` printed for it — anonymous or named — goes on
reaching it and being offered by completion in the meantime, naming it being what reads it — that
one alone, its sibling connectors waiting for their own turn. The id follows the connector's own
declaration, however the owner's connectors are reordered or added to around it; the id of one whose
declaration is gone is gone with it, never handed to another. An end that cannot be attached again is
reported with the id, and the id stays reachable for another attempt: `no object #4 in this session:
the connector that had that identity cannot be materialized again: …`. A connector attached whole is
kept — its ends, its writes, its behaviors — even when an older object's behavior then fails
answering it; that failure is reported as the older object's (`#4 is materialized again, but an older
object's behavior failed: …`), and the next command finds `#4` held.

## Rendering a view

`%render` also accepts `#case` and `#mixed` pseudo-views, plus `#case:<element>` and
`#mixed:<element>` to select an element directly. A declared view can select these kinds with
`render asCaseDiagram;` or `render asMixedDiagram;`, or specialize `CaseView` or `MixedView` from
the bundled `OpenSysMLRenderings` library. The case kind covers use, analysis and verification cases;
the mixed kind combines case, structure, state and action content.

```
sysml> package Demo {
  ...>     private import ScalarValues::*;
  ...>     private import Views::*;
  ...>     part def Wheel {
  ...>         attribute diameter : Real = 16.0;
  ...>     }
  ...>     part def Vehicle {
  ...>         attribute mass : Real;
  ...>         part wheel : Wheel;
  ...>     }
  ...>     part vehicle : Vehicle {
  ...>         attribute :>> mass = 1200.0;
  ...>     }
  ...>     concern def MassBudget {
  ...>         subject s : Vehicle;
  ...>         attribute maxMass : Real = 1000.0;
  ...>         require constraint {
  ...>             s.mass < maxMass
  ...>         }
  ...>     }
  ...>     concern def Modularity {
  ...>         subject s : Vehicle;
  ...>         require constraint {
  ...>             1 < 2
  ...>         }
  ...>     }
  ...>     viewpoint def StructurePerspective {
  ...>         frame concern budget : MassBudget;
  ...>         frame concern modularity : Modularity;
  ...>     }
  ...>     viewpoint structure : StructurePerspective;
  ...>     view def StructureView {
  ...>         satisfy structure;
  ...>     }
  ...>     view report : StructureView {
  ...>         expose vehicle;
  ...>         view detail {
  ...>             expose Wheel;
  ...>         }
  ...>     }
  ...>     view summary : StructureView {
  ...>         expose Vehicle;
  ...>         view detail {
  ...>             expose Wheel;
  ...>         }
  ...>     }
  ...>     view parts {
  ...>         expose Vehicle;
  ...>         render asElementTable;
  ...>     }
  ...> }
✓ package Demo

sysml> %render Demo::summary
Demo::summary - tree rendering (the view states no rendering; a tree is the default)

part def Vehicle
  attribute mass
  part wheel
    attribute ^diameter
view detail
  part def Wheel
    attribute diameter

relationships:
  Vehicle o-- mass
  Vehicle *-- wheel
  wheel --:|> Wheel
  wheel o-- diameter
  Wheel o-- diameter

sysml> %render Demo::summary mermaid
---
config:
  fontFamily: "Helvetica, Arial, sans-serif"
  theme: base
  themeCSS: ".edgeLabel rect { opacity: 1 !important; } .cluster-label .nodeLabel { text-align: center; }"
  themeVariables:
    fontFamily: "Helvetica, Arial, sans-serif"
    fontSize: "14px"
    primaryColor: "#FFFFFF"
    secondaryColor: "#FFFFFF"
    tertiaryColor: "#FFFFFF"
    background: "#FFFFFF"
    primaryBorderColor: "#181818"
    primaryTextColor: "#000000"
    lineColor: "#181818"
    textColor: "#000000"
    noteBkgColor: "#FEFFDD"
    noteBorderColor: "#181818"
    noteTextColor: "#000000"
    clusterBkg: "#FFFFFF"
    clusterBorder: "#181818"
    edgeLabelBackground: "#FFFFFF"
---
%% Demo::summary — tree rendering
flowchart TD
  n0["`*«part def»*
**Vehicle**`"]
    n1("`*«attribute»*
**mass**`")
    n2("`*«part»*
**wheel**`")
      n3("`*«attribute»*
**^diameter**`")
  n4("`*«view»*
**detail**`")
    n5["`*«part def»*
**Wheel**`"]
      n6("`*«attribute»*
**diameter**`")
  n4 --- n5
  n0 ---|"◇"| n1
  n0 ---|"◆"| n2
  n2 -->|"typing"| n5
  n2 ---|"◇"| n3
  n5 ---|"◇"| n6
```

A diagram node's label leads with the kind in guillemets and puts the element's name on the next
line, ` : Type` after it for a typed usage; the text form keeps the keyword first, as the
notation declares it.

A view that states `render asElementTable;` renders as rows: the exposed elements, the elements
declared in them, and the views nested in the rendered one, as aligned columns at the prompt and as
a Markdown table with `markdown`. A standard `GridView` becomes a relationship matrix when a
positive, resolved relationship selector occurs in its own or inherited filter or expose filter;
selectors under `not` do not activate matrix rendering. An explicit `render asElementTable;`
remains an ordinary table. A matrix uses named and unnamed exposed members and recursively owned
members, with sources as rows, targets as columns, and ordered relationship keywords in each cell.
It supports `text`, `markdown`, `csv` and `tsv`; Mermaid, DOT, PlantUML and D2 are refused because a
matrix is tabular. `#matrix` renders all loaded content directly, while `#matrix:<name>` renders
one element.

A document `Diagram` block over a matrix remains a table whichever diagram form is selected,
including `d2`.

```
sysml> %render Demo::parts
Demo::parts - table rendering (render asElementTable)

Element        Kind       Type   Declared in
-------------  ---------  -----  -------------
Demo::Vehicle  part def
mass           attribute  Real   Demo::Vehicle
wheel          part       Wheel  Demo::Vehicle

sysml> %render Demo::parts markdown
<!-- Demo::parts — table rendering (render asElementTable) -->
| Element | Kind | Type | Declared in |
| --- | --- | --- | --- |
| Demo::Vehicle | part def |  |  |
| mass | attribute | Real | Demo::Vehicle |
| wheel | part | Wheel | Demo::Vehicle |
```

The rendering is **tool-defined output**: SysML v2 §10.2 specifies the notation a view is written
in, not how a tool draws it. Mermaid is the machine-readable form for the graph-shaped kinds because
it renders as-is in Markdown, documentation sites and editors without a separate rendering tool, and
has a dedicated state diagram grammar. A table is a Markdown table, since Mermaid has no grammar
for tables. A state rendering reads the lowered state graph and an action rendering reads the
lowered action graph, so what is drawn is what the runtime executes.

Graphviz DOT is the alternative to Mermaid for the `tree`, `interconnection`, `state` and
`action` kinds, for a toolchain that lays diagrams out with Graphviz; writing it needs no
Graphviz installation:

```text
sysml> %render Demo::summary dot
// view: Demo::summary
// kind: tree
// layout: dot
digraph "Demo::summary" {
  graph [fontname="Helvetica"];
  node [shape=box, style=filled, fillcolor=white, color="#181818", fontname="Helvetica", fontsize=14, penwidth=0.5];
  edge [color="#181818", fontname="Helvetica", fontsize=13, penwidth=1];
  "n0" [label=<<font point-size="10"><i>«part def»</i></font><br/><b>Vehicle</b>>];
  "n1" [style="rounded,filled", label=<<font point-size="10"><i>«attribute»</i></font><br/><b>mass</b>>];
  "n2" [style="rounded,filled", label=<<font point-size="10"><i>«part»</i></font><br/><b>wheel</b>>];
  "n3" [style="rounded,filled", label=<<font point-size="10"><i>«attribute»</i></font><br/><b>^diameter</b>>];
  "n4" [style="rounded,filled", label=<<font point-size="10"><i>«view»</i></font><br/><b>detail</b>>];
  "n5" [label=<<font point-size="10"><i>«part def»</i></font><br/><b>Wheel</b>>];
  "n6" [style="rounded,filled", label=<<font point-size="10"><i>«attribute»</i></font><br/><b>diameter</b>>];
  "n4" -> "n5" [arrowhead=none];
  "n0" -> "n1" [dir=back, arrowtail=odiamond];
  "n0" -> "n2" [dir=back, arrowtail=diamond];
  "n2" -> "n5" [arrowhead=empty, class=definition];
  "n2" -> "n3" [dir=back, arrowtail=odiamond];
  "n5" -> "n6" [dir=back, arrowtail=odiamond];
}
```

The drawing is the Standard B&W style of the SysML v2 Pilot visualizer — white fills, thin
`#181818` lines, square definitions and rounded usages, a bold name under an italic keyword line
([the translation](../project/view-rendering-forms.md#style)). A palette name after `dot` fills
the nodes by keyword family, a `part def` and its `part` usages sharing a hue, with black text
kept legible on every fill:

```text
sysml> %render Demo::summary dot okabe-ito
…
  "n0" [fillcolor="#E69F00", color="#E69F00", penwidth=1, label=<<font point-size="10"><i>«part def»</i></font><br/><b>Vehicle</b>>];
  "n1" [style="rounded,filled", fillcolor="#F9F4B3", color="#F0E442", penwidth=1, label=<<font point-size="10"><i>«attribute»</i></font><br/><b>mass</b>>];
…
```

The palettes are `okabe-ito`, `carbon`, `tableau`, `tol-bright`, `tol-muted`, `tol-light`,
`brewer-set2`, `brewer-dark2`, `viridis`, `cividis`, and `none` ([their sources](../project/view-rendering-forms.md#palettes)).
`none` disables palette colour. An unknown name is refused with the list of choices.
DOT, Mermaid, PlantUML and D2 accept palettes;
Mermaid sequence diagrams report that they cannot fill individual participants. A `Diagram` block
of a document states its own ([`palette`](../manual/authoring.md#diagrams)).
A word `minimal` or `full` after the form names how much of a part's ports an interconnection or
mixed rendering draws: `minimal`, the default, the ports an interconnection edge ends at and the ports a part usage declares itself, each a small square on
the part's border named beside it; `full`, every port a part has, labelled `name : Type`
(`%render Plant::loopView dot full`). It is accepted in any order with the palette and the
style, once, and completes beside them.

A word `show=<elements>`, on `%render` and `%viz` alike, names the notation elements the SysML v2 notation makes optional that the
rendering draws besides the ones its view's rendering shows, comma-separated: `parameter-symbols`,
`port-symbols`, `compartments`, `edge-labels`, `keywords`, `multiplicities`, `typings`, `qualifiers`, `annotations`,
or `all` (`%render Lab::useCases dot show=parameter-symbols,edge-labels`); port symbols and
compartments are drawn without it, as are an action's or calculation's parameter pins. It is accepted once, in any order with the other words, with or
without a form before it (`%render Lab::useCases show=edge-labels` draws the text form), and a
name none of the elements has is refused with the names there are
([the elements](../project/view-rendering-forms.md#optional-notation-elements)).

A word `depth=<levels>` on `%render` bounds how many levels of nested elements a tree or
interconnection rendering draws below each exposed element, for that render only, overriding the
`depth` attribute the view states (`%render Fleet::structure depth=1`); `0` leaves the view's own
depth in force. An element at the bound keeps its compartment rows and ports and carries the note
`nested deeper than N levels; not shown`, and the elements directly below the bound are counted
once under `not represented:`. It is accepted once; a value that is no non-negative integer is
refused with the usage ([limiting what a view draws](../project/view-rendering-forms.md#limiting-what-a-view-draws)).

A word after `dot` or `mermaid` names the drawing style. DOT defaults to `blueprint` and also
supports `editorial`; both default to Okabe–Ito semantic accents. Use `dot none pilot` for the
previous DOT look. Mermaid defaults to `pilot`. Both forms support
`cameo`, the look of Cameo Systems Modeler — a diagram frame with a `stm [State Machine] … [ … ]`
header tab, 11 pt Arial, gradient fills in Cameo's colours, a state's `do / Activity` compartment
and the UML pseudo-state symbols ([the measurements](../project/view-rendering-forms.md#the-cameo-style)):

```text
sysml> %render Demo::modes dot okabe-ito cameo
```

An unknown style is refused with the available names. A `plantuml` or `d2` rendering under a style other than
`pilot` writes a `not represented: style cameo` notice: only the DOT and Mermaid forms draw a
diagram in a style. Mermaid draws supported Cameo details and notes the flattened gradients and
omitted frame. A member's own `DiagramLayout::Style` colours it over either look, and a
`DiagramLayout::Note` is drawn beside the member it is about.

A `sequence` or `table` view has no DOT form, and asking for one tells you which form the kind
uses.

The optional `link=<template>` argument can follow the form and any palette, style or port display.
Its placeholders are `{file}`, `{line}`, `{col}`, `{qname}` and `{id}`. `{file}` is the path as
loaded; absolute paths are recommended for `vscode://` or `file://` links. Only located source
declarations are linked. For example, `%render Views::vehicleView dot link=vscode://file/{file}:{line}:{col}`.

PlantUML is the other alternative, for a PlantUML toolchain — the OMG Pilot's own visualizer
draws with PlantUML — and the one that also writes a `sequence` view. It carries the same B&W
style inline as a `<style>` block, so the file stands alone; writing it needs no Java and no
PlantUML jar:

```text
sysml> %render Demo::summary plantuml
@startuml
' Demo::summary — tree rendering
<style>
…
</style>
skinparam wrapWidth 300
hide stereotype
hide circle
hide empty members
class "<size:10>//«part def»//</size>\n**Vehicle**" as n0 <<part def>>
class "<size:10>//«attribute»//</size>\n**mass**" as n1 <<attribute>> <<usage>>
n0 o-- n1
…
@enduml
```

A palette name after `plantuml` fills the same nodes with the same colours DOT would
(`%render Demo::summary plantuml okabe-ito`), a sequence's participants included; after `mermaid`
it fills them likewise, as a `style` statement per flowchart node or a `classDef` per state, a
sequence diagram alone noting it as not represented. A `table` view has no PlantUML form. PlantUML pins no positions, so a view's `DiagramLayout` geometry
rides along as `'` comments; `dot` is the form that honours it
([the PlantUML form](../project/view-rendering-forms.md#plantuml)).

D2 is the third alternative, for a [D2](https://d2lang.com) toolchain, and also writes a
`sequence` view and the requirement, definition and package graphs selected by a `GeneralView`.
A part's parts and drawn ports are containers nested in it, control nodes are
pseudostate glyphs, the B&W look is a `classes` block each node and edge names, and D2 lays the
diagram out itself; writing it runs no `d2`:

```text
sysml> %render Demo::summary d2
# Demo::summary — tree rendering
classes: {
  definition: { style: { fill: white; stroke: "#181818"; stroke-width: 1; font-color: black; font-size: 14 } }
  usage: { style: { fill: white; stroke: "#181818"; stroke-width: 1; font-color: black; font-size: 14; border-radius: 8 } }
  edge: { style: { stroke: "#181818"; font-size: 13; font-color: black; stroke-width: 1 } }
  specialization: { target-arrowhead: { shape: triangle; style: { filled: false } }; style: { stroke: "#181818"; font-size: 13; font-color: black; stroke-width: 1 } }
  composition: { source-arrowhead: { shape: diamond; style: { filled: true } }; style: { stroke: "#181818"; font-size: 13; font-color: black; stroke-width: 1 } }
  reference: { source-arrowhead: { shape: diamond; style: { filled: false } }; style: { stroke: "#181818"; font-size: 13; font-color: black; stroke-width: 1 } }
}
n0: "«part def»\nVehicle" { class: definition }
n1: "«attribute»\nmass" { class: usage }
…
n0 <- n1: { class: reference }
n0 <- n2: { class: composition }
…
```

A palette name after `d2` fills the same nodes with the same colours DOT would (`%render
Demo::summary d2 okabe-ito`), a sequence's lifelines included. A table or matrix view, a case and a
mixed view have no D2 form. D2
pins no positions either, so `DiagramLayout` geometry rides along as `#` comments
([the D2 form](../project/view-rendering-forms.md#d2)).

`drawio` writes the view as an uncompressed [diagrams.net](https://www.diagrams.net) (draw.io)
file, for draw.io desktop, the diagrams.net editor and the VS Code draw.io extension to open and
edit: `%render Demo::summary drawio` prints the XML, every element a cell wrapped in an
`<object>` with its qualified name, positions and routes kept where the view states them, the
other edges routed by libavoid (the diagram panel's router) before writing; a view that
states no layout is laid out in layers by Graphviz's `dot` where one is found (`OPENSYSML_DOT`,
else `PATH`) and on a grid otherwise (draw.io's *Arrange › Layout*, or
`drawio --normalize --layout '[{"layout":"elkLayered"}]'`, arranges it). A palette name after `drawio` fills the nodes as it fills DOT's. Every graph-shaped
kind but a sequence has the form ([the draw.io form](../project/view-rendering-forms.md#drawio)).

To render a view outside the prompt, use [`sysml -render`](cli.md#rendering-a-view).

## Working with a repository

`%repo`, `%projects`, `%load` and `%publish` address a SysML v2 API server — the OMG pilot's
`SysML-v2-API-Services` or Flexo MMS — through the standard `/projects`, `/branches`, `/commits`
and `/elements` resources, as the CLI's [`-sync`](cli.md#reading-and-pushing-a-repository-branch)
does. The server is `FLEXO_SYSMLV2_URL` until `%repo <url>` sets another for the session; a
bearer token comes from `FLEXO_INTEROP_TOKEN` and is never shown, and Flexo's organization from
`FLEXO_SYSMLV2_ORG` where a server has one. Nothing is written to disk.

```text
sysml> %repo http://localhost:9000
API base path: http://localhost:9000
sysml> %projects
Vehicles (9c0e2b3a-…)
sysml> %load Vehicles
loaded project Vehicles (9c0e2b3a-…) at branch main (5d1f…), commit 7a2c…: 13 elements
sysml> part def Truck :> Vehicles::Car;
sysml> %publish --project=Vehicles Truck
commit 0b4e… on branch main (5d1f…) of Vehicles (9c0e2b3a-…): 3 created, 0 updated, 0 deleted
```

A server that cannot be reached, a project or branch that does not exist, and a commit the server
refuses are reported with the status and the server's message; a syntax or argument problem with
the command's usage.
