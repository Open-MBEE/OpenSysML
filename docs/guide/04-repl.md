# 4. The REPL

Running `sysml` without a model starts an interactive prompt. Each thing you type is a declaration, an
expression or a meta-command beginning with `%`. Declarations accumulate into a session model,
and that is the model every command reports on.

```
$ sysml
SysML v2 REPL — %help for commands, Ctrl-D to exit
sysml> private import ScalarValues::*;
✓ import ScalarValues::*
sysml> package Demo { part def Wheel { attribute diameter : Real = 16.0; } }
✓ package Demo
sysml> %eval Demo::Wheel::diameter
✓ Demo::Wheel::diameter
  = 16.0
```

The import is what makes `Real` resolvable, as described in [chapter 2](02-first-model.md). If a
session uses a library type without importing it, the declaration is rejected with
`unresolved reference: Real`.

## What a submission does

A declaration is parsed and validated when you submit it, and the result comes back immediately:
either `✓` with the declared name, or a set of diagnostics. An unfinished declaration continues
on the next line (`  ...>`) until its braces close.

Two things about the session model are worth understanding before you start a long session:

- **A submission adds to whatever namespace is already in the session.** Entering
  `package Demo { … }` again with an extra member merges into the existing declaration
  (`note: added to the existing package Demo (its other members are kept)`) rather than
  replacing its body. Entering an existing member again does replace that member, and the REPL
  says so. An empty body (`package Demo { }`) empties the namespace.
- **A submission invalidates only what it changed.** Objects created with `%instantiate` survive
  as long as the declarations they were built from are untouched, and an `%action` or
  `%state` debugging session over an unaffected declaration keeps running. A surviving object
  keeps its identity but not its execution state: the behaviors its type exhibits or performs
  restart from their initial states. Everything dropped or restarted is reported on a `note:`
  line. A surviving object is the one object every command reads: what an action wrote on it
  before the submission is what `%features` lists, what `%eval` answers for the feature or for
  a member reached through it, and what a debugger session still running writes to afterwards.
  A submission that *does* change the object's declaration drops it, and every command then
  reports the loss rather than answering from a fresh object.

`%list` shows the session's declarations, `%clear` resets the session, and `%save` writes it out
([chapter 7](07-saving-and-rdf.md)). `%clear` discards every declaration, so nothing it held is
available afterwards: it reports what was discarded, and the next command that would have used
something explains why it is gone.

```
sysml> %clear
session cleared
note: 1 instance was dropped because the session was reset; re-run %instantiate
sysml> %instances
(no instances created; 1 instance was dropped when the session was reset — re-run %instantiate)
```

## What a result line shows

An expression typed at the prompt, or given to `%eval` or `%calc`, is answered on a `= …` line
that prints what the result feature holds, in the shape its effective multiplicity gives it:

```
sysml> private import ScalarValues::*;
✓ import ScalarValues::*
sysml> calc add { in x : Integer; in y : Integer; return : Integer; x + y }
✓ calc add
sysml> add(2, 2)
✓ add(2, 2)
  = [4]
sysml> 2 + 2
✓ 2 + 2
  = 4
sysml> (1, 2)
✓ (1, 2)
  = [1, 2]
sysml> calc add1 { in x : Integer; in y : Integer; return : Integer[1]; x + y }
✓ calc add1
sysml> add1(2, 2)
✓ add1(2, 2)
  = 4
```

The square brackets are this project's display notation for a feature holding a sequence of
values; they are not KerML source notation. In the notation `(1, 2)` is a sequence expression,
and `[…]` is a multiplicity (`Wheel[4]`) or the bracket expression that gives a quantity its
unit (`10 [SI::kg]`); on a `= …` line, `[1, 2]` says only that the feature holds two values, and `[4]`
that it holds one.

Why `add(2, 2)` holds its one value as a sequence while `2 + 2` does not comes down to the
multiplicity of each result feature. `add`'s `return : Integer` states none, and a bare `return`
is a reference usage, to which SysML v2 (§7.6.3) gives no implicit `[1..1]`: its effective
multiplicity is the `[0..*]` of `Performances::Evaluation::result`, which it redefines (§7.19.2),
so the one computed value is held as a one-element sequence. `2 + 2` calls the library function
`ScalarFunctions::'+'`, declared `return : ScalarValue[1]`, so its result holds exactly one value
and prints bare; `(2 + 2)` is the same expression in parentheses. To have a calculation's result
print bare, state its multiplicity, as `add1` does: `return : Integer[1]` or `return : Integer[0..1]`
prints `= 4`, while `return : Integer[0..*]` prints `= [4]`, as the bare form does. The same rule
holds for an attribute read on an object: `attribute xs : Integer[0..*] = 4;` reads `= [4]` and
`attribute x : Integer = 4;` reads `= 4`. A feature holding no value reads `= []`, and the null
expression `()` prints `= null`.

The shape does not change the value. KerML has no scalar apart from a sequence of one: a
one-element sequence is its element, so `add(2, 2) == 4` is `true` and `add(2, 2) + 1` is `5`.
Up to 0.10.x the prompt unwrapped a one-element result to its scalar; since 0.11.0 it prints what
the feature holds. The command line reports a calculation the same way
([chapter 3](03-command-line.md#running-behavior)), and so does a notebook cell
([chapter 12](12-jupyter.md#cells)).

## Seeing the model

`%print` writes the session back to the prompt as notation, either the whole model or, if you
give a name, a single element and its body:

```
sysml> package Demo {
  ...>   // how heavy it is
  ...>   part def Vehicle {
  ...>     attribute mass = 1500.0;
  ...>   }
  ...> }
✓ package Demo
sysml> %print Demo::Vehicle
// how heavy it is
part def Vehicle {
    attribute mass = 1500.0;
}
```

`%print` uses the same writer `%save` uses for a `.sysml` file, so it preserves comments and
the original text, re-indented the way a save would indent it, and its output can be typed or
loaded back to rebuild the same model. Names are written as in every other command
(`%print 'My Pkg'::Car`). Printing only reads the session: it creates no objects, and an
`%action` or `%state` session continues across it. An empty session, a name nothing
declares, and a name whose element the session has no source for each get a one-line
report. For RDF output, use `%save` with a `.ttl` path
([chapter 7](07-saving-and-rdf.md)); `%print` emits notation only.

## A name that needs quotes

If the notation requires a name to be quoted (it contains a space or punctuation, or it is a
keyword used as a name), pass it to a command exactly as it is written in the model, quotes
included. A quoted segment may appear anywhere in the qualified name:

```
sysml> package 'My Pkg' { part def Car { attribute m = 5.0; } }
sysml> %instantiate 'My Pkg'::Car
sysml> %features 'My Pkg'::Car
sysml> %eval 'My Pkg'::Car::m
```

Names that do not need quoting are written unquoted, as before. Commands report names back
with the same quoting, so a name returned by `%search` can be pasted into the next command
exactly as it appears.

## Loading files

```
sysml> %load examples/rdf-interop-demo.sysml
sysml> %load examples/*.sysml
sysml> %load examples/
```

`%load` accepts files, globs and directories, and submits their contents as if you had
typed them, with one difference: a loaded namespace remembers which file it came from, so entering
it again at the prompt *replaces* it (`note: replaced package …`) rather than adding to it. To change a
loaded file, edit it and load it again. Tab completion completes paths after `%load` and `%save`,
and meta-commands and symbol names everywhere else.

A specifically named API element-form `.json` file is converted and loaded; directory and glob
expansion collects `.sysml` and `.kerml` files and `.ipynb` notebooks.

A Jupyter notebook (`.ipynb`) loads its code cells, in order, for what they declare: each cell
is a source of its own, named `<notebook> cell <n>` in diagnostics, and the cells' `%` command
lines and expressions are skipped rather than run — the load report counts them. `--cells 1,3-5`
or `--cells tag:<tag>` picks cells; a cell tagged `skip-load` is never loaded. See
[Reusing another notebook](12-jupyter.md#reusing-another-notebook).

A loaded file's references are followed to its neighbors: when the analysis leaves an import, or
a qualified name (`Views::ProjectView`), unresolved at a root namespace that neither the loaded
files nor the standard library declare, the `.sysml` and `.kerml` files beside and below the file
and in the projects around it are searched for one declaring that name, and each is loaded too,
its own unresolved references followed the same way. `%load main.sysml` therefore brings in
`parts/lib.sysml` when `main.sysml` imports `Lib::*` and only `parts/lib.sysml` declares
`package Lib`, and leaves unrelated siblings alone — a sibling declaring a root `Inner` stays out
when `Inner::Thing` is answered by an imported `Lib::Inner`; the same holds for a file named on the
command line. Hidden directories are not searched.

A file the parser cannot read is reported the same way as a typed declaration, with the
diagnostic pointing at the offending line of the file. None of its contents enter the
session, so the next submission is parsed against the model as it stood before the load. In
non-interactive use, a load's diagnostics are errors, so a script that loads a malformed
file fails rather than continuing against an empty session.

An explicitly named API element-form `.json` file is converted to SysML notation before loading;
diagnostic positions refer to the converted notation, not to positions in the JSON document.

Each loaded file is a document of its own, analysed as the editor and the checker analyse it,
while everything typed at the prompt forms one transcript document. The transcript is kept
under the name `<repl>`, which is therefore reserved: a file whose path is literally `<repl>`
is refused by `%load` and by the command line (`cannot load <repl>: the name is reserved for the
text typed at the prompt`) before anything is loaded, like a file that could not be read; name it
`./<repl>` or from another directory to load it. Two consequences follow.

A root-level import serves the file it is written in and no other: after `%load a.sysml`, a
`private import ScalarValues::*;` at the top of `a.sysml` does not make `Real` resolvable in
another loaded file or at the prompt. Write the import where it is used — in each file, or at
the prompt. The packages a file declares stay reachable from every other file and from the
prompt, since root packages share the global namespace.

Two loaded files that both open `package P` declare two root packages of that name. That is not
a duplicate, and the load reports it as a note rather than a warning:

```
sysml> %load a.sysml b.sysml
loaded 2 files:
  a.sysml
  b.sysml
✓ package P
✓ package P
note: P is opened by more than one loaded file; each opening stays a declaration of its own, so a member of one is not visible unqualified in the other — qualify it (P::member)
```

Each file keeps its own identity, which is what lets you reload one of them and replace only
its own contribution. If the two openings were merged into a single namespace, an edit to one
file could silently delete the other file's members. A qualified reference to `P` resolves to
the declaration in the file whose name sorts first — the order the editor gives documents,
not the order the files were loaded in — so `P::A` resolves while `P::B` does not; an unqualified reference
from one opening to the other does not resolve either. Entering a package at the prompt is
unaffected: it still merges into the package already in the session.

### Imports from files beside the prompt

The prompt also follows the imports *you* type. The directory `sysml` was started in is the
session's workspace root (`%workspace` shows it), and when a submission imports or qualifies a
root namespace that neither the session nor the standard library declares, the `.sysml` and
`.kerml` files under that directory are searched for one declaring the name, and the file is
loaded as `%load <file>` would load it — in the same submission, so the import resolves at once:

```
$ ls
lib.sysml
$ sysml
sysml> private import Lib::*;
✓ import Lib::*
✓ package Lib
note: loaded lib.sysml, which declares Lib
sysml> a
✓ a
  = 3
```

`%eval Lib::a` and `%calc Lib::Twice(3)` on a session that has not loaded `lib.sysml` load it
the same way. The loaded file's own imports are followed to its neighbours as a `%load`'s are,
and when the directory holds a `.project.json`, the projects it uses are searched too, through
the same installed-project lookup the command line's project loading performs — never over the
network. Hidden directories are not searched.

A file loaded this way is a loaded file like any other: `%list` shows it, its diagnostics name it
and its line, typing `package Lib { … }` at the prompt replaces it, and `%clear` drops it. One
difference: `%save` leaves it out when the saved file will find it — beside or below the saved
file, where a load of that file follows its imports — so a session saved into the workspace does
not declare `Lib` twice; a save somewhere else, where the import could not be followed, writes the
declarations the typed text imports along with it, so the saved file still loads on its own.

Only a name the typed text leaves unresolved is looked for, and only a file that declares it at
its root loads — nothing else under the directory does; `%load dir/` stays the way to load
everything. When two files under the root declare the same root name, neither loads, and the
submission reports both (`note: Lib is declared by more than one file under …: a.sysml,
b/lib.sysml; load the one meant with %load`); load the one meant by name. A candidate file the parser
cannot read loads with its diagnostics reported against the file, as `%load` reports them. A
name no file declares is reported as `unresolved reference`, as before, and nothing loads.

### Known behaviour

Two evaluation rules of the prompt predate per-file loading and are kept as they are; both are
open to change. A prompt expression (`%eval`, the arguments of `%calc` and `%sweep`) evaluates in
the last namespace declared, and when a loaded file declares it, the expression sees that file's
root imports even though a typed declaration does not — after `%load a.sysml` with
`private import ScalarValues::*; package A { … }`, `%eval 1.5 as Real` resolves while a typed
`attribute y : Real;` reports `Real` unresolved; the alternative is a fallback to the transcript's
own root. A qualified command argument (`%eval A::y`, `%print A::y`) is looked up in the symbol
index, which holds every document's declarations, so with two loaded `package A` it reaches the
member of the second `A` that a reference in a model or in a compound expression cannot (`%eval A`
alone reports `A` ambiguous); the alternatives are a resolver-based lookup for the evaluating
commands, or rejecting a root that resolves ambiguously.

## Finding what a build offers

`%search` looks for a substring across the declared and library symbols and reports the kind of
each match. `%builtins` lists the library functions the current build can evaluate directly,
which tells you whether an expression will evaluate before you write a model around it, and the
package each must be imported from for its bare name to resolve (`x->size()` needs
`import SequenceFunctions::*;`; `SequenceFunctions::size(x)` resolves anywhere).

```
sysml> %search Vehicle
sysml> %builtins
sysml> %view Demo::summary
```

`%engines` lists the analysis engines the build answers checks with — `run` for one execution,
`explore` for every linearization, `sweep` for a table, `solve` for the SMT solver, one
`tool:<name>` per external tool the manifest directory `OPENSYSML_TOOLS` names and one engine
per file of `OPENSYSML_ENGINES`, each with the strongest evidence it can produce and whether
its process was found — and `%engine` picks the one the checks that follow are put to
(`%engine solve`, `%engine spin-bridge` for an external engine, `%engine all` for every engine
that covers the question, `%engine auto` for the default). Listing starts nothing; `%engines
probe` starts each external engine once to check that it describes itself as its manifest does.
Every verdict is followed by its `standing:` line, saying which engine answered and how strong
the evidence is; an external engine's is the strength the interpreter's replay of its witness
earned, whatever the engine claimed ([Analysis engines](../reference/cli.md#analysis-engines),
[External engines](../reference/external-engines.md)).

`%view <name>` reports the elements a view exposes, the views nested inside it, and whether it
conforms to the viewpoints it satisfies. Conformance checking is read-only and reported in
declaration order. Each `satisfy` gets a verdict of `conforms`, `violated` or `unevaluable`,
followed by a verdict for each concern the viewpoint frames; a concern whose condition fails
names the exposed element it failed for and the reason. A `satisfy` inherited from a
specialized view is marked `(from <view>)`. The view restates no framing: every concern the
viewpoint frames is checked against what the view exposes. A concern that states no condition
`conforms` vacuously — a requirement check over no constraint is true — while one that names a
concern that does not resolve is reported as `unevaluable` with the reason. These verdicts are this implementation's own decisions, because SysML v2 leaves
verification verdict semantics non-normative. (The extension
libraries these documents name are maintained upstream at
[Open-MBEE/OpenSysML-Extensions-Library](https://github.com/Open-MBEE/OpenSysML-Extensions-Library)
and vendored here pinned.)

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

sysml> %view Demo::report
view Demo::report
  exposes
    Demo::vehicle (part)
  nested views
    Demo::report::detail (view)
  viewpoint conformance
    satisfy structure (from Demo::StructureView): violated
      concern budget: violated
        Demo::vehicle: satisfaction satisfy MassBudget by Demo::vehicle: require condition evaluated to false: s.mass < maxMass
      concern modularity: conforms
```

When a name cannot be found, the session suggests up to three qualified names it might have meant,
nearest scope first: declarations in the session before library symbols, and a package's direct
member before a name nested inside another element.

## Rendering a view

`%render <name>` renders the exposed elements in the form the view's `render` member specifies: a
containment tree with nested views as subtrees and the relationships between the elements it
draws, an interconnection diagram of the exposed parts
and the connections between them, a state machine's states and transitions, an action's nodes and
successions, a case diagram of cases and their actors, subjects and objectives, a mixed canvas
combining structure, behavior and cases, or a table of the exposed elements. A view that specifies
no rendering is drawn as a tree:

```
sysml> %render Demo::summary
Demo::summary - tree rendering (the view states no rendering; a tree is the default)

part def Vehicle
  attribute mass
  part wheel
    attribute diameter
view detail
  part def Wheel
    attribute diameter

relationships:
  Vehicle *-- Wheel: wheel
```

The tree draws the lines a block definition diagram shows between its boxes, wherever both
ends are drawn: a specialization, subsetting or redefinition from an element to its general one
(a hollow triangle at the general end), a composition (filled diamond at the owner) or reference
(hollow diamond) from an element to the definition typing a part, item, port, attribute or `ref`
usage it owns, labelled with the usage's name and multiplicity, and the typing of a usage whose
owner is not drawn (a dashed line to the definition). A composition is not drawn to a definition
nested in its owner, since the nesting already shows it, nor is a usage's typing drawn when its
owner's composition stands for it. A `Route` about the usage steers its composition edge; a
specialization or typing has no member of its own and is routed by the drawing.

A view that states `render asElementTable;` is rendered as aligned columns instead, listing the
exposed elements, what they declare (an element the view exposes in its own right is a row of
its own, not repeated under what declares it), and the views nested inside the rendered view.

The bundled `OpenSysMLRenderings` library selects cases with `render asCaseDiagram;` and mixed content
with `render asMixedDiagram;`; `CaseView` and `MixedView` provide the same choices by specialization.
For a model with no declared view, `%render #case` and `%render #mixed` draw the loaded content, and
`#case:<element>` or `#mixed:<element>` draws one element directly.

`%viz <name> [<name>...]` is the OMG pilot kernel's spelling of the same: it draws several named
elements in one rendering, choosing the kind from what the names resolve to (a state def draws a
state rendering, a part with connections an interconnection, a package a tree, a mixed set a mixed
rendering) unless `--view <VIEW>` names one, and takes the pilot's `--style` words — `LR` and `TB`
set the direction, `COMPMOST` folds a tree node's owned usages into compartment rows of its box
and `COMPTREE` its ports alone (the pilot's compartment styles, `compartments=most` and `ports` on
`%render`), and a style no form here draws is noted as not represented rather than dropped.
`%viz --view STATE P::Lamp mermaid` writes what `%render #state:P::Lamp mermaid` writes.

`%render <name> mermaid` writes a graph-shaped rendering as a Mermaid diagram, `dot` as Graphviz
DOT, and `plantuml` as PlantUML. `%render <name> markdown` writes a table as a Markdown table.
These forms can be pasted straight into a document or an editor. A diagram node is labelled the way
the graphical notation
heads a compartment — the kind in guillemets, `«part»`, first, then the name, `wheel : Wheel`, on
the next line — while the text form above keeps the keyword leading, as the notation declares it.
If you ask for a form the rendering kind does not support, the REPL tells you which form it does
support. State and action renderings read the
lowered graphs the runtime executes, so the picture reflects what actually runs. The rendering
itself is specific to this implementation, because SysML v2 §10.2 specifies the notation rather
than how a tool draws it.

Rendering only reads the model: it creates no objects, and a `%render` issued between two `%step`
commands leaves an action or state debugging session unchanged. A view that exposes nothing
renders as empty and says so. A rendering kind the build does not produce is reported by
name along with the view, not silently substituted, and an element the rendering cannot
represent is reported rather than left out. The same operation outside the prompt is
[`sysml -render`](../reference/cli.md#rendering-a-view).

### Limiting what a view draws

A tree or interconnection rendering draws everything the exposed elements contain, which on a
model with several levels of decomposition is more than one picture wants. Four mechanisms bound
it ([the details](../project/view-rendering-forms.md#limiting-what-a-view-draws)):

- The view's `filter` conditions prune the walk as well as choosing the roots:
  `view parts { expose vehicle; filter @SysML::PartUsage; render asTreeDiagram; }` draws the parts
  and none of their attributes or ports, and `filter not @Hidden;` leaves out every element marked
  `#Hidden`.
- An attribute `depth` on the view bounds how many levels are drawn below each exposed element:
  `view overview { expose vehicle; attribute depth = 2; render asTreeDiagram; }`. An element at the
  bound keeps its ports and compartment rows and says `nested deeper than 2 levels; not shown`.
  `%render Fleet::overview depth=1` overrides it for one render.
- A `DiagramLayout::Layout` with `collapsed = true` about an element folds what it nests away in
  every form, keeping the ports on its boundary and the connectors that end at them:
  `metadata Layout about vehicle::engine { collapsed = true; }`. A Layout that only
  folds (or only hides compartments with its `show…` switches) needs no `x` and `y`; the form
  still lays the diagram out itself. Give it a position too and the diagram becomes a positioned
  one, in which nodes without a position are left undrawn.
  A start or final node, or a step with no name (which no `about` can name), is still drawn when
  the nodes its edges reach are placed: beside them, or between the steps before and after it.
- Above 10,000 expanded occurrence nodes, repeated definition expansions fold automatically.
  An earlier equivalent occurrence must have been expanded in full with at least as much depth
  available. Later occurrences keep their own and redefined features, positioned elements and
  edge endpoints; a detail note names the earlier occurrence. The view reports how many later
  occurrences and definitions were folded. Smaller views render unchanged, and layout validation
  still checks the complete semantic drawn set.

Together they cut a deep decomposition down to one picture. Mark what every picture should
leave out with a metadata definition of your own, mark what one picture should single out with
another, and let each view say how deep it goes:

```sysml
package Rover {
    private import Views::*;
    private import DiagramLayout::*;
    metadata def Hidden;
    metadata def Shown;
    metadata def Owner { attribute team : ScalarValues::String; }

    part rover {
        part chassis {
            @Owner { team = "Mechanical"; }
            part drive { part controller { part cpu; part firmware; } #Hidden part wheels[6]; }
            #Hidden part suspension;
        }
        #Shown part power { part battery; }
        part comms { #Shown part radio; part antenna; }
    }

    // Two levels below rover, nothing marked Hidden, and no metadata usages drawn as nodes.
    view overview {
        expose rover;
        attribute depth = 2;
        filter not @Hidden;
        filter not @SysML::MetadataUsage;
        render asTreeDiagram;
    }

    // Only the elements marked Shown, each a root of its own.
    view picked { expose rover::**[@Shown]; render asInterconnectionDiagram; }

    // Everything, with drive folded to a single box.
    view folded {
        expose rover;
        render asTreeDiagram;
        metadata Layout about rover::chassis::drive { collapsed = true; }
    }
}
```

`%render Rover::overview` draws `rover`, `chassis`, `drive`, `power`, `battery`, `comms` and
`antenna`; `drive` says `nested deeper than 2 levels; not shown`, and `wheels`, `suspension`,
`radio`'s absent sibling marks and the `@Owner` usage are left out. `%render Rover::overview depth=1`
stops at `chassis`, `power` and `comms`. `%render Rover::picked` draws `power` and `radio` alone:
a filter condition only ever prunes, so neither the ancestors between the marked elements nor
their unmarked contents (`battery`) are drawn — mark everything the picture should hold, or
expose the marked elements' owners and let a `depth` bound the rest. `filter @Shown` on
`expose rover` would reject `rover` itself and render empty, saying so.

## Where an expression is evaluated

`%eval <expression>` evaluates in the namespace the session is currently working in, which is the
most recently declared one, so declaring a scratch package later changes that context. To pin the
context, name it explicitly:

```
sysml> %eval in Demo::Vehicle : mass * 2
✓ mass * 2 (in Demo::Vehicle)
  = 3000.0
sysml> %instantiate Demo::Vehicle
✓ Created instance of Demo::Vehicle
  ID: 1
  Use %features Demo::Vehicle to inspect
sysml> %eval in Demo::Vehicle : mass * 2
✓ mass * 2 (on Demo::Vehicle ID: 1)
  = 3000.0
```

The pinned name may be an element, in which case the expression reads that element's namespace,
or an object reference, in which case the expression reads that object's feature values, the same
values an unpinned `%eval` reads after `%instantiate`. A single `:` separates the context from the
expression; the `::` inside a qualified name is not a separator.

A qualified name in a prompt expression is resolved from that namespace too, the way KerML
8.2.3.5.1 resolves one written in a model: the first segment is looked up from the local namespace
outwards and the remaining segments inside what it found. A member that carries the package's own
name therefore hides the package. In

```sysml
package Rover {
    part def Rover { attribute dryMass = 180.0; }
    calc rangeKm { in charge; in wattHoursPerKm; charge / wattHoursPerKm }
}
```

`Rover` is the part def, so `%eval Rover::dryMass * 2` answers `360.0` and
`%eval Rover::rangeKm(600, 12)` reports `unresolved reference: Rover::rangeKm`. The specification's
global scope qualifier `$::` starts the resolution at the root instead, and pinning the context
reaches the member unqualified:

```
sysml> %eval $::Rover::rangeKm(600, 12)
✓ $::Rover::rangeKm(600, 12)
  = [50.0]
sysml> %eval in Rover : rangeKm(600, 12)
✓ rangeKm(600, 12) (in Rover)
  = [50.0]
```

`-e` on the command line evaluates the same way, so `sysml -e "$::Rover::rangeKm(600, 12)" rover.sysml`
is the command-line form.

### Arguments

The arguments of an invocation — `%calc`, `%analysis`, `%sweep`, `%runs`, `%invoke` and `%check`,
written positionally or, except for `%calc`, as `parameter=expression` — evaluate where `%eval`
does, and the whole list evaluates as one expression list in one run, in the order written, as the
Kernel Semantics evaluate an invocation's argument expressions in one evaluation context. A draw in
one argument therefore continues the stream of the draw before it: under `%seed 7`, `%calc Pair(uniform(0.0, 1.0), uniform(0.0, 1.0))`
binds two different values, the same two that `%eval uniform(0.0, 1.0) - uniform(0.0, 1.0)` draws,
and repeating the command under the same seed binds them again. An argument that fails to evaluate
is reported by its text (`evaluation of argument "x" failed`) or, when named, by its parameter.

## Addressing an object

Every command that takes an object — `%features`, `%invoke`, `%eval in`, and the object `%action`
and `%state` work on — accepts the same three spellings: the name the object was instantiated
under, the id `%instantiate` printed, and either followed by a path into the objects it holds, an
element of a multi-valued feature picked by index counted from 1:

```
sysml> %eval in Demo::Vehicle : mass * 2
sysml> %eval in #1 : mass * 2
sysml> %features Demo::Vehicle.engine
sysml> %features #1.engine
sysml> %features Demo::Vehicle.wheels[2]
```

The id is the object's identity for the rest of the session: a later submission that carries the
object over keeps it, and so does a second `%instantiate` of the same name, which creates a new
object and re-points the name — the first object is still there as `#1`, and `%instances` lists it
as such. A path walks the features that hold objects — parts, ports, connectors, and structured
attributes, the ones `%features` shows as `Instance(ID: n)`; an attribute holding a plain value at
the end of one is not an object, and the error says so. In a path `.` and `::` mean the same
thing, so `Demo::Vehicle::engine` and `Demo::Vehicle.engine` are the same object — with one
difference: what follows a `.` is always a feature of the object before it, whereas `::` may still be
spelling the declared name, which wins when an object was created under it. The forms and
every error a bad reference produces are
listed in the [reference](../reference/repl-commands.md#object-references). <kbd>Tab</kbd>
completes them: `#` offers the ids there are, `car.` the objects `car` holds.

## Command summary

| To find out | Use | Chapter |
|--------|-----|---------|
| what a view shows | `%view`, `%render` | this chapter |
| what an expression is worth | `%eval`, `%eval in … : …` | [5](05-checking.md) |
| what an object holds for each feature | `%instantiate`, `%features`, `%instances` | [5](05-checking.md) |
| whether a check holds | `%constraint`, `%requirement`, `%satisfy`, `%calc` | [5](05-checking.md) |
| whether every assertion about an object and the objects it holds is met | `%validate` | [5](05-checking.md#calculations-constraints-and-requirements) |
| what an analysis case computes and whether its objective holds | `%analysis` | [6](06-behavior.md#running-an-analysis-case) |
| what it computes across a range of one parameter | `%sweep`, `%samples` | [6](06-behavior.md#running-an-analysis-case) |
| whether a check *can* hold at all (experimental, needs [z3 or cvc5](01-install.md#installing-a-solver-optional)) | `%check` | [reference](../reference/repl-commands.md) |
| which conditions conflict when it cannot (experimental, needs [z3 or cvc5](01-install.md#installing-a-solver-optional)) | `%explain` | [reference](../reference/repl-commands.md) |
| what a diagnostic code means and how to resolve it | `%explain-code` | [3](03-command-line.md#checking-as-a-gate) |
| what values satisfy it, keeping what is already fixed (experimental, needs [z3 or cvc5](01-install.md#installing-a-solver-optional)) | `%solve` | [reference](../reference/repl-commands.md) |
| which variants its conditions permit — of one assertion, or of a variation family or configuration over every assertion about it (experimental, needs [z3 or cvc5](01-install.md#installing-a-solver-optional); walkthrough in [Modeling product lines and variability](modeling-product-lines.md#solving-the-family)) | `%configure` | [reference](../reference/repl-commands.md) |
| which values are best for an analysis case's objectives (experimental, needs [z3](01-install.md#installing-a-solver-optional)) | `%optimize` | [reference](../reference/repl-commands.md) |
| what a behavior does, step by step | `%action`, `%state`, `%step`, `%tokens`, `%advance` | [6](06-behavior.md) |
| whether a result depends on the order the run happened to take, and how to replay another | `%schedule`, `%trace` | [6](06-behavior.md#when-a-model-has-more-than-one-valid-run) |
| which engine answered a check, how strong its evidence is, and which engines the build has | `%engines`, `%engine` | [reference](../reference/cli.md#analysis-engines) |
| where a run stopped and why | `%trace`, `%budget`, `%verbosity` | [10](10-troubleshooting.md) |
| whether what is typed is conforming SysML v2 | `%strict` | [3](03-command-line.md#strict-conformance) |

Every command and its arguments is listed in [reference/repl-commands.md](../reference/repl-commands.md).

## Non-interactive use

`-e` evaluates a single expression against a model and exits, using the same session machinery
without a terminal. See [chapter 3](03-command-line.md#running-from-a-script).

---

Next: [5. Expressions, calculations, constraints and requirements](05-checking.md).
