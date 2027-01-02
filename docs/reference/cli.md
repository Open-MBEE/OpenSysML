# SysML CLI Usage Examples

## OSLC element queries

`-query <oslc-query>` loads the model given on the command line and evaluates OSLC Query text
against it, printing one matched element per line as qualified name and metamodel type,
followed by any selected properties. Like `-convert`, it is a mode that inspects the model
instead of running it.

```bash
sysml -query 'oslc.where=sysml:name="wheel"' model.sysml
```

## Interactive Mode (Default)

Start the REPL with no arguments:

```bash
sysml
```

Load files and enter interactive mode:

```bash
sysml model.sysml
sysml types.sysml instances.sysml
sysml wheels.ipynb
```

A file argument is a `.sysml` or `.kerml` file, a directory or glob pattern (every `.sysml`,
`.kerml` and `.ipynb` under it), an API element-form `.json` file, or a Jupyter notebook
(`.ipynb`), whose code cells load as `%load` loads them: declarations only, `%` command lines and
expressions skipped and counted ([Reusing another notebook](../guide/12-jupyter.md#reusing-another-notebook)).

## Non-Interactive Mode

Execute expressions and exit without entering interactive mode.

### Basic Evaluation

Evaluate an expression:

```bash
sysml -e "5 + 3"
# Output: ✓ 5 + 3
#           = 8
```

### Load Files and Evaluate

Load a model first, then evaluate:

```bash
sysml -e "someAttribute" model.sysml
```

**Note:** flags may be written before or after the files — `sysml model.sysml -e "x"`
and `sysml -e "x" model.sysml` do the same thing.

An `-e` expression is evaluated in the last namespace the loaded files declare, as
`%eval` at the prompt is, and a qualified name in it is resolved from there as KerML
8.2.3.5.1 resolves one in a model: when `package Rover` declares a `part def Rover`,
`-e "Rover::rangeKm(600, 12)"` looks inside the part def and reports `unresolved
reference: Rover::rangeKm`, while the global scope qualifier `$::` names the package,
`-e "$::Rover::rangeKm(600, 12)"`. See
[Where an expression is evaluated](../guide/04-repl.md#where-an-expression-is-evaluated).

An `-e` expression is evaluated at model level: over what the declarations state,
not over an object. A feature the model leaves open — an attribute with no value,
or a `[1..*]` or `[0..2]` feature whose count the model does not fix — reads as the
value `<undetermined>`, and so does every expression whose answer depends on it
(`u + 5`, `u > 3`, `size(rack.gear)`, `isEmpty(rack.loose)`). What the model does
fix still answers: `(u > 3) and false` is `false`, `notEmpty(rack.gear)` is `true`,
`size(rack.slots)` for `part slots[3]` is `3`. `<undetermined>` is a value, so the
run exits `0`; a name nothing declares is still an `unresolved reference` and exits
`2`. To read what an object holds, instantiate it (`-instantiate`), where a valueless
feature shows `<unset>` and multiplicity minimums are materialized:

```bash
$ sysml -e "T::u" -e "(T::u > 3) and false" -e "size(T::rack.gear)" model.sysml
✓ package T
✓ T::u
  = <undetermined>
✓ (T::u > 3) and false
  = false
✓ size(T::rack.gear)
  = <undetermined>
```

### Multiple Evaluations

Evaluate multiple expressions in sequence:

```bash
sysml -e "x" -e "y" -e "z" model.sysml
```

### Multiple Files

Load multiple files before evaluating:

```bash
sysml -e "result" types.sysml instances.sysml
```

Every file named on the command line is a document of its own, analysed as the editor and the
corpus gates analyse it, and the files are indexed together so that one file's reference to a
package another declares resolves. Two consequences follow:

- A root-level import serves only the file it is written in. `private import ScalarValues::*;`
  at the top of `types.sysml` does not make `Real` resolvable in `instances.sysml`; each file
  imports what it uses.
- Two files that both declare `package A` are two root packages of that name, not a duplicate.
  A reference to `A` resolves to the declaration in the file whose name sorts first (the
  order the editor and the workspace give documents, whatever order the files were given
  in), so `A::x` resolves where `x` is a member of that declaration.

## Real-World Examples

### 1. Quick Calculation

```bash
sysml -e "10 * 2 + 5"
# Output: ✓ 10 * 2 + 5
#           = 25
```

### 2. Validate Model and Check Constraint

```bash
sysml -e "speedLimit < 120" vehicle-model.sysml
```

### 3. Extract Calculated Values

```bash
# model.sysml contains: attribute totalCost = partCost + laborCost;
sysml -e "totalCost" model.sysml
# Output: ✓ totalCost
#           = 1500.0
```

### 4. Batch Processing

```bash
#!/bin/bash
for model in models/*.sysml; do
    result=$(sysml -e "result" "$model" 2>&1 | grep "=" | awk '{print $2}')
    echo "$model: $result"
done
```

### 5. CI/CD Integration

A pipeline can gate on the exit status: an expression that could not be evaluated
exits `2`, so anything left on stdout is a value you can compare (see
[Exit status](#exit-status)). Compare it literally: a feature the model leaves
open prints the value `<undetermined>` with status `0`, which is not the number
you expected either:

```bash
# Check that a calculated value matches what is expected
expected=42
actual=$(sysml -e "designParameter" design.sysml | awk '/^ *=/ {print $2}') || exit $?
if [ "$actual" = "$expected" ]; then
    echo "✓ Design parameter validated"
else
    echo "✗ Design parameter mismatch: expected $expected, got $actual" >&2
    exit 1
fi
```

Constraint, requirement and satisfy verdicts gate the same way, and report
themselves:

```bash
sysml -satisfy -constraint MassBudget design.sysml   # 0 held, 1 answered false, 2 undecided
```

So does an object validated as a whole — every assertion it and the parts it
holds carry, in one exit status. Over a `Car` that asserts `massOk`, carries the
requirement `light` and holds two `wheels : Wheel[2]` whose `Wheel` asserts
`pressureOk`:

```bash
$ sysml fleet.sysml -validate=Fleet::car; echo $?
✓ package Fleet
✓ assert constraint massOk holds (on Fleet::car ID: 1)
✗ requirement light fails (on Fleet::car ID: 1)
  Required condition evaluated to false: mass < 1000.0
✗ assert constraint pressureOk fails (on Fleet::car.wheels[1] ID: 2)
  Assertion evaluated to false: pressure >= 30.0
✗ assert constraint pressureOk fails (on Fleet::car.wheels[2] ID: 3)
  Assertion evaluated to false: pressure >= 30.0
✗ Fleet::car is not valid: 3 of 4 assertions fail
  standing: violated (witnessed: 1 run under reverse)
1
```

Under `-json` each verdict is a check of its own, `subject` naming the
assertion and the object (`assert constraint pressureOk on Fleet::car.wheels[2]`),
and the last check is the object's, carrying the `plan` and `results` of the
engine that answered.

### 6. Use REPL Meta Commands

Load a file and use meta commands:

```bash
echo "%load model.sysml
%instantiate Vehicle
%features Vehicle
%eval speedLimit" | sysml
```

A whole run is read out the same way. `%features <name>` is bounded, since reading a
feature value builds the objects it holds; `all` lifts the bound and `json` writes the
graph in the shape the API's `Instantiate` returns, so a piped session is how a script
gets the complete state of a large object tree:

```bash
printf '%%instantiate Plant::Context\n%%features Plant::Context all\n' | sysml model.sysml
printf '%%instantiate Plant::Context\n%%features Plant::Context all json\n' | sysml model.sysml \
  | sed -n '/^{/,$p' | jq '.instances | length'
```

The JSON document is written on the listing's own lines, after whatever the load
reported, so a script that reads it takes the output from the first `{`.

## Command Reference

Document-query projections may compute a column with exactly one of
`Column(name = "...", expression = <expr>)`, `Column(name = "...", cell = { in row : <Type>; ... })`,
or `Column(name = "...", path = "<member.path>")`. Expressions run in query scope, cells receive
each row as a typed parameter, and paths read dotted members from each row; see the
[query cookbook](../manual/query-cookbook.md#computed-columns). A cell's direct `row.feature`
reference compiles as a row-property read; deeper chains compile as row-member reads. A path uses
the same member-path parser as `Project` and `OrderBy`.

| Flag | Shorthand | Description |
|------|-----------|-------------|
| `-eval <expr>` | `-e` | Evaluate expression and exit (repeatable) |
| `-explain[=<code>]` | | Explain a diagnostic code, or list all codes when none is given. A code can also follow the flag as a separate argument. Repeatable. See [Diagnostic codes](#diagnostic-codes) |
| `-debug` | | Report every diagnostic over the whole session buffer, with the pass that produced it |
| `-quiet` | | Report errors only, suppressing warnings |
| `-strict` | | Judge the model as conforming SysML v2: notation no pinned production admits, a namespace whose memberships are indistinguishable (`Duplicate of … member name`), and a `:>>` redefinition naming no member of the declaring type (`redefinition-resolves-to-nothing`) are errors, not warnings (see [Strict conformance](../guide/03-command-line.md#strict-conformance)) |
| `-disable-lint <code>` | | Leave the named [lint](diagnostics.md) out of the diagnostics: `undeclared-signal`, `deferred-keeper-unmarked`, `rounded-real-literal`, `unused-definition`, `missing-doc`, `naming-convention`, `empty-enum`, `untyped-usage`, `unused-parameter`, `redefinition-outside-inheritance` or `unit-precedence`; comma-separated or repeated. An unknown code is a usage error |
| `-enable-lint <code>` | | Report the named opt-in [lint](diagnostics.md), off by default, in the diagnostics: `rounded-real-literal`, `unused-definition`, `missing-doc`, `naming-convention`, `empty-enum`, `untyped-usage`, `unused-parameter`, `redefinition-outside-inheritance` or `unit-precedence`; comma-separated or repeated. `-disable-lint` wins over it, and an unknown code is a usage error |
| `-library-root <dir>` | | Look for the installed projects a loaded file's project uses under this directory too, besides the project's own well-known library directories (`lib`, `.sysand/lib`); separated as `PATH` is or repeated, added to `OPENSYSML_LIBRARY_ROOTS`. A directory holding a `.project.json` is a project, and naming one loads its files and those of the projects its usages select; see the [guide](../guide/03-command-line.md#working-inside-a-package-manager-project). A project interchange archive (`.kpar`) is read as the project directory it zips, under a root or named as an input; see [Project interchange archives](../guide/03-command-line.md#project-interchange-archives) |
| `-no-record-cache` | | Parse every file loaded and hold it loaded, reading no interface record from the record cache and writing none: what a run does where `OPENSYSML_RECORD_CACHE=0`. By default a file whose bytes, library, conformance mode and record format match a record in the cache is held as that record — its scopes and symbols without its tree, and the diagnostics its analysis found — and a file analyzed by `-validate`, `-satisfy` or another load writes its record for the next run; see [Interface records](../internals/interface-records.md) |
| `-trace` | | Report each execution step: expression evaluation, calc invocation, action tokens, state transitions, each `choice` the executor made among alternatives the library leaves unordered, naming the alternatives and the one taken, and each `unevaluable guard` it read only to report one and could not evaluate ([Choice points](../guide/06-behavior.md)). Under `-schedule explore` the table is printed first, then the trace of one witness run per distinct outcome, each under a `trace of outcome <n>'s witness (run <r>):` heading ([Exploring every linearization](#exploring-every-linearization)) |
| `-render-run <kind>=<path>` | | Repeatable; write a recorded run's `timeline` or `sequence` as text, Mermaid or PlantUML. The extension `.txt`, `.mmd`/`.mermaid` or `.puml`/`.plantuml` selects a form; use `-render-form` for another extension. `-render-link` links PlantUML timeline lanes and single-state spans and sequence object participants; Mermaid gantt and messages remain unlinked. DOT is refused. Requires `-state`, `-action` or `-advance` and cannot be combined with model/document rendering or schedule exploration |
| `-render-limit <count>` | | The most spans or messages a `-render-run` rendering draws, 200 by default; a rendering cut short says so in a note on stderr naming the instants not drawn. Refused without `-render-run` |
| `-convert <format>` | | Convert the model instead of running it: `sysml`, `kerml`, `text`, `ttl`, `turtle`, `rdf`, `api-json` or `json`. Converting notation to notation reformats it: in a body that holds statements, each statement and the closing `}` start a new line, nesting is indented, and consecutive blank lines are reduced to one. No line break is added before what goes on after a `}` or `;` (`} else {`, `} until done;`, `entry; then Off;`), before a note that follows one (`} // end`), or in a body that is empty or holds only comments or only an expression. Only white space and line endings change: every token and comment keeps its order and text, apart from the line endings and indentation inside a multi-line comment or note (see [Saving and RDF](../guide/07-saving-and-rdf.md#converting-from-the-command-line)). `ttl` writes the RDF graph in Turtle, `api-json` the same graph as the API's JSON element objects; both are [experimental](rdf-mapping.md#status-experimental) and every run that converts either says so on stderr (see [the RDF mapping](rdf-mapping.md)). The model argument may be a Flexo MMS project branch URL — `http(s)://host[:port][/base]/projects/{project}/branches/{branch}` or `flexo://{project}/{branch}` — both naming the endpoint `FLEXO_SYSMLV2_URL` configures — which is read as its head commit's RDF graph; see [Reading and pushing a repository branch](#reading-and-pushing-a-repository-branch) |
| `-stdlib` | | With `-convert ttl` or `-convert api-json`: convert the bundled standard library as one model instead of loading model files. See [Publishing the standard library](#publishing-the-standard-library) |
| `-library-references <file>` | | With `-convert api-json`: write the referenced standard-library name table to this JSON side file; the element array stays unchanged ([Normative library identity](rdf-mapping.md#normative-library-identity)) |
| `-inherited-members` | | With `-convert api-json`: also write on every Namespace and Type the derived lists that repeat its inherited and imported members (`membership`, `member`, `inheritedMembership`, `importedMembership`, `featureMembership`, `feature`, `inheritedFeature`); off, an element carries its owned structure (default off) |
| `-interchange` | | With `-convert api-json`: write each element as the normative OMG `SysML.json` describes it (KerML 10.4): only the properties of its metaclass, every derived one stated (an empty one as `[]` or `null`), the inherited members included, and uuid ids for a model in the notation unless `-id` says otherwise (a graph read from Turtle, API JSON or a repository branch keeps its ids); the mapping's own `sysx:` keys are left out, a source note (`sysx:Note`) is not written, and a pseudostate, which the mapping types outside the metamodel as `sysx:Pseudostate`, is written as the default form writes it, so the document is for exchange, not for reading back as written. A name the model does not resolve is kept as a reference to the id the name mints, with the name in a `TextualRepresentation` of language `x-sysmlv2-unresolved-reference` the relationship owns. A graph read in an external writer's element form gets its derived properties from the statements it carries: one resting on an implied element the graph omits is written empty, and a property the graph owns but does not state stays absent. A property this implementation does not derive stays absent (default off) |
| `-include-library-stubs` | | With `-convert api-json`: restore the pre-0.11.0 ownerless library stubs for legacy readers (default off) |
| `-include-implied` | | With `-convert ttl` or `api-json` of a model in the notation: include the model's implied relationships (KerML 8.3.2.1) — each implied specialization, redefinition, type featuring and binding connector as an element stating `isImplied`, with the elements held for it, every element stating `isImpliedIncluded`. With `-o` naming a file, a provenance record is written beside it as `<output>.prov.ttl`: a PROV-O document naming, for each included relationship, the semantic constraint that requires it, its specification and the constrained element, bound to the output by digest; a later conversion to that file without the option removes the record unless the output is still the model it describes; output to stdout gets a notice instead. With `-convert sysml` or `kerml` they are left out and a notice says so, the notation having no form for an implied relationship. Refused without `-convert`, for a model read from a graph, where the input or the `-o` output is a repository branch, and with `-interchange`, whose document carries no marker to read them back by; `-interchange` likewise refuses a graph that was written with the option (default off; see [the RDF mapping](rdf-mapping.md#implied-relationships)) |
| `-rdf-profile` | `flexo` | With `-convert ttl`: the convention metamodel properties are stated in. `flexo` states each under its unqualified name (`sysml:declaredName`), as Flexo's SysML v2 graphs do. `ontology` states each under the IRI of the metaclass that declares it (`sysml:Element_declaredName`), as the SysML v2 OWL ontology names it, and writes a statement the ontology has no property for as `sysx:flexo_<name>`. An ontology-profile graph is written and not read back: it is refused as input, with `-include-implied` and as output to a repository branch. The flag, either profile named, is refused on any other target. See [the ontology profile](rdf-mapping.md#the-ontology-profile) |
| `-refuse-unverified-implied` | | With `-convert` of a `ttl` or `api-json` input that includes implied relationships: refuse the input unless the provenance record beside it, `<input>.prov.ttl`, vouches for it — it describes this written model and these implied relationships by digest and was written against this standard library, these specification versions and by this version of the tool. Without the option such an input is analyzed again, and a warning says why it is not verified and which included elements differ from those the model implies; the output keeps what the input states. See [Reading an included export](rdf-mapping.md#reading-an-included-export) |
| `-unit-system <system>` | | Report every computed quantity in one unit system, `si` or `us-customary`. A sum, difference, product, quotient or power is reported in the system's unit for its dimension; without the flag a sum stays in its left operand's unit and the others reduce to coherent SI units, as before. It is a reporting setting: the model evaluates as it does without the flag, so no value read bare (`ToInteger`, `.num`) and no verdict depends on it. Under `us-customary` a result is reported in the US customary unit preferred for its quantity kind (`ft`, `lb`, `lbf`, `°R`, `ft²`, `ft³`, `ft/s`, `ft/s²`, `ft⋅lbf`, `lbf⋅ft`, `ft⋅lbf/s`, `lbf/in²`, `lb/ft³`, `ft³/s`, `lb/s`, `lbf⋅s/ft²`), and the coherent SI unit where the system has none. A feature's declared type decides between units of one dimension (`EnergyValue` is `ft⋅lbf`, `MomentOfForceValue` is `lbf⋅ft`); a result of such a dimension with no declared type stays in the coherent SI unit. A literal keeps the unit it is written in, `QuantityCalculations::ConvertQuantity` keeps the unit it was asked for, and a point on a scale, a cyclic value, a vector in a coordinate frame and a tensor over a measurement reference keep theirs. Any other name is refused before the model runs. See [Checking](../guide/05-checking.md#choosing-a-unit-system) |
| `-keep-line-breaks` | | With `-convert sysml`, `kerml` or `text` of a model in that notation: do not insert line breaks to lay statements out one per line. Indentation, spacing and blank lines are still normalized (default off), and the flag outranks an `.editorconfig`'s `sysml_keep_line_breaks`; refused with any other conversion, including one to notation from `ttl` or `api-json` |
| `-check` | | With `-convert sysml`, `kerml` or `text` of models in that notation: write nothing, print the name of each file whose text is not what the conversion would write, and exit `1` if there is one. Honours `.editorconfig` and `-keep-line-breaks`; refused with `-o` and with any other conversion. See [Checking without writing](../guide/07-saving-and-rdf.md#checking-without-writing) |
| `-migrate <format>` | | Migrate a SysML v1 model — UML XMI, an Eclipse UML2 `.uml` file or a MagicDraw/Cameo `.mdzip` archive — to SysML v2 instead of running it, writing `sysml`, `kerml`, `ttl`, `turtle`, `rdf` or `api-json`. A migration is ledgered, not lossless: every v1 element is **mapped**, **approximated**, **unmapped** or **skipped**, and the run says so in a one-line summary, or element by element with `-migration-report`. The input is named by its `.xmi`, `.uml` or `.mdzip` extension or by `-from`; a migration that wrote nothing of a model holding elements says so in the summary and exits `3`, and is not pushed to a repository branch; v2 input is refused with a pointer at `-convert`, and `-convert` on a v1 model is refused with a pointer here, since a migration is not a conversion (experimental; see [SysML v1 migration](sysml-v1-migration.md)) |
| `-bundle <dir>` | | Write the project directory (`.project.json` and the files beside it) as a project interchange archive (KerML 1.0 §10.3, `.kpar`), to `-o` or to `<name>-<version>.kpar` after the project. Members are sorted and carry a fixed timestamp, so two runs give the same bytes; a `.meta.json` the directory lacks is generated (index, SHA256 checksums, `SOURCE_DATE_EPOCH` as the creation time when set). Takes no model; see [Project interchange archives](../guide/03-command-line.md#project-interchange-archives) |
| `-unbundle <file>` | | Write the project interchange archive out as a project directory, to `-o` or to `<name>-<version>`, which must be new or empty; the archive is checked first (both files at the top level, index and checksums naming members, checksums verified). Takes no model |
| `-from <format>` | | Input format for `-convert` or `-migrate`: the `-convert` formats, `xmi`/`uml`/`mdzip` for a SysML v1 model to `-migrate` (experimental), or `fmu` for a Functional Mock-up Unit to import as a `calc def` evaluated through the `tool:fmi` engine (default: from the input's extension; `.xmi`, `.uml`, `.mdzip` and `.fmu` are recognized) — see [SysML v1 migration](sysml-v1-migration.md) and [FMI models (FMUs)](fmi.md) |
| `-migration-report <file>` | | With `-migrate`: write the element-by-element migration report to this file, JSON when it ends in `.json` in any letter case, text otherwise. Without it the one-line summary goes to stderr |
| `-migration-results <file>` | | With `-migrate`: write the simulation tool's run configurations (`SimulationProfile:SimulationConfig`) and the result snapshots it stored for each of them to this JSON file — the sidecar `-compare-results` reads against the migrated model. See [Comparing a migrated configuration with the tool's results](#comparing-a-migrated-configuration-with-the-tools-results) |
| `-layout <file>` | | With `-migrate`: read this MTIP export (HUDS XML) and write the diagram geometry it records as [DiagramLayout](../project/diagram-layout-annotations.md) annotations in the migrated views ([Layout from an MTIP export](sysml-v1-migration.md#layout-from-an-mtip-export)) |
| `-image-base-url <url>` | | With `-migrate`: the absolute http(s) URL a comment's relative `<img src>` — a path the View Editor serves, such as `/projects/.../png` — is resolved against, so the migrated document's `Image` block points at the server instead of losing the image (see [SysML v1 migration](sysml-v1-migration.md)) |
| `-portable` | | With `-migrate`: append the OpenSysML library packages the output refers to, so the one file loads in a tool that ships only the standard library; the report names them (see [Portable output with `-portable`](sysml-v1-migration.md#portable-output-with--portable)) |
| `-project-id <id>` | | With `-migrate`: bind the migrated model to this repository project and write each v1 element's `xmi:id` as the identity of its v2 declaration, so a later migration of the edited v1 model identifies the same elements; the id is not empty or blank and holds no control character (see [Stable identity with `-project-id`](sysml-v1-migration.md#stable-identity-with--project-id)); `-strict` writes none |
| `-fix` | | Rewrite the model files in place with the fix of every diagnostic that has one to apply unprompted — its preferred fix, or its only one — and analyze again until a round fixes nothing; the lints kept by `-enable-lint` and `-disable-lint` are the ones fixed (see [Refactoring the model](#refactoring-the-model)) |
| `-rename <element>=<name>` | | Rename the element named by qualified name, and every reference to it in the files given, in place; refused when a reference would not survive. Repeatable, applied in order with `-extract-definition` and `-inline-definition` as one edit |
| `-extract-definition <usage>[=<name>]` | | Extract the usage into a definition of its kind, in place: `part engine : A { … }` becomes `part def Engine :> A { … }` followed by `part engine : Engine;`. Without a name the definition takes the usage's with its initial in upper case. Refused when a reference would no longer reach what it does. Repeatable |
| `-inline-definition <definition>` | | Inline the definition into the one usage it defines, in place, the inverse of `-extract-definition`; refused when anything else names the definition. Repeatable |
| `-render <view>` | | Render this view of the model (every file named, loaded as one) instead of running it, in the form its `render` member states (see [Rendering a view](#rendering-a-view)) |
| `-render-all <dir>` | | Render every declared view into the directory, one artifact per view |
| `-import-diagram <file>` | | Import a diagrams.net (draw.io) file that `-render-form drawio` wrote and a user edited in draw.io: the view it names is rendered and exported again, and what differs — a node moved, resized or collapsed, an edge re-routed, a cell recoloured, the page resized, a note or picture moved — is written into the model as `DiagramLayout` metadata (`Layout`, `Route`, `Style`, `Canvas`, `Note`, `Picture`) in the view's body, through the model editor the diagram panel uses. Cells naming no element, elements the rendering lacks and deleted cells are reported, never created or deleted; so is a change no annotation carries yet. The annotations go in the view's body, those of a node a nested view draws in that nested view's body; the LSP request and MCP tool take `inline` to write them beside the elements instead (but for one the view's body already states about an element, which is rewritten there), the CLI does not. The model files are rewritten in place; the planned edits are listed on standard output (see [Round trip](../project/view-rendering-forms.md#round-trip)) |
| `-view <view>` | | The view `-import-diagram` imports when the file has several pages, and the view `-import-structure` draws a page into that was drawn in draw.io from scratch and so records none; by default the one page's view |
| `-drawio-library` | | Print the OpenSysML shape library for diagrams.net (draw.io) and exit: save it as a file and open it with *File > Open Library*; each shape is stamped with its kind, so `-import-structure` declares a shape of it under the name its label reads, a label of several words as one quoted name (`Front Wheel` is `'Front Wheel'`). The same file is committed as [`editors/drawio/OpenSysML.xml`](../../editors/drawio/OpenSysML.xml) |
| `-import-structure` | | With `-import-diagram`, let the file author the model as well as lay it out: a shape drawn in draw.io labelled `«kind» name` or `kind name`, a named shape of the `-drawio-library` (or a copy of an exported shape retyped to a new name) declares that element in the element it is drawn inside, a line drawn between two elements declares a `connection` (a `transition` between states, a `succession` between actions, or the kind its label states as `«kind» name`), and an element or declared line whose cells were deleted is deleted from the model, never cascading — and only when the file records the render options this import renders with: a file written with `-render-depth` or by an earlier version has its missing cells reported instead. What the model editor refuses — an unknown kind, a taken name, an element something still refers to — is reported and the rest is imported. Without the flag these are reported and the model keeps its structure. The file is compared with the model as it is now, so import a file exported from this model, and read the `-dry-run` diff first |
| `-dry-run` | | With `-import-diagram`, `-fix`, `-rename`, `-extract-definition` or `-inline-definition`, print the planned edits and a unified diff of each file they would change, and write nothing |
| `-graphs <subject>` | | Write the lowered graph of this action or state machine, and of every behavior it performs, as the canonical `graphs:1` JSON an external analysis engine is sent ([the `graphs:1` model form](external-engines.md#the-graphs1-model-form)) to stdout, or to `-output`. The subject is a qualified name, definition or usage; a name that is no behavior, or that nothing declares, is refused with exit status 2. Cannot be combined with checks, rendering, `-convert`, `-migrate`, `-query` or `-eval` |
| `-render-form <form>` | | Form `-render` or `-render-all` writes: `text`, `mermaid`, `markdown`, `dot`, `plantuml`, `d2`, `drawio`, `csv` or `tsv` (default for `-render`: `text` when stdout is a terminal, otherwise the kind's machine-readable form — Mermaid for a graph-shaped kind, `markdown` for a table or matrix — whatever the extension of `-o`; for `-render-all`: each kind's machine-readable form). D2 writes `tree`, `interconnection`, `state`, `action`, `sequence`, `requirement`, `definition` and `package` renderings; case and mixed views refuse it with a typed error. `drawio` writes an uncompressed diagrams.net file for every graph-shaped kind but `sequence` |
| `-render-palette <name>` | | Palette for `-render` and `-render-all`: `okabe-ito`, `carbon`, `tableau`, `tol-bright`, `tol-muted`, `tol-light`, `brewer-set2`, `brewer-dark2`, `viridis`, `cividis` or `none`. Blueprint and Editorial DOT default to semantic Okabe–Ito; `none` disables palette colours. Set `OPENSYSML_RENDER_PALETTE` to choose a CLI default (see [Rendering a view](#rendering-a-view)) |
| `-render-link <template>` | | Link nodes and edges back to their source in rendered diagrams. Templates accept `{file}`, `{line}`, `{col}`, `{qname}` and `{id}`; `{file}` is the path as loaded, so pass absolute paths for `vscode://` or `file://` links. Applies to `-render`, `-render-all`, document diagrams and `-render-run`; without one of those render targets it is refused |
| `-render-style <style>` | | Drawing style for view and document diagrams: `blueprint` (DOT default), `editorial` (DOT), `pilot` (Mermaid default and the previous DOT look), or `cameo` (DOT or Mermaid). Set `OPENSYSML_RENDER_STYLE` to choose a CLI default (see [Rendering a view](#rendering-a-view)) |
| `-render-ports <display>` | | How much of a part's ports an interconnection or mixed rendering of `-render` or `-render-all` draws: `minimal` (the default), the ports its interconnection edges or mixed connectors end at and the ports a part usage declares itself, each a small square on the part's border named beside it, or `full`, those and the ports a part has from its definition, labelled `name : Type`. An unknown name is refused with the two there are |
| `-render-lines <routing>` | | How the `dot` or `plantuml` form of `-render` or `-render-all` routes its edges: `splines` (the default) leaves each engine its curved routing unstated, `ortho` draws axis-parallel segments: the DOT form lays the drawing out itself (with Graphviz's layered `dot`, found through `OPENSYSML_DOT` or on `PATH`, else on a deterministic grid under a `// not represented:` notice naming what to install), routes every edge with libavoid so it ends on its port square with its label on the route, and writes the positioned graph (`layout=neato`, pin nodes, edge `pos`) for `neato -n2` to draw, as its `// layout:` header says; an edge it leaves unrouted keeps `splines=ortho` and an `xlabel`; `skinparam linetype ortho` in PlantUML and `polyline` straight segments (`splines=polyline`, `skinparam linetype polyline`) — the Pilot visualizer's `ORTHOLINE` and `POLYLINE` styles. Mermaid and D2, which route no edge themselves, note the routing as not represented; text and the tables ignore it. An unknown routing is refused with the three there are; without something to render it is refused likewise (see [Rendering a view](#rendering-a-view)) |
| `-render-direction <direction>` | | Direction a graph-shaped form of `-render` or `-render-all` flows in: `TB` (top to bottom), `LR` (left to right), `RL` or `BT`, in either case; unset leaves the direction the view states with a `DiagramLayout::Arrangement` in its body, else each kind's default (an interconnection or case rendering reads left to right in Mermaid, the others top-down). Mermaid (`flowchart`, and each nested subgraph's `direction`), DOT (`rankdir`) and D2 (`direction`) draw all four; PlantUML draws `TB` and `LR` and notes `RL` and `BT` as not represented; draw.io lays a view that states no layout out in the direction where Graphviz places it, and otherwise keeps its positions and notes the direction; text and the tables ignore it. An unknown direction is refused with the four there are; without something to render it is refused likewise |
| `-render-show <elements>` | | Optional notation elements `-render`, `-render-all`, `-render-document` and `-render-documents` draw besides the default (port symbols, compartments and keywords; an action's parameter pins are always drawn), comma-separated: `parameter-symbols`, `port-symbols`, `compartments`, `edge-labels`, `keywords`, `multiplicities`, `typings`, `qualifiers`, `annotations`, or `all`; added to what the view's own rendering shows. |
| `-render-depth <levels>` | | How many levels of nested elements `-render` and `-render-all` draw below each exposed element of a tree or interconnection rendering, overriding the `depth` the view states; `0` (the default) draws every level the view allows. |
| `-render-overlay <overlay>` | | What `-render` or `-render-all` draws over a requirement rendering: `verdicts` runs the verification cases verifying each requirement and labels and colours it by their verdicts. Refused on another kind, by name when unknown, and without something to render (see [Rendering a view](#rendering-a-view)) |
| `-render-unplaced <placement>` | | Where a graph form of a view some `DiagramLayout::Layout` positions puts the nodes none does: `omit` (the default) leaves them, and the edges at them, undrawn in every form, so the `mermaid`, `dot`, `plantuml` and `d2` forms draw one node set; `strip` draws them too, in rows below the `dot` drawing, clear of the canvas and every positioned box, and among the placed nodes in the forms that lay nodes out themselves. Under `omit`, `-render` and `-render-all` report on stderr how many nodes were left undrawn and name `-render-unplaced strip`. Applies to `-render`, `-render-all` and the diagrams of `-render-document` and `-render-documents`; a view with no positioned node is laid out as before whichever is named. An unknown placement is refused with the placements there are (see [Rendering a view](#rendering-a-view)) |
| `-render-compartments <folding>` | | How a graph or text form of a tree view folds a node's owned members into compartment rows of its box instead of boxes of their own: `positioned` (the default) folds only the layout-less members of a tree some `DiagramLayout::Layout` positions, as `-render-unplaced` describes; `most` folds every owned usage that has no `Layout` of its own and no definition or package nested under it (the pilot's `COMPMOST`), so `part sensor : Sensor` reads `sensor : Sensor` in its owner's `parts` compartment; `ports` folds the port usages alone, the ports nested under them listed as `hub.bearing` rows (the pilot's `COMPTREE`). An edge at a folded member moves to its owner, the owner's containment of it is dropped as the nesting the row stands for, and the `not represented` notice counts the members drawn as compartment rows of their owner. Applies to `-render`, `-render-all`, `-render-document` and `-render-documents`; needs one of them. |
| `-render-roles <drawing>` | | How a use case, analysis case or verification case rendering draws the actors and subjects of its cases: `separate` (the default) draws each role of each case as a node of its own, as the notation does (SysML v2 §8.2.3.25), since each is a parameter of its own case; `shared` draws the actors that have the same name and type in several cases, and the subjects that do, as one node associated with each of those cases, so a view of three cases about one `machine : Machine` draws it once. An actor and a subject are never drawn as one, nor are roles whose names or types differ, an unnamed role or an objective; every case keeps its own associations. Applies to every form and to the data of `-render`, `-render-all`, `-render-document` and `-render-documents`; needs one of them. |
| `-render-document <name>` | | Compile a document definition (a `part def` specializing `DocumentQueries::Document`), run its queries against the model, render its diagram blocks through the view engine and write the result as CommonMark Markdown, as `%render-document` does. Paragraphs may hold inline runs (`Span` with a `plain`/`emphasis`/`strong`/`code` style, `Link` to a URL, `Ref` linking to another content block's anchor); a query-backed paragraph or list styles its projected values through nested `SpanColumn`/`LinkColumn` column runs; a table with a `groupBy` column writes one subtable per group value, with the query's projected properties and computed `Column` names as its columns. A `Diagram` block embeds a declared view, or an element with a stated rendering kind, in a form chosen per diagram: a view some `DiagramLayout::Layout` or `Route` positions is drawn by Graphviz where it states — inline SVG when `dot` is installed, a fenced ` ```dot ` block otherwise — and every other graph-shaped view is a fenced ` ```mermaid ` block; when Graphviz is absent a positioned view is written as Mermaid under a visible notice saying so (`-diagram-form mermaid|dot|plantuml|d2` writes every graph-shaped block in that one form; a table or matrix view is a pipe table whichever form), with an optional caption and `TB`/`LR`/`RL`/`BT` flow direction. An `Image` block (`location` a path relative to the document's file or an http(s)/file URL, optional `caption` and `alt`) renders as a CommonMark image under its caption, a relative `location` resolved beside the document's source file and written relative to the `-o` output's directory; `-doc-form pdf` draws the file — a missing local `location` is a `missing-image` error — and an `http(s)` location is fetched by the engine. Markdown is the default form; `-doc-form html` renders the same document tree as semantic HTML (see [Rendering a document as HTML](#rendering-a-document-as-html)) and `-doc-form pdf` converts the Markdown (see [Rendering a document as PDF](#rendering-a-document-as-pdf)). Combined with `-instantiate`, the document's queries run over the objects created (see [Rendering a document over objects](#rendering-a-document-over-objects)). `-json` does not apply. See the [document generation manual](../manual/README.md) |
| `-doc-form <form>` | | Form `-render-document` writes: `markdown` (default), `asciidoc`, rendered from the document tree as AsciiDoc (see [AsciiDoc](../manual/outputs.md#asciidoc) in the document generation manual), `html`, rendered from the document tree itself (see [Rendering a document as HTML](#rendering-a-document-as-html)), or `pdf`, which drives an external converter |
| `-diagram-form <form>` | | Form the graph-shaped diagram blocks of `-render-document` and `-render-documents` are written in: `mermaid`, `dot`, Graphviz DOT for a toolchain that lays diagrams out with Graphviz, produced without Graphviz installed, `plantuml`, PlantUML in the Pilot visualizer's B&W style, produced without a PlantUML jar, or `d2`, a [D2](https://d2lang.com) diagram in the same look, produced without `d2`. D2 writes `tree`, `interconnection`, `state`, `action`, `sequence`, `requirement`, `definition` and `package` renderings; case and mixed views are refused with a typed error. Unset, the form is chosen per diagram: `dot` for a view some `DiagramLayout::Layout` or `Route` positions, drawn by Graphviz where it states (inline SVG in Markdown and HTML when `dot`, or `OPENSYSML_DOT`, is installed; Mermaid under a visible notice naming the missing tool when it is not), `mermaid` for every other graph-shaped view. Stated, it applies to every diagram of the document in every `-doc-form`; a table or matrix view remains a table whichever form, and a `sequence` diagram, which has no DOT form, is refused under `dot` |
| `-list <what>` | | List what the loaded model declares by the qualified names `-render-document` and `-render` read, to stdout: `documents`, its document definitions; `views`, its views with the rendering kind each states, a view whose kind this build does not produce marked unsupported with the reason; `diagrams`, the graph-shaped views (`tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `sequence`, `requirement`, `definition` and `package`); `pseudo-views`, the pseudo-views a document declaring no view is rendered through, which needs no model; or `all`, the documents followed by the views. Cannot be combined with another mode, `-import`, `-o` or a check flag (see [Listing documents and views](#listing-documents-and-views)) |
| `-list-kind <kinds>` | | Comma-separated view kinds `-list views`, `diagrams` or `all` keeps, as `state,action`; an unknown kind is refused with the kinds there are, and `-list documents` or `pseudo-views` with the flag is refused |
| `-list-form <form>` | | Form `-list` writes: `text` (the default), one aligned line per item; `tsv`, a header record `category`, `kind`, `supported`, `file`, `line`, `name`, `reason` then a record per item; or `json`, an array of objects with those fields, each omitted when empty |
| `-reference-releases` | | Name the SysML v2 / KerML release this build carries (its tag, commit and metamodel version) and whether another may be fetched, and exit. Reads no model; see [The language reference](#the-language-reference) |
| `-reference-lookup <name>` | | Look up one name in a release and exit: a metaclass with its own and inherited properties, an enumeration, a property as `Class::property`, or a standard library declaration by qualified name with its file, line and declaration text. Reads no model |
| `-reference-search <text>` | | Find a release's metamodel and standard library names by a part of them, or by a part of the qualified name when the text holds `::`, and exit. Reads no model |
| `-reference-release <tag>` | | Release `-reference-lookup` or `-reference-search` answers about, by its tag (`2025-12`); default the bundled one. Another is fetched only with `OPENSYSML_REFERENCE_REMOTE=1` |
| `-reference-limit <n>` | | Most hits `-reference-search` writes: default 50, at most 500 |
| `-reference-form text\|json` | | Form a reference answer is written in: `text` (the default), lines; `json`, one document with the fields the `sysml-mcp` tool of the same name answers |
| `-render-documents <dir>` | | Render every document definition the model declares as a linked set into the directory, one file per document, so cross-document references resolve on disk; a document that cannot be rendered gets a page stating why and the run exits 3. `-doc-form html` writes the set as HTML pages linking shared stylesheet files written beside them |
| `-doc-title-page` | | Put the document title on a page of its own (`-doc-form html` or `pdf`) |
| `-doc-toc` | | Write a table of contents ahead of the content (`-doc-form html` or `pdf`) |
| `-doc-number-sections` | | Number the section headings hierarchically (`-doc-form html` or `pdf`) |
| `-doc-number-figures` | | Caption the figures and tables with their number in document order — `Figure 1. <caption>` for a drawn diagram or an `Image` block, `Table 1. <caption>` for a query table or a table-kind diagram — in every `-doc-form`; a block without a caption is captioned by its number alone, and formulas are not numbered. Off, captions are written as stated |
| `-html-theme <name>` | | Style the HTML page or PDF with a bundled theme layered over the default stylesheet: `default`, `acm`, `ieee`, `modern`, `nasa`, `print` or `report` (default: the default stylesheet alone) |
| `-html-css <file\|url>` | | Style the HTML or PDF with this stylesheet: a file is inlined in a single page and written beside a set's pages, a URL is linked. Repeatable, applied in order after the default sheet (`-doc-form html` or `pdf`) |
| `-html-no-default-css` | | Leave the default stylesheet out, so only `-html-css` sheets style the HTML or PDF |
| `-html-default-css` | | Write the default document stylesheet and exit, as a starting point for your own; with `-html-theme`, the theme's whole sheet |
| `-html-fragment` | | Write the document element alone, without the page shell or a stylesheet, to embed in a page of your own |
| `-html-mermaid <cdn\|url>` | | Have the HTML page load Mermaid to draw its diagrams: `cdn` loads a pinned release from jsDelivr, a URL loads the script it names (default: diagrams stay Mermaid source) |
| `-html-math <cdn\|url>` | | Have the HTML page load MathJax to typeset its formulas: `cdn` loads a pinned release from jsDelivr, a URL loads the script it names (default: formulas stay LaTeX source) |
| `-pdf-engine <engine>` | | Converter `-doc-form pdf` drives: `weasyprint` (default), `pandoc` or `prince` |
| `-output <file>` | `-o` | Write the conversion, the rendering, the rendered document or a `-validate` report in a `-format` other than text to a file instead of stdout, or name what `-bundle` and `-unbundle` write; with `-convert ttl` a branch URL (the same two forms) replaces the branch's model graph with the converted Turtle — see [Reading and pushing a repository branch](#reading-and-pushing-a-repository-branch) |
| `-version` | `-v` | Show version information |
| `-help[=<topic>]` | `-h` | Show the short help: the common flags and the help topics. `-help=<topic>` shows the options and notes of one topic (`general`, `check`, `run`, `engines`, `convert`, `compile`, `render`, `documents`, `sync`, `reference`), `-help=all` every one. A name that is no topic, an empty one (`-help=`) included, is refused (exit status 2) |
| `-man` | | Write this command's manual page, in roff, to stdout (see [Installing](../guide/01-install.md)) |

Check flags may be combined. `-instantiate` runs first whatever order the flags are
written in, so the verdicts are about that object:

| Flag | Checks |
|------|--------|
| `-validate` | Only that the model analyses cleanly and that the objects `-instantiate` asked for could be built; it says nothing about the model's constraints |
| `-validate=<object>` | Every assertion about an object and the objects it holds, as `%validate` does: each `assert constraint` the carrier's type declares or inherits, each requirement usage it carries and each `satisfy` assertion whose subject is in the tree, one verdict per assertion per object, root first and then each held object as the walk reaches it (`Fleet::car.wheels[2]`; an object a subsetting usage declares is named by that usage, `Fleet::assembly.small`, not by its position in the collection it subsets), then one verdict about the object as a whole — valid only when every assertion holds and every held object was reached, so an assertion that could not be evaluated or a walk cut short by an object graph without end leaves it undecided rather than valid, as does an object no assertion is about (`states no assertion to validate`, exit status 2). The object is named as `%validate` names it: the usage's name, a feature path to a part it holds (`Fleet::car.engine`), or the id the report prints (`#2`). A usage no object is held under is the object an earlier check already reached by reference, or else is instantiated first, as `-satisfy` finds the subjects of its assertions, so the order of the targets changes no verdict and `-validate=Fleet::car` needs no `-instantiate` before it; a path into such a usage (`Fleet::car.engine`) instantiates the usage the path starts from and validates the part in it, and a `::` name that resolves to a usage a definition declares (`Fleet::Car::engine`) gets an object of that declaration, as `-instantiate` gives it one. A definition names no one object and is still refused until `-instantiate` creates one (`no instance of "Fleet::Car" (use %instantiate first)`). A constraint declared without `assert` is not swept; name it with `-constraint`. Repeatable; `-validate=false` asks for nothing and withdraws a bare `-validate` written before it, as `-satisfy=false` does |
| `-validate-all` | [Every assertion about every usage a package declares](#validating-every-usage), as `%validate-all` does: each part, item, occurrence, port, connection, interface or allocation usage a package declares is validated as `-validate=<object>` validates one, the usages nested in it reached as the objects it holds. A usage nothing is asserted about is passed over; a failed assertion exits 1, an undecided one 2. Bare `-validate` evaluates no assertion and keeps its exit status |
| `-validate-all=<name>` | Only the named usage, or every usage a named package declares (`-validate-all=false` asks for none) |
| `-constraint "<name>[(<args>)] [object]"` | One constraint, as `%constraint` does. Arguments in parentheses bind the constraint's `in` parameters, positionally in declaration order or by name (`-constraint "Pkg::Between(3, high = 4)"`), evaluated as `-calc`'s are; an object `-instantiate` created after them is the subject the verdict is about (`-constraint "Pkg::Fits(3.0) Pkg::part"`); without one, a constraint carried by exactly one object is checked on it, and one carried by none against its type's declared defaults, `this` denoting an exemplar of the type made for the check and discarded with it. An unknown name, more positional arguments than parameters, a parameter left without an argument or default, or a value not of the parameter's type leaves the check undecided (exit status 2) |
| `-self-check` | Applies the 50 constraints in the OpenSysML `SysMLValidation` library to each reflectively classified element in the workspace. A false result or evaluation error fails; a reflective feature not derived is counted as unevaluated, not as a failure. Runs only after the model analyses cleanly |
| `-self-check-package <QualifiedName>` | Applies the `constraint def`s of the named package — nested packages included — together with the `SysMLValidation` ones in the same element walk; implies `-self-check`. Repeatable. See [Writing self-check rules](#writing-self-check-rules) |
| `-requirement "<name>[(<args>)] [object]"` | One requirement, as `%requirement` does, with [the verdict of every verification case](#verification-case-verdicts) verifying it beside its own. Arguments and a subject are written as for `-constraint` (`-requirement "Pkg::Under(limit = 5) Pkg::part"`) |
| `-satisfy` | Every satisfaction assertion the model states, with [the verdict of every verification case](#verification-case-verdicts) verifying the requirement beside each |
| `-satisfy=<name>` | Only the assertions the named element states (`-satisfy=false` asks for none) |
| `-eval-all` | [Every attribute value the model states](#evaluating-every-value), evaluated under each structure definition and each namespace-level usage that holds it, as `%eval-all` does. A value whose inputs nothing binds is reported `<undetermined>` and leaves the run at 0; a value that cannot be evaluated is `?` undecided and exits 2 |
| `-eval-all=<name>` | Only the values under the named definition or usage, or under every one a named package declares (`-eval-all=false` asks for none) |
| `-instantiate <name>` | Creates an object first, so the verdicts are about it; with `-run-query` or `-render-document`, so the query reads it ([Objects the session holds](../manual/query-cookbook.md#objects-the-session-holds)). Under `-schedule explore`, `-engine check`, `smt` or `all` each run creates an object of the declaration of its own before its behaviors start, one per `-instantiate` as the session holds one per `-instantiate`, which a `-state` or `-action` named alone attaches to and a path such as `Mission::mission.vehicle` walks into ([Objects an exploration runs on](#objects-an-exploration-runs-on)) |
| `-calc "<name>(<args>)"` | Invokes a calculation and reports what it computed |
| `-analysis "<name>[(<args>)] [object]"` | Runs an analysis or [verification](#verification-case-verdicts) case — a [trade study](#trade-studies) included — and reports its `out` and `return` values with their units, then the verdict of its `objective` — `satisfied`, `not satisfied` with the violated condition, or `undecided` with the reason — as `%analysis` does. An objective typed by a requirement def binds the def's subject as a requirement usage does (`subject = ship;`, `subject s = ship;` or `subject :>> s = ship;`); one binding none checks the case's result, the library's default for it, and is `undecided` naming the type when that result is not of the subject's type. Arguments bind the case's `in` parameters, positionally (`Pkg::Case(3.0)`) or by name (`Pkg::Case(limit = 3.0)`); the object, one `-instantiate` created and named as `-state` names its performer, is the case's `subject`; for a case a part definition owns it is instead the object the case is a feature of (`-analysis "P::Definition::costTest P::product"`), binding a subject the case declares and leaves unbound as well, and without one the case runs on the single object of the definition the run holds. A usage that binds its subject (`subject s = ship;`) needs no object; a definition, or a usage that binds none, is refused by name without one. A verification case runs the same way and reports beside those verdicts the `VerdictKind` its body produced. Repeatable |
| `-tool-dry-run "<case|action>[(<args>)] [object]"` | Shows what the external tool the case's or action's `ToolExecution` names would be given — manifest, executable, argv, environment, working directory, standard input, input file and reply mapping — with the model's current values and the invocation's arguments bound, without starting the process, then discards everything the run did — the session is as the preview found it — as `%tool` does. A run reaching no `ToolExecution`-annotated action reports that; a manifest fault, an unregistered tool or an input the call does not send reports the typed error the real run would fail with; refused under an exploring schedule, which runs many linearizations while a preview shows one run's first call. Repeatable. See [External tools](external-engines.md) |
| `-record-run "<name>[(<args>)] [object]"` | Runs an analysis case as `-analysis` does and records the run into the model as `AnalysisRecords` elements: a record definition named for the case in a `Records` package beside the case's, and one part under it per run carrying the inputs bound and the outputs produced, annotated `@AnalysisRecords::RecordedRun` with when the run was made, the tool and command, and its kind. With `-sweep` the case sweeps as `-sweep` makes it and one record per row is written (`kind = "sweep"`); with `-runs <n>` and `-seed` a `Simulation::MonteCarlo` case is sampled as `-runs` makes it and each run recorded (`kind = "runs"`). Composes with `-convert sysml -o`, which writes the session text the records joined, and with `-render-document`, whose queries then see the records; a run that fails records nothing and leaves the model untouched. Repeatable. See [Recording analysis runs](#recording-analysis-runs) |
| `-record-into <package>` | Records the `-record-run` runs into the package named instead of a `Records` package beside the case's; refused without `-record-run` |
| `-import <file>` | Sets the feature values a CSV, TSV, JSON or JSON Lines file assigns: an `element` column names each element and every other column one of its features, with a unit as `mass [kg]`. Composes with `-convert sysml -o`, which writes the imported model; the source file is not changed. An empty cell leaves a value as it was; a row, value or unit the model refuses imports nothing. Repeatable. See [Importing data](#importing-data) |
| `-import-as values` | What `-import` makes of each row; `values`, the default, is the only shape so far |
| `-import-map <file>` | A JSON mapping file naming the column or JSON Pointer path each element and feature comes from, with units and value types; it applies to the `-import` before it |
| `-import-format <format>` | Reads the `-import` before it as `csv`, `tsv`, `json` or `jsonl` rather than as its extension says |
| `-import-dry-run` | Reports the values `-import` would set and changes and writes nothing |
| `-run-query "<name> [<p>=<expr>...]"` | Executes a document query and reports its rows, as `%run-query` does — including any computed `Column` using `expression`, `cell`, or `path` and relationship-derived `RelatedColumn(...)` projections evaluated per row — a `Column` expression may be a feature chain (`stat.runs`, `'Monte Carlo'.runs`) reading a feature of a member nested in the row element, as may a `properties`/`property` string. Each binding is written as `<parameter>=<expression>`; a name binds the object `-instantiate` created under it while the run holds one (`#2` and `car.wheels[2]` bind an object by id and by path), and the element otherwise. A query over `Verdicts` reports each row as `<assertion> on <path>: <verdict>` ([Which constraints and requirements hold](../manual/query-cookbook.md#which-constraints-and-requirements-hold)). The queries run after `-state`, `-action` and `-advance` have run, so `States`, `InState` and `Events` read where the run left the objects and, with `-trace`, what it recorded — a state row as `<object>.<machine> in <statePath>`, an event row as `t=<instant> <object>.<machine>: <text>` ([Where the objects stand and what they did](../manual/query-cookbook.md#where-the-objects-stand-and-what-they-did)). With `-json` the check's `values` carry the row and column counts and its `table` the rows as data: `columns` in order, and per row its `element` and `cells` — per column, the values the cell holds as the prompt spells them (none for an empty cell, several for a collection; an element the conversion wrote is spelled by the address the conversion stated for it, as its `qualifiedName` reads — a reserved-word name bare, `…::function`, not the notation's `'function'`; a name no basic name spells quoted, `…::'two words'`: its qualified name, through an effective name too — a `return` parameter's `result`, a requirement under a nameless objective's `obj` — or, where the conversion addresses it by position, such as a metadata body's restated feature under its anonymous usage or a part under an unnamed part, its `elementId`) |
| `-run-inline-query '<expression>'` | Executes a query expression written in place of a named query — the result expression of a `calc def` specializing `DocumentQueries::Query`, `Project(WhereType(Descendants(Named("Vehicles")), "PartUsage"), ("name", "mass"))` — and reports its rows exactly as `-run-query` does, through the same compiler and executor, in the loaded model's context: the `DocumentQueries` library imported, the model's own names reachable (`Descendants(Vehicles::car)` as well as `Named("Vehicles::car")`), and the objects `-instantiate` created behind `Objects`, `Verdicts`, `States` and `Events`. The two flags interleave in the order written and may repeat. The check is reported as `Inline query`, and with `-json` its `subject` is the expression. Text that does not parse or plan is reported at its line and column in the expression (`inline query 1:30: expected ')'`, with the expression and a caret under the position), apart from the model's diagnostics; a path or model fault keeps its QVTS outcome record, as a named query's does ([QVTS guide](../guide/qvts.md#write-the-query-inline)) |
| `-as-view <file\|->` | With `-run-query`, `-run-inline-query` or `-query`: writes each answer as a `QVTSView::QueryResult` view — the selected elements exposed, and the query, source, outcome and provenance as its attributes — into the file beside the usual report, or with `-` prints it in place of the rows. Several queries write one view each, a name already written numbered from 2 (`AnswerResult::answer`, `Answer2Result::answer2`). A query that fails with a path or model error writes the view of that outcome and still exits 2 ([Write the answer as a view](../guide/qvts.md#write-the-answer-as-a-view)). |
| `-action "<name> [object]"` | Runs an action to completion and reports its outputs, on the object named as `-state` names its performer when one is; under `-schedule explore` each run performs it on an object of its own ([Objects an exploration runs on](#objects-an-exploration-runs-on)) |
| `-state "<name> [object]"` | Runs a state machine and reports where it settled. The object is one `-instantiate` created, named as `%state` names it: a usage's name, a feature path to a part it holds (`Fleet::driver.r`), or the id the report prints (`#2`). Naming the machine the object exhibits attaches to its running machine rather than performing it again (a definition exhibited as several usages is refused with the usages to name instead); naming a usage whose definition alone was instantiated says which usage to `-instantiate`. Under `-schedule explore` the object is one each run creates of its own: a definition or usage to instantiate, a path from one into a part it holds (`Mission::mission.vehicle`, `Fleet::fleet.rovers[2]`) or, named alone, the run's one `-instantiate` object exhibiting the machine ([Objects an exploration runs on](#objects-an-exploration-runs-on)) |
| `-check-trace <file>` | With exactly one `-state`, compare an external JSON Lines trace against a single untimed state machine. Use `-json` (equivalently, `-format json`) for a machine-readable verdict. See [Checking an external trace](#checking-an-external-trace) |
| `-advance <time>` | Simulated time (seconds, `SI::s`) the invocation's `-action` and `-state` behaviors run for, on the one clock they share: every state event, action `accept after`/`accept at` and do behavior due within it runs, in due order — a state's do behavior parked at an `accept after` of its own action body among them — and two behaviors due at the same instant run in the order `-schedule` picks (the one started last first by default), reported as a choice point. A state machine takes only its initial transition without it, under every `-schedule` and `-engine` — `explore` and `-engine check` search that point, and their standing says `after the initial transition only` when a do behavior, an event, a timer or a change condition is left pending; an action runs to completion on its own without it and, with it, only as far as that much time takes it, so one still waiting on the clock is reported as undecided with the instant it waits for. Refused without an `-action` or `-state` to run |
| `-sweep <param>=<from>..<to>[:<step>]` | Runs the `-analysis` case or `-calc` once per value of the range, rather than once, and reports the runs as a table. `<from>`, `<to>` and `<step>` are written as an argument is, units included (`0.0 [SI::m]..10.0 [SI::m]:2.0 [SI::m]`); the parameter is one the case or calc declares and the arguments do not bind, and the values are produced in its declared type (`1..4:1` over a `Real` binds `1.0`, `2.0`, …). Repeatable: several ranges run their cartesian product, the first flag given varying slowest. See [Sweeping a parameter](#sweeping-a-parameter) |
| `-samples <n>` | Draws `n` values for each `-sweep` range instead of running every value of it, uniformly over the range from the seed `-seed` names — Integers inclusively for a parameter taking Integers, reals in `[<from>, <to>)` for one taking reals |
| `-seed <s>` | The seed the model's own draws come from in every run the invocation makes, whatever `-schedule` — the branch a `@Probability`-weighted decision takes, the value a `RandomFunctions` call returns — and the seed `-samples` and `-runs` draw from, required with those two: the same seed draws the same run or table on every platform. Without it a run that must draw is refused naming the call and the flag, and a weighted decision takes its most probable branch. See [Running an action many times](#running-an-action-many-times) |
| `-runs <n>` | Runs the one `-action` to completion `n` times, each on a fresh context with a model seed of its own derived from `-seed` and the run number, and tables what each run's `-observe` features came to with a distribution of each; or runs the one `-analysis` that specializes `Simulation::MonteCarlo` `n` times the same way, tabling what each run observed and concluding the case once over the sample; needs exactly one `-action` or `-analysis` and `-seed` — unless `-draws` is `min`, `max` or `average`, under which the runs draw nothing at random and the seed may be left out — and is refused with `-sweep`, `-samples`, `-advance`, `-state` or the checker's flags. See [Running an action many times](#running-an-action-many-times) |
| `-draws <policy>` | How every run the invocation makes resolves the draws of `RandomFunctions` — `uniform`, `uniformInteger`, `triangular`, `normal`: `random` (the default) draws each call from `-seed`; `min`, `max` and `average` take each call's least, greatest or mean value instead and need no seed (`min` and `max` read a bounded call's interval closed at both ends, so `uniform(lo, hi)` is `lo` or `hi`); `normal` with a positive deviation has no least or greatest value, so a run that calls it under `min` or `max` stops with an error (`normal(m, 0)` is `m` under every policy, `random` included, and needs no seed). Weighted decisions are not durations: they draw from `-seed` under every policy, and unseeded take their most probable branch. Every witness records the policy as `draws by <policy>`, and `-schedule replay:<file>` follows it. See [Running an action many times](#running-an-action-many-times) |
| `-clock-step <seconds>` | The step the clock of every run the invocation makes ticks by, as a simulation tool's fixed-step clock does: a wait (`accept after`, `accept at`, a state's timer, a case's timed step) comes due at the first multiple of the step not before the instant it ends, so under `-clock-step 1` a wait of `2.3 [s]` set at `t=0` comes due at `t=3.0`; `0` (the default) is a continuous clock, on which a wait comes due exactly when it ends. A step that is no finite, non-negative number is refused before anything runs. Every witness of a stepped run records it as `clock steps by <seconds>`, and `-schedule replay:<file>` follows it. With `-compare-results`, replaces every configuration's recorded `stepSize`. See [Running an action many times](#running-an-action-many-times) |
| `-observe <feature>` | A feature of the `-runs` action to table, or `clock` for the simulation time each run completed at (the clock's name, never a feature's); repeatable; default every feature the action holds and the clock. A name the action does not hold, or one named twice, is refused; the flag without `-runs` or `-compare-results` is refused. With `-compare-results`, a stored observable to compare, read from the target's feature of the same name (`target.<observable>`), or `-observe <observable>=<feature>` to read it from another feature of the run (`Time_Acq_Total=clock`); default every stored observable |
| `-compare-results <file>` | Reads the JSON sidecar `-migration-results` wrote and, for each run configuration it indexes — every one, or those `-action` names — runs the migrated configuration with its recorded `numberOfRuns` and `durationSimulationMode` (or the `-runs` and `-draws` given), seeded from `-seed`, and tables the tool's and OpenSysML's min, mean, p50, p90 and max of each observable with their relative difference. A check of its own: refused with `-convert`, `-migrate`, `-render*`, a query flag, `-eval`, `-compile` or `-sync`. See [Comparing a migrated configuration with the tool's results](#comparing-a-migrated-configuration-with-the-tools-results) |
| `-schedule <policy>` | The scheduling policy every run this invocation starts — `-action`, `-state`, `-analysis`; a calc's body performs nothing, so `-calc` has no choice to make — resolves its [choice points](../guide/06-behavior.md) under: `reverse` (the default: reverse token order, first holding guard, first enabled transition), `declared` (spawn and declaration order), `seed:<n>` (a pseudo-random order the non-negative integer `n` fixes, the same on every platform) `explore[:runs=N,depth=D]` (every linearization within the budget, tabled by distinct outcome — see [Exploring every linearization](#exploring-every-linearization)) or `replay:<file>` (the `input <feature> = <value>` lines of a witness, which pin those features before the run starts, then its choice lines, one per line up to the first blank line, followed move for move and then `reverse`'s picks one token a step — a header of `no choice points`, as the checker writes for a run that met none, follows the one run there is; a move the run cannot make — a pick not offered, a step already passed, a line left over at the end — is `replay refused: move <n> (<the choice>): <what the run faced>`, an input line naming a feature the action does not have is refused naming it, and the check is *not covered*; see [Running one witness again](../guide/06-behavior.md#running-one-witness-again)). Every choice point the run reaches is reported and the `took …` in each is what the policy took; another policy's run may reach other choice points, so their count is not fixed across policies. A spelling naming no policy — an unknown name, `seed` or `seed:` without a number, `seed:-1`, `seed:abc`, `explore:` with nothing after the colon, `explore:runs=0`, `explore:depth=-1`, an option named twice, `replay` or `replay:` without a file, a replay file that cannot be read, is empty or has a line spelling no choice — is refused before anything runs |
| `-check-property <name>` | With `-engine check` or `-engine all`: a constraint or requirement the checker evaluates at every stable state of the invocation's behaviors, the completed one included, against the values the action's performance and its performing object hold there, reporting a schedule at which it is false; repeatable. A constraint an action asserts of itself (`assert constraint`) is evaluated the same way with no flag. See [Checking every schedule of an action or a state machine](#checking-every-schedule-of-an-action-or-a-state-machine) |
| `-check-diverge <feature>` | With `-engine check`, `-engine smt` or `-engine all`: a feature whose final value is compared across schedules, so the question put to the engine is whether it is *sensitive* to the schedule — `x` for the action's attribute, `step.out` for an output of a node it performs, `this.level` for the performing object's, `finalState` for a machine's resting state, `<behavior>.<feature>` and `<behavior> finalState` for one of several behaviors checked together; repeatable; a name nothing holds is refused. Under `check` a feature a schedule leaves unset ends as `<unset>`, and absent the flag every attribute of the behaviors and of the performing object and a machine's `finalState` are compared (an action run without an object has its own attributes only); under `smt` the feature is an action's alone, decided by a two-copy query, and the performing object's features are *not covered* until they are encoded |
| `-check-input <feature>` | With `-engine smt` or `-engine all`: a feature of the action the solver leaves free in its declared type's domain although the model binds it — a default, a value the performing object holds — as `-check-input inletTemp`; repeatable. A name that is not a feature the action reads is refused naming it. Without the flag every input the model leaves unbound is free and every bound one is pinned at its value. See [Deciding a property over the inputs](#deciding-a-property-over-the-inputs) |
| `-check-assume <name>` | With `-engine smt` or `-engine all`: a constraint or requirement asserted over the initial state of the action, as `-check-assume Plant::EnvelopeLimits`; repeatable. One the translator cannot encode is refused naming the construct; a set no initial state satisfies is reported *not covered*, never *proved* |
| `-check-witness <dir>` | With `-engine check`, `-engine smt` or `-engine all`: write a witness file into this directory for each violation and each divergent value — the inputs the solver chose (`input <feature> = <value>`, one per line), the schedule's choice lines, a blank line, then the run's trace, and for a deadlock or a failure a blank line and `fails: <the error>` last — which `-schedule replay:<file>` and `%replay` follow. The directory is created if absent |
| `-check-depth <n>` | With `-engine check`, `-engine smt` or `-engine all`: the most moves one schedule may make before the search backtracks (default 10 000), or the moves the `smt` engine unrolls the action to (default 40), named as the `depth` bound when it is hit; a positive integer |
| `-check-unroll <n>` | With `-engine smt` or `-engine all`: the most iterations of one loop the `smt` engine unrolls before it stops (default 4), named as the `unroll` bound when it is hit; a positive integer |
| `-check-states <n>` | With `-engine check` or `-engine all`: the most distinct states the search may visit (default 1 000 000), named as the `states` bound when it is hit; a positive integer. It is the shared `runs` budget in the checker's unit, so under `-engine all` the one figure is also an exploration's linearizations |
| `-check-timeout <duration>` | With `-engine check`, `-engine smt` or `-engine all`: the wall clock the check's plan may run for, as `30s` or `2m`, and the time each of the `smt` engine's solver queries may take, in place of `OPENSYSML_SMT_TIMEOUT`; a search the clock stops is reported `incomplete: time` with the states and depth it reached, not as a verdict, and exits 2. Unbounded by default, the solver's queries at `OPENSYSML_SMT_TIMEOUT` |
| `-engines` | Lists the analysis engines this build knows — name, kind, protocol, authority, the question kinds each answers and its status — and exits, without a model and without starting a process: the external engines of `OPENSYSML_ENGINES` and the tools of `OPENSYSML_TOOLS` are listed from their manifests alone, each followed by a line naming its file and command. See [Analysis engines](#analysis-engines) |
| `-metaclass-graph` | Writes the SysML metaclass hierarchy of the pinned pilot metamodel as Turtle to stdout, or to `--output`, and exits without reading a model: one `rdfs:Class` per metaclass in the `sysml:` namespace, `rdfs:subClassOf` per declared general metaclass and `sysx:abstract true` on the abstract ones, the file committed as `internal/translate/rdf/ontology/sysml-metaclasses.ttl`. A store holding one `rdf:type` per element finds the specializations of a metaclass through `rdf:type/rdfs:subClassOf*` once it is loaded. See [Metaclass hierarchy graph](rdf-mapping.md#metaclass-hierarchy-graph) |
| `-metamodel-table` | Writes the pinned pilot metamodel's table as JSON to stdout, or to `--output`, and exits without reading a model: `metamodel` (the ecore namespace date), `pilotTag`, `pilotCommit`, then `classes` (name, `abstract`, `parents`, `qualifiedName`), `properties` (name, `definingClass`, `kind` object or datatype, `range` as a metaclass or enumeration name or a datatype IRI, `lower`, `upper` as ecore states it, -1 unbounded and -2 unspecified, `ordered`, `nonunique`, `derived`, `default`, `redefines`, `subsets`, `opposite`) and `enumerations` (name, `literals`, `qualifiedName`). A `qualifiedName` is the name the reflective library the binary bundles declares the class or enumeration under (`SysML::Systems::PartUsage`, `KerML::Root::Comment`; `SysML::PartUsage` is that declaration seen through a public import, not a second one), read from the bundled library at each run, whatever `OPENSYSML_LIBRARY_PATH` names; the bare `name` stays the key `parents`, `definingClass`, an object or enumeration `range`, `redefines`, `subsets` and `opposite` refer to, unique across classes and enumerations. A class or enumeration the library declares never or more than once fails the run and writes no table. Otherwise it is the same table (`internal/translate/rdf/ontology/table.go`, generated from the pilot's `SysML.ecore`) the API-JSON and RDF writers follow, for generators that live outside this module. See [Metaclass hierarchy graph](rdf-mapping.md#metaclass-hierarchy-graph) |
| `-probe` | With `-engines`, also start each external engine once, check its `describe` against its manifest entry field by field and report the outcome as its status (`ready (…; describe agrees)`, or the first field that disagrees). See [External engines](external-engines.md) |
| `-engine <name>\|auto\|all` | The analysis engine every check of the invocation is put to. `auto` (the default) picks the engine of highest authority covering the question and advances past one that refuses or answers *not covered*, reaching an external engine only after every built-in one has; a name (`run`, `explore`, `check`, `smt`, `sweep`, `solve`, or an external engine's) puts the question to that engine alone, and its refusal is the answer; `all` puts it to every engine covering it, one after another in name order, and composes their answers. A name no engine is registered under is refused before anything runs. `-engine explore` explores as `-schedule explore` does; `-engine check` searches every schedule of each `-action` for a violation, a deadlock, a failure or a divergence ([Checking every schedule of an action](#checking-every-schedule-of-an-action-or-a-state-machine)); `-engine smt` decides a `-check-property` over every schedule and every value of the free inputs with an SMT solver, z3, as it is not covered under cvc5 ([Deciding a property over the inputs](#deciding-a-property-over-the-inputs)). See [Analysis engines](#analysis-engines) |
| `-jobs <n>` | Runs of one check that may go concurrently — the linearizations of an exploration, the rows of a `-sweep`/`-samples`, the engines `-engine all` consults — each on a worker of its own over the shared model, and how many files of one load are parsed and validated at once (`-validate`, `-satisfy`, `-check` and every mode that loads files). `n` is a positive integer; the default is `OPENSYSML_JOBS`, else one per CPU, fewer where the memory available leaves less than 512 MiB per worker (Linux: `MemAvailable` and the cgroup's `memory.max`; one at least). The result of a check is the same at any count: the outcome table, the witness, the run count and the cut a violation makes are those of the runs taken one at a time in plan order. See [Running in parallel](#running-in-parallel) |
| `-json` | Reports the checks as one JSON document rather than as lines. Each check carries its `plan` and `results[]` beside the fields it always carried ([Analysis engines](#analysis-engines)) |
| `-format text\|json\|sarif\|junit` | How the checks are reported. `text` is the lines; `json` is `-json`; `sarif` and `junit` carry `-validate`'s diagnostics to a CI service — SARIF 2.1.0 ([Validating in CI](../guide/03-command-line.md#validating-in-ci)) with one run, the tool's name and version, one rule per diagnostic code (`diagnostic` for one that has none), the severity as the level, each finding's file relative to the working directory with its line and column (`columnKind` is `utf16CodeUnits`, as SARIF readers count; the JSON report counts bytes), and the fixes analysis offers; JUnit XML with one testsuite per file, one failing testcase per finding typed by its severity, one passing testcase for a file with none, and an error testcase in the `sysml` suite for whatever stopped the run — a file with no finding in a run stopped by something no finding explains is skipped rather than passed. A document goes to stdout, or to the file `-o` names; what stopped the run is printed as in the line form, since neither document has a place for it |
| `-baseline <file>` | The findings already known: a JSON report `-validate -json -o <file>` wrote. A finding with the same code, file (relative to the working directory) and message as one in it is suppressed — left out of the report and of the exit status — whatever line it has moved to; the summary says how many were (`N known finding(s) suppressed by <file>`, the `suppressed` field of a JSON or SARIF document). A finding the baseline does not know is reported and judged as without it. A known error that stopped analysis is still one: the tiers after it did not run, so the run is undecided (exit status 2, `did not analyse cleanly: an error the baseline knows stopped analysis`) rather than clean; what a baseline can accept is a finding analysis ran through — a warning, or an error of the last tier. A file that is not such a report — other JSON, or an object with no `diagnostics` — is refused (exit status 2, `not a JSON report`) |
| `-warnings-as-errors` | A warning ends the run as an error does (exit status 2). A warning a check reports, as a bounded materialization does, counts as one of the model does. Only the exit status changes: the report keeps each finding's own severity, so a SARIF `level` stays `warning` |

Other modes, each described in full by `sysml -help=all` and the manual page:

| Flag | Does |
|------|------|
| `-query <oslc-query>` | Evaluates [OSLC Query text](oslc-query.md) against the model instead of running the REPL |
| `-compile <name>` | Compiles the named `calc def` to a native executable named by `-o`; `-target c` (default) or `go` picks the backend, and `-source` writes the generated source to `-o` instead of building it. What else compiles is in [Native compilation](../project/native-compilation.md) |
| `-sync-diff <repo>` | Shows the change set between the model and a repository — a graph file (`.ttl`) or a SysML v2 API endpoint URL — keyed by effective element id, and never writes. `-sync-base <file>` names the repository graph at the last-seen commit so repository changes since then surface as conflicts (at an endpoint, a project of the model the file does not hold is compared with the commit the sync state recorded for it); `-sync-confirm-deletes` confirms repository-side deletes, which the diff otherwise reports but refuses to apply; `-sync-mint-ids` mints a UUID for each unannotated element being created, and `-sync-annotate <file>` writes the model with each minted id declared as an `@ElementId` annotation, a `private` or `protected` member's in its owner's body, where its name resolves; an annotation names its type `$::IdentityMetadata::ElementId` where a declaration or import of the model hides the library package from the place it is written, its owner's body or the end of the file (`-sync-apply` refuses, before any write, to mint an id no annotation can declare). A model of several projects, each under its own `@ProjectRef`, is compared project by project, each with its own branch or its own share of the graph file; an edit to a project that another project's view shows is a conflict when it changes an element without a declared id, selects another variant, or — unless `-sync-confirm-view-exits` confirms it — takes an element out of every view showing it. Against an API endpoint both sides are compared under what the repository stores — `sysml:` properties of elements with a `sysml:` metaclass — so every `sysx:` property, and every node of a `sysx:` class nothing kept references (a `sysx:Note`), is reported as not carried rather than diffed; an element of a `sysx:` class a kept `sysml:` property references (a `choice` or `junction` pseudostate, `sysx:Pseudostate`; an `action a { … }` node, `sysx:ActionExecutionNode`) is refused with the element, its class and the property, since the repository could hold neither it nor a reference to it |
| `-sync-apply <url>` | Applies the change set to the model's project branch at the SysML v2 API endpoint, refusing one the dry run would have flagged, then records the commit in the sync state (`-sync-state <file>`, default `<model>.sync.json` beside the model). A model of several projects is applied to each project's own branch, none unless all can be, and the state records each project's commit in a `projects` list. The token comes from `FLEXO_INTEROP_TOKEN` |
| `-sync-state <file>` | The sync state file a live sync or a `-convert` over a branch URL reads and records the last-seen commit in; the defaults are `<model>.sync.json` on `-sync-apply` and a push, and `<output>.sync.json` on a branch read written to `-o`. A stdout branch read records nothing unless `-sync-state` names a file |
| `-memstats`, `-cpuprofile <file>`, `-memprofile <file>` | Report on stderr what the run cost — wall time, memory allocated, memory taken from the OS — or write a CPU or heap profile for `go tool pprof` |

**Arguments:**
- `[file...]` - SysML files to load (loaded in order)

**Usage pattern:**
```
sysml [options] [file...]
```

Flags may be written before or after the files. `--` ends the flags, so a file whose
name looks like a flag can be given after it: `sysml -trace -- -m.sysml`.

A `<name>` is written as the notation writes it, quotes included where the declaration
needs them: `-instantiate "T::'SA-506'"`, `-requirement "Reqs::'HLR-R001'"` (the shell's
double quotes keep the single quotes). A flag that reads its argument as a name alone also
finds the declaration under the bare spelling, but wherever the text is an expression — `-e`,
the arguments of `-calc` and `-analysis`, a `-sweep` endpoint — `T::SA-506` reads as the
subtraction `T::SA - 506`. When the identifier that was read names nothing but starts a declared
name that does need quotes, the failure offers that name and states the rule; the offer is drawn
from the declarations in scope, never from the rest of the text:

```
$ sysml -e T::SA-506 model.sysml
✓ package T
sysml: evaluation failed: unresolved reference: T::SA — did you mean T::'SA-506'? Names containing '-' must be quoted.
$ sysml -instantiate T::SA model.sysml
✓ package T
sysml: unresolved reference: T::SA — did you mean T::'SA-506'? Names containing '-' must be quoted.
```

### Checking an external trace

```bash
example=examples/charging-interlock-design
sysml -state 'ChargingInterlock::StationController::Interlock ChargingInterlock::rig.controller' \
  -check-trace "$example/observed-normal.jsonl" "$example/station.sysml"
```

The caller records observations from the system under test. This JSON Lines
interchange format is for the CLI; it is not SysML notation or output generated
by the model. Record one JSON object per line. The initial row has only
`observe`. Each later
row supplies one fully qualified model `signal`, optional named `args`, and
`observe` with exactly the same feature names as the initial row. Feature names
refer to scalar attributes of the machine's performing object. Values
are Boolean, string, or signed 64-bit integer JSON literals. Encode the file
as UTF-8. An unpaired surrogate escape in a JSON string is invalid evidence.

```jsonl
{"observe":{"energized":false}}
{"signal":"ChargingInterlock::VehicleConnected","observe":{"energized":false}}
```

The checker searches for a model execution that reproduces the recording in
order, after initialization and after each signal settles. A match shows that
at least one execution explains the supplied inputs and observations; it
says nothing about unobserved features or other executions. This is not `-schedule replay`,
which follows internal scheduler choices from an OpenSysML witness. The two
flags cannot be combined. This mode does not replay timed behavior or call
external tools. A runtime failure in one startup order does not rule out a
match in another order. If no order matches and a branch failed to start or
needed a scheduling choice to read an observable, the search is inconclusive.
Both text and JSON report formats are supported.

The search defaults to a depth of 512 moves per path, 10,000 visits, and a
30-second timeout. Override them with `-check-depth`, `-check-states` and
`-check-timeout`. The trace file may be at most 8 MiB, with each row under 1 MiB.
The `-json` verdict is written to stdout:

| Status | Exit | Meaning of `row` |
|---|---:|---|
| `matched` | 0 | Last observed row, counting from 1 |
| `no_match` | 1 | First impossible observation |
| `inconclusive` | 2 | Last row of the longest matching prefix found before a bound or unsupported behavior stopped a branch; 0 if none |
| `invalid` | 2 | Offending input row where available; otherwise 0 |

The report also gives a move count, a reason when available, and a diagnostic
model path on a match (not a `-schedule replay` file). Treat either status with exit 2 as an inability to establish a result,
not a mismatch.

### Writing self-check rules

`-self-check-package` applies the `constraint def`s of any package the loaded files
declare — a library package included — in the same element walk as the bundled
`SysMLValidation` package. A rule file is an ordinary input named beside the model:

```bash
$ sysml -self-check-package Acme::ModelingRules model.sysml rules.sysml
```

A rule is a `constraint def` whose first `in` parameter is typed by a `SysML::…` or
`KerML::…` metaclass; it applies to every element whose metaclass conforms, and its
body is a Boolean expression over the element's reflective features (`name`,
`qualifiedName`, `documentation`, `ownedMember`, `direction`, `isComposite`, …). A
metaclass feature is read by the name of its most specific redefinition, since a
redefinition hides the name it redefines (KerML §7.4.7, §8.3.3.3): on a
`SysML::PortUsage` that is `portDefinition`, not `type`.

Besides the intrinsic features (`name`, `shortName`, `documentation`, `ownedMember`,
`ownedFeature`, `direction`, the `is…` flags, the `nested*`/`owned*` usage projections), a rule
may read the relationship-valued ones: `ownedRelationship`, `ownedAnnotation`, `ownedMembership`,
`ownedImport`, `ownedFeatureMembership`, `featureMembership`, `inheritedMembership`,
`owningMembership`, `owningRelationship`, `textualRepresentation`; on an annotating element
`annotation`, `annotatedElement` (`documentedElement` on a `doc`), `ownedAnnotatingRelationship`;
and the requirement properties derived through memberships — `text`, `requiredConstraint`,
`assumedConstraint`, `framedConcern`, `actorParameter`, `stakeholderParameter` on a requirement,
`verifiedRequirement` on a verification case and on a `verify` of its objective, which
answers `verifyingCase` too (not on the requirement verified: the metamodel declares no inverse), `satisfiedRequirement` and `satisfyingFeature` on a `satisfy`, `payloadArgument`, `senderArgument` and `receiverArgument` on a send action. Each Membership,
Annotation or Import read this way is a metaobject answering the ends and attributes its
metaclass declares (`memberElement`, `memberName`, `visibility`, `kind`, `annotatedElement`,
`importedNamespace`, …). A feature the metaclass declares but the model cannot derive
(`elementId`, `membership`, a `filter` member's `ElementFilterMembership`) is reported
as unevaluated, never answered empty. Import
`SequenceFunctions::*` for `->isEmpty()` and friends:

```sysml
package Acme {
	package ModelingRules {
		private import SequenceFunctions::*;
		constraint def partDefinitionHasDocumentation {
			in pd : SysML::PartDefinition;
			not pd.documentation->isEmpty()
		}
	}
}
```

Every verdict a rule produces carries the constraint's qualified name —
`Acme::ModelingRules::partDefinitionHasDocumentation fails for M::P`. Reflective
features the model does not derive count as unevaluated, not violations; a rule
whose `in` parameter is not metaclass-typed is skipped with a warning, as is a
named package that yields no applicable constraint, and the run goes on. A name
nothing declares is refused before anything is evaluated (exit 2). The elements
of a rule package are checked by nothing at any depth. The exit codes are
unchanged: 1 on a violation, 2 when a check could not be made, 0 when the only
non-holding outcomes are unevaluated. The bundled
`SysMLValidation.sysml` (bundled under `OpenSysML Libraries/`)
is written the same way and is the reference; `examples/self-check-rules/` is a
worked example.

### Verification case verdicts

A `verification def` or `verification` usage runs the way an analysis case does —
the same subject and `in` bindings, the same body of `action`, `perform` and
nested case steps — and reports in addition the `VerdictKind` its body produced:

```bash
$ sysml -analysis Landing::checkSlow model.sysml
✓ package Landing
✓ Landing::checkSlow
  result = VerdictKind::pass
  objective obj: satisfied
  ✓ Verification Landing::checkSlow verdict: pass
```

The body verdict is beside the objective's, not instead of it. An objective
stating no condition of its own — `objective { verify touchdown; }` with no
`require constraint` — is `satisfied`: `verify` records the requirement the case
verifies and is no condition of the objective, and a requirement check over no
constraints is true (`Requirements::RequirementConstraintCheck`), so the body's
verdict alone decides the case. An objective whose condition cannot be evaluated
stays `undecided`, and the case unresolved.

The verdict is what running the body answers, not a separate judgement of the
model: a body whose result is a `VerificationCases::PassIf(...)` call is `pass`
or `fail` as that library calculation computes it, a body binding `verdict` to a
`VerdictKind` literal reports that literal, a body producing no verdict value is
`inconclusive`, and a body whose run could not be carried out is `error` carrying
the reason. A case a part definition owns is a feature of the definition's objects:
run with none instantiated it is `inconclusive` too, its detail saying it `needs an
object of <Definition>: none is instantiated` as the definition's `satisfy` line does,
since nothing is wrong with the model. Each nested `verification` step is reported on its own line, marked
`(subcase)` and carrying `"subcase": true` in the JSON report: the library
states no roll-up of a subcase's verdict into its parent's.

`-requirement` and `-satisfy` report the same verdicts beside their own. The
requirement verdict stays what the requirement engine decided — a failing
verification body does not turn a satisfied requirement into a violated one:

```bash
$ sysml -requirement Landing::touchdown model.sysml
✓ package Landing
✓ Requirement Landing::touchdown satisfied
✓ Verification Landing::checkSlow verdict: pass
✗ Verification Landing::checkFast verdict: fail
```

With `-json` each check carries them as a `verifications` array of `case`, `kind`
and, for a verdict that decided nothing, `detail`.

### Trade studies

A `TradeStudies::TradeStudy` runs through `-analysis` as any case does: the library's own
expressions apply the case's `evaluationFunction` to each alternative the subject lists, in
subject order, and `selectOne` returns the first whose score is the objective's `best`. Beside
the outputs and the objective's verdict the report lists each evaluation the run made of the
case's own calc as a value — the alternative, what it computed, `[selected]` on the one the case
returned and `[tied]` on any later one that scored the same:

```bash
$ sysml -analysis Trade::lightest trade.sysml
✓ package Trade
✓ Trade::lightest
  selectedAlternative = Trade::b (object #2)
  objective tradeStudyObjective: satisfied
  evaluationFunction(Trade::a (object #1)) = 30.0
  evaluationFunction(Trade::b (object #2)) = 10.0 [selected]
  evaluationFunction(Trade::c (object #3)) = 10.0 [tied]
```

An evaluation that fails for one alternative is listed with its error, the earlier ones keep
their values, nothing is `[selected]`, the objective is `undecided` naming the failure and the
run fails with status 2 — as does an `evaluationFunction` with no body, at the first alternative,
naming the calc that has no return expression. A subject listing no alternative, or redeclared
`[1]` and bound to several, is a `multiplicity violation` before any is evaluated.

With `-json` each check carries them as an `evaluations` array of `function`, `arguments`,
`result` or `error`, and `selected`/`tied` where true. A [swept](#sweeping-a-parameter) trade
study carries the same per row: an `evaluations` column in the table, and an `evaluations` array
in each JSON row, a failed row keeping the evaluations it made. See
[Trade studies](../guide/06-behavior.md#trade-studies) in the guide.

## Examples

```bash
# Interactive REPL
sysml

# Load file and start REPL
sysml model.sysml

# Evaluate and exit
sysml -e "5 + 3"

# Load file, evaluate, and exit
sysml -e "expr" file.sysml

# Multiple evaluations
sysml -e "x" -e "y" file.sysml

# Multiple files
sysml -e "result" file1.sysml file2.sysml
```

## Evaluating every value

`-eval-all` evaluates every attribute value the loaded model states, with no list of
expressions to maintain: it reads each *context* — a structure definition (part, item, port,
connection, interface, allocation, occurrence, and the KerML struct, class and association), and each
part, item or attribute usage a package declares — and under it every attribute that states a value
(`=`, `:=` or `default`), its own or inherited, through the parts the context composes.

```sysml
package Gearing {
    private import ScalarValues::*;
    part def Stage {
        attribute teethIn : Integer;
        attribute teethOut : Integer;
        attribute ratio : Real = teethOut / teethIn;
    }
    part def Reduction :> Stage { :>> teethIn = 10; :>> teethOut = 25; }
    part def Axle {
        part stage : Stage { :>> teethIn = 12; :>> teethOut = 30; }
        attribute overall : Real = stage.ratio * 2;
    }
}
```

```bash
$ sysml -eval-all gearing.sysml
✓ package Gearing
✓ Gearing::Stage
  Gearing::Stage::ratio = <undetermined>: teethOut has no value in the model
✓ Gearing::Reduction
  Gearing::Reduction::teethIn = 10
  Gearing::Reduction::teethOut = 25
  Gearing::Reduction::ratio = 2.5
✓ Gearing::Axle
  Gearing::Axle::stage.teethIn = 12
  Gearing::Axle::stage.teethOut = 30
  Gearing::Axle::stage.ratio = 2.5
  Gearing::Axle::overall = 5.0
```

A formula is evaluated where it is held, with the redefinitions that context states, as
instantiating the context would evaluate it: `Stage::ratio = teethOut / teethIn` has no value on
`Stage`, which binds neither input, and is `2.5` under `Reduction`, which redefines both, and under
the `stage` part of `Axle`, which binds them in place. Each value is named by the expression that
reads it — `::` for a member of a definition, `.` below that and below a usage — and `-e` with that
expression answers the same value. A redefinition written as a chain (`:>> axle.wheel.diameter = 3;`)
gives the feature it reaches a value in the context declaring it, and is read there. An attribute of a
structured type is read through, attribute by attribute (`Holder::v.x`), and so is a part or
attribute bound to objects, across all of them (`part w : Wheel = spare;` reads `Car::w.d`). A part holding several objects reads as the sequence of their
values; when they do not all hold the same features, each feature is read once, across the objects
that hold it (`part w : Wheel[2] = (new Wheel(), new Geared());` reads `Car::w.d` from both and
`Car::w.ratio` from the `Geared` one), which `-e` — a chain reading every object — refuses with `Wheel has no member ratio`. Behaviors (actions, states, calculations, constraints, requirements, cases) are not
contexts: their features hold values only while they run, which `-calc`, `-action` and the other
checks do. Library declarations are not read, nor is a variation no variant is selected for
or a referential (`ref`) feature, which hold no object of their own to read.

The three outcomes are kept apart:

| Outcome | Report | Exit |
|---------|--------|------|
| The value evaluates | `name = value` under its context | `0` |
| An input is bound by nothing in this context — an abstract or general definition read on its own | `name = <undetermined>: <input> has no value in the model` under its context | `0` |
| The value cannot be evaluated — a division by zero, quantities that cannot be combined, a cyclic dependency, a calculation that fails | `? name could not be evaluated` with the error, on stderr | `2` |

A model that does not analyse cleanly — an unresolved reference, a type error — is refused before
any value is read, as for every check, with exit 2. `-eval-all=<name>` reads one definition or usage,
or the contexts a package declares; a name that resolves to nothing, or to an element stating no
value, exits 2. With `-json` each context is one entry of `checks` whose `values` list the names and
values, and each value that could not be evaluated is an entry of status `unresolved`. The sweep
creates no object the run keeps: a definition is read through an object made for the read and
discarded after it. Each context is read as one run within the evaluation step budget
(`OPENSYSML_MAX_STEPS`): a structure too large to read within it ends that context with the
budget's error, exit 2, and the sweep goes on to the next. A definition no object can be made of —
a behavior it performs fails as it starts — is reported the same way, and `-e` on one of its members
evaluates the member's own declaration.

## Validating every usage

`-validate=<object>` checks every assertion about one object. `-validate-all` asks the model which
usages it declares and validates them all, with no list of names to maintain: every part, item,
occurrence, port, connection, interface or allocation usage a package declares is instantiated and
checked as `-validate=<object>` checks it — each `assert constraint` its type declares or inherits,
each requirement usage it carries and each `satisfy` assertion whose subject is in its tree — and a
usage nested in a definition or in another usage is validated as the object the declared usage
holds.

```sysml
package Plant {
    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        attribute pressureDrop : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
        assert constraint maxPressureDrop { pressureDrop <= 0.005 }
    }
    part feedwaterPipe : Pipe { :>> velocity = 2.1; :>> pressureDrop = 0.0139; }
    part steamPipe : Pipe { :>> velocity = 1.0; :>> pressureDrop = 0.001; }
    part def Tank;
    part tank : Tank;
}
```

```bash
$ sysml -validate-all plant.sysml
✓ package Plant
✓ assert constraint maxVelocity holds (on Plant::feedwaterPipe ID: 1)
✗ assert constraint maxPressureDrop fails (on Plant::feedwaterPipe ID: 1)
  Assertion evaluated to false: pressureDrop <= 0.005
✗ Plant::feedwaterPipe is not valid: 1 of 2 assertions fails
  standing: violated (witnessed: 1 run under reverse)
✓ assert constraint maxVelocity holds (on Plant::steamPipe ID: 2)
✓ assert constraint maxPressureDrop holds (on Plant::steamPipe ID: 2)
✓ Plant::steamPipe is valid: all 2 assertions hold
  standing: holds (observed: 1 run under reverse)
$ echo $?
1
```

The verdicts are those of `-validate=<object>`, usage by usage in declaration order, and so is the
exit status:

| What the sweep found | Exit status |
|----------------------|-------------|
| Every assertion about every usage holds | `0` |
| No usage states an assertion (`✓ The model states no assertion about a declared usage`) | `0` |
| An assertion is false, and every other one was decided | `1` |
| An assertion could not be evaluated — a feature no value reaches — or an object could not be made or fully reached, whatever the others answered | `2` |

A usage nothing is asserted about — `Plant::tank` above — is passed over rather than reported
undecided, as naming it with `-validate=Plant::tank` reports it: the sweep asks about the model, and
such a usage says nothing about it. A definition is not swept on its own, since it names no one
object; its assertions are checked on each usage typed by it. A usage a package declares without a
name is validated as an object of its own. A usage bound to a value (`part made : Pipe = new Pipe(9.0);`,
`part both : Pipe[2] = (good, bad);`) or holding several objects (`part three : Pipe[3]`) is validated
as each object it denotes, one report per object, where `-validate=<object>` validates one object made
for the usage; one whose objects the model leaves open (`part open : Pipe[1..*];`) is undecided, with
`denotes <undetermined>: what the model leaves open was not validated`, after the objects it certainly
denotes — a usage subsetting it — are validated. A part declared without a name inside a definition or
another usage is held under no feature of the object, so it cannot be reached: the usage holding it
is reported with `Not validated: an unnamed part: no feature of the object holds it` and is
undecided rather than valid, as `-validate=<object>` reports it. `-validate-all=<name>` validates one
usage, named directly or through an alias, or the usages a named package declares, the packages
nested in it included; a name that resolves to nothing, or under which no usage states an
assertion, exits 2. A model that does not analyse cleanly is refused before any usage is validated,
as for every check. With `-json` each assertion and each usage's summary is one entry of `checks`.

Bare `-validate` is unchanged by the sweep: it reports diagnostics, evaluates no assertion and exits
0 on the model above, so a pipeline gating on it keeps its exit status until `-validate-all` is
added to it.

`-validate-all` is a feature group of the default build. The RE build
([`sysml_re`](wasm.md#building)), the browser REPL included, leaves it out to stay within its
download budget: it refuses the flag with exit 2, its prompt has no `%validate-all`, and
`-validate=<object>` and `%validate` still check one object. `-tags sysml_novalidateall` leaves out
this group alone.

## Rendering a run

`-render-run <kind>=<path>` writes the trace of a behavior run as a timeline or message sequence.
Run it with `-state`, `-action` or `-advance`; the trace is recorded silently unless `-trace`
also asks to print it. Repeat the flag for both renderings, and bound how much each draws with
`-render-limit <count>` (200 spans or messages by default):

```bash
sysml examples/run-timeline/run-timeline.sysml \
  -instantiate RunTimeline::mission \
  -state "RunTimeline::Controller::modes RunTimeline::mission.controller" \
  -state "RunTimeline::Instrument::modes RunTimeline::mission.instrument" \
  -advance 6 \
  -render-run timeline=timeline.mmd \
  -render-run sequence=sequence.puml
```

The output extension selects text (`.txt`), Mermaid (`.mmd`, `.mermaid`), PlantUML
(`.puml`, `.plantuml`) or SVG (`.svg`); `-render-form` can select a form for another extension,
and is how the animated SVG is asked for: `-render-form svg-animated`. DOT is not
available for run output.

The `svg` form is a self-contained drawing that needs no other tool: a timeline is one lane per
`<object>.<machine>` with each state a labelled bar over a shared time axis, a state held for no
time a tick, and the notices the Mermaid form prints under the title; a sequence is one lifeline
per participant with a labelled arrow per message in run order. `svg-animated` is the same
drawing replaying the run with SMIL animation and no script: a cursor sweeps the timeline while
the state under it brightens, and a sequence's messages appear in turn with a marker travelling
along each arrow. The replay lasts one second per step of the run (an instant at which some lane
changes, or a message) plus one second holding the final state, then loops; a viewer without
SMIL shows the complete, final picture. See
[SVG and animation](../project/view-rendering-forms.md#svg-and-animation). A run rendering cannot be combined with a model or document rendering,
query, schedule exploration or multi-run analysis. Run output cannot be written to standard output
with `-json`; name a file for each rendering instead. `-render-run` cannot be combined with
`-compare-results`. `-render-link` links sequence object participants to their type declarations,
and PlantUML and SVG timeline lanes and single-state spans to their declarations (`<a href>`
elements in the SVG). Mermaid gantt and run messages are not linked.

## Listing documents and views

`-list` names what the loaded model declares by the qualified names `-render-document` and
`-render` read, so a name is copied from the listing and passed back unchanged:

```bash
sysml model.sysml -list documents
# document  Reports::'Mass Report'
# document  Reports::'line\nbreak'
sysml model.sysml -list views
# view  textual  Kit::asText  (unsupported: Kit::asText: textual rendering (render Views::asTextualNotation) is not supported; ...)
# view  table    Kit::'parts table'
# view  tree     Kit::vehicleView
sysml model.sysml -render-document "Reports::'Mass Report'" -doc-form html -o mass.html
```

Each name is written as the notation writes it: a segment that is not a plain identifier is
quoted, a quote inside escaped, a `::` inside a quoted segment kept within it, and a line break
in a name written as `\n` inside the quotes, so every item stays on one line. The targets are:

- `documents` — every document definition (a `part def` specializing `DocumentQueries::Document`)
  the model's own files declare.
- `views` — every view they declare, with the rendering kind it states. A view whose kind this
  build does not produce (`textual`, `geometry`, `timeline`) is listed too, marked unsupported with
  the reason `-render` would give.
- `diagrams` — the graph-shaped views: those of the kinds `-render` draws as a graph of nodes and
  edges and a document's `Diagram` block writes in the `-diagram-form` forms — `tree`,
  `interconnection`, `state`, `action`, `case`, `mixed`, `sequence`, `requirement`, `definition`
  and `package`. A `table` or `matrix` view, which a document writes as a table, and an unsupported
  kind are not among them.
- `pseudo-views` — the pseudo-views (`#tree`, `#state`, …) a document declaring no view is rendered
  through; they need no model.
- `all` — the documents followed by the views.

Documents and views are each listed in qualified-name order; the library's are not listed.
`-list-kind state,action` keeps the views of the kinds it names, under `views`, `diagrams` or
`all`; an unknown kind is refused with the kinds there are, and so is the flag with `documents` or
`pseudo-views`, which have no kind to filter by.

```bash
sysml model.sysml -list diagrams -list-kind state,action
sysml model.sysml -list all -list-form tsv
sysml model.sysml -list views -list-form json
```

`-list-form` chooses the form: `text` (the default) writes one line per item, its columns aligned
— `document  <name>`, `view  <kind>  <name>`, an unsupported view followed by
`  (unsupported: <reason>)`. `tsv` writes the header record
`category	kind	supported	file	line	name	reason` and then a record per item, a tab or
line break inside a field escaped as `\t` or `\n`. `json` writes an array of objects with the fields
`category`, `name`, `kind`, `supported`, `reason`, `file` and `line`, each left out when empty — a
document has no kind or support, a supported view no reason. `file` is the path the declaration
was loaded from, as named on the command line, and `line` its 1-based line.

The model is loaded and analysed as `-render-documents` loads it: one that does not load or does
not analyse cleanly stops the run with status 2 and its diagnostics. A model that declares nothing
to list writes nothing and exits 0. The listing goes to stdout and the loading report to stderr.
`-list` cannot be combined with `-render`, `-render-all`, `-render-document`, `-render-documents`,
`-render-run`, `-convert`, `-migrate`, `-graphs`, `-compile`, `-sync-diff`, `-sync-apply`, a query
flag, `-import`, `-html-default-css`, `-o` or a check flag. The REPL's `%documents` and `%views [diagrams] [<kind>...]` print the same
text form (see [REPL commands](repl-commands.md)).

## Rendering a view

`-render <view>` renders one view of the model and exits. Every file named on the command line is
loaded as one model, as `-render-all` and `-render-document` load theirs, so the view may expose
elements a sibling file declares. The rendering kind comes from the view's `render` member, or is a
containment tree if the view does not state one. This build can produce a tree, an interconnection
diagram, a state machine, an action flow, case and mixed diagrams, a sequence diagram, a table, a
`GridView` relationship matrix, and requirement, definition and package graphs for filtered
`GeneralView`s. A geometry view is recognized but not drawn. A standard `GridView` with a positive,
resolved relationship selector in its own or inherited filter or expose filter renders as a matrix;
selectors under `not` do not activate it, and an explicit `render asElementTable;` stays a table.
The matrix includes unnamed exposed members and their nested named or unnamed relationships; an
ordinary table's exposure is unchanged. Pseudo-views let you render without declaring a view: `#tree` renders
every file `-render` loaded (or every document loaded in the REPL), while `#tree:<name>`,
`#interconnection:<name>`, `#state:<name>`, `#action:<name>`, `#case:<name>`, `#mixed:<name>`,
`#sequence:<name>`, `#table:<name>` and `#matrix:<name>`
render the named element directly (`-render '#interconnection:Plant::Loop'`, quoted for the shell).
`#matrix` renders all loaded content.
Only kinds registered as pseudo-views are offered; a filter-dependent `GeneralView` graph remains
available through its declared view.

At the `sysml` prompt and in the Jupyter kernel, `%viz` is the OMG pilot kernel's spelling of the
same rendering: `%viz [--view=<VIEW>] [--style=<STYLE>...] [<form>] <name> [<name>...]` draws
several named elements in one diagram, `--view` naming the kind (`TREE`, `INTERCONNECTION`,
`STATE`, `ACTION`, `SEQUENCE`, `MIXED`, `CASE`) or `DEFAULT` choosing it from what the names
resolve to; see the [REPL commands reference](repl-commands.md).

A matrix's rows are relationship sources, its columns are targets, and each cell lists its
relationship keywords in the order `satisfy`, `verify`, `allocate`, `connect`, `derive`, `refine`,
`dependency`. It supports text, Markdown, CSV and TSV. Mermaid, DOT, PlantUML and D2 are refused as
non-tabular forms. Members exposed without a displayed relationship are named in a notice; an
exposed-but-unrelated matrix is distinguished from one with nothing exposed.

A document `Diagram` block over a matrix remains a table whichever `-diagram-form` is selected,
including `d2`.

Case and mixed views may also select their rendering through the bundled `OpenSysMLRenderings` library:
import `OpenSysMLRenderings::*`, then use `render asCaseDiagram;` or `render asMixedDiagram;`, or
specialize `CaseView` or `MixedView`. Case diagrams default to left-to-right and mixed diagrams
to top-to-bottom; both use Mermaid as their machine-readable form.

An interconnection draws the exposed parts, the ports on their borders, and the connectors between
them. A part's ports are those its definition declares as well as any it declares itself — `part
heating : HeatingSystem` shows the `durationIn : ~DurationPort` HeatingSystem declares, `~` marking a
conjugated port — and a connection, interface, flow or binding whose end names a port
(`connect control.durationOut to heating.durationIn`) is drawn to that port, not to the part. The
text form writes each port as a `port` line under its part and an edge's ends as `part.port`; the
library's own `ownedPorts`, `subports` and `interfacingPorts` are not drawn. A part whose definition
declares no port is a plain node.

```bash
# The ASCII text form a person reads, written to fit the terminal
sysml model.sysml -render Views::vehicleView

# The machine-readable form of the kind: piped, redirected or written to a file
sysml model.sysml -render Views::vehicleView | tee view.mmd
sysml model.sysml -render Views::partsTable > parts.md
sysml model.sysml -render Views::vehicleView -o view.mmd

# Either form, whatever the destination
sysml model.sysml -render Views::partsTable -render-form markdown
sysml model.sysml -render Views::vehicleView -render-form text

# Graphviz DOT for a graph-shaped kind, to lay out with dot(1) or any Graphviz-reading tool
sysml model.sysml -render Views::vehicleView -render-form dot -o view.dot
sysml model.sysml -render Views::vehicleView -render-form dot -render-palette okabe-ito -o view.dot
sysml model.sysml -render Views::vehicleView -render-form dot -render-unplaced strip -o view.dot
sysml model.sysml -render Views::vehicleView -render-form dot -render-compartments most -o view.dot

# PlantUML in the Pilot visualizer's B&W style, for a PlantUML toolchain; no jar is run
sysml model.sysml -render Views::vehicleView -render-form plantuml -o view.puml
sysml model.sysml -render Views::handshake -render-form plantuml -render-palette tol-bright -o handshake.puml

# D2 in the same look, for a D2 toolchain; no d2 is run
sysml model.sysml -render Views::vehicleView -render-form d2 -o view.d2
sysml model.sysml -render Views::handshake -render-form d2 -render-palette tol-bright -o handshake.d2

# Link diagram elements to the declarations' source locations
sysml /absolute/path/model.sysml -render Views::vehicleView -render-form dot \
  -render-link 'vscode://file/{file}:{line}:{col}' -o view.dot

# A table as comma- or tab-separated values, for a spreadsheet or a script
sysml model.sysml -render Views::partsTable -render-form csv -o parts.csv
sysml model.sysml -render Views::partsTable -render-form tsv | cut -f1,3

# A view over several files, loaded as one model
sysml types.sysml model.sysml -render Views::vehicleView
sysml model/*.sysml -render Views::partsTable -render-form markdown -o parts.md

# Render a named element, or the whole model directly, without declaring a view
sysml model.sysml -render '#state:Vehicle::controller'
sysml model.sysml -render '#tree'
```

When `-render-form` is not given, the form depends on whether a person or a tool reads the output: the
text form when stdout is a terminal, and the machine-readable form of the kind — Mermaid for a
graph-shaped kind — when stdout is a file or a pipe. Only that distinction is made: the extension of
the `-o` path selects no form, so `-o view.dot`, `-o view.puml` or `-o view.drawio` without
`-render-form dot`, `plantuml` or `drawio` writes Mermaid under that name. (`-render-run` differs: its
path extension does select a form.) The text form is ASCII, and its table is laid out to fit the terminal,
wrapping a cell wider than its column rather than truncating it. Into a file or a pipe, every column
is as wide as its widest cell, so a saved artifact does not depend on the window it was written from.

The rendering is the run's result, so it is the only thing on stdout. Load reports, analysis
diagnostics, a note that the rendering is empty, and any element the rendering cannot represent all
go to stderr, and `-o` writes the rendering only. A view that exposes nothing renders an empty
artifact and says so. A name that is not a view, a rendering kind this build does not produce, a
form the kind cannot be written in, and a model that did not analyse cleanly each stop the run with
status 2. Rendering decides nothing about the model, so it cannot be combined with a check flag or
with `-convert`.

`-render-all <dir>` writes every declared view of all loaded files, in document and declaration
order. Each qualified view name becomes a file name with `::` replaced by `.`; any other byte a
filesystem does not take in a name — `/`, `\`, `:`, `.` (so the two `.` cannot be confused), `%`,
`<`, `>`, `"`, `|`, `?`, `*`, and control characters — is written as `%XX` (its byte in upper-case
hex), and a stem Windows reads as a device (`CON`, `NUL`, `COM0`–`COM9`, `COM¹`–`COM³`, `LPT0`–`LPT9`,
`LPT¹`–`LPT³`, in any letter case) has its first byte encoded too. The rule is the same on every
platform and reverses to the view name, so `Views::'Pointing w/NSEN'` is written as
`Views.Pointing w%2FNSEN.mmd`. A name that would run past
the 255 bytes a path component may hold is cut short of that — at a boundary that splits neither a
`%XX` nor a UTF-8 sequence — and tagged with `~` and the first 16 hex digits of the SHA-256 of the
full encoded name, so two long names that agree up to the cut still take two files; such a file
name no longer reads back to the view name. Two views whose names meet in the same path — letter
case aside under Unicode's simple case folding, since a filesystem may ignore it — are each
written under their name tagged the same way (`Views.Report~<hash>.dot` and
`Views.report~<hash>.dot`), so neither overwrites the other; a view meeting no other keeps its
plain name. Only views written in the requested form take part, and a plain name that meets a
tagged one is tagged in turn, so no two files written in one run meet. With no
`-render-form`, graph-shaped kinds use Mermaid (`.mmd`) and table or matrix kinds use Markdown (`.md`); a forced text form uses
`.txt` and unbounded width, a forced `dot` form uses `.dot`, and a forced `plantuml` form uses
`.puml`, PlantUML's conventional extension, a forced `d2` form uses `.d2`, a forced `drawio` form uses `.drawio`, and a forced `csv` or `tsv` form writes the tables as
`.csv` or `.tsv` and skips every other view.

```bash
sysml types.sysml model.sysml -render-all rendered
sysml model.sysml -render-all rendered-text -render-form text
```

The directory is created if needed. Written paths, load reports, and notices (prefixed by the view
they concern) go to stderr; stdout stays empty. An unsupported rendering kind, or a forced form the
kind cannot be written in, is reported and skipped without failing the run. A model with no declared
views, or an analysis error, stops the run with status 2. `-render-all` cannot be combined with
`-render`, `-o`, `-convert`, or a check flag.

The rendering is **tool-defined output**: SysML v2 §10.2 specifies the notation a view is written
in, not how a tool draws it. Mermaid is the machine-readable form for the graph-shaped kinds because
it renders as-is in Markdown, documentation sites and editors without a separate rendering tool, and
has dedicated state diagram and sequence diagram grammars. A table or matrix uses Markdown as its
machine form. An explicitly requested graph form (`mermaid`, `dot`, `plantuml`, `d2` or `drawio`) is refused
for a table or matrix rather than written as another form.

The forms a kind can be written in:

| Form | Kinds | What it is |
| --- | --- | --- |
| `text` | every kind | ASCII a person reads; the default at a terminal |
| `mermaid` | `tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `sequence`, `requirement`, `definition`, `package` | The machine-readable form of the graph-shaped kinds; table and matrix kinds use Markdown instead |
| `markdown` | `table`, `matrix` | A pipe table, the machine-readable form of a table or relationship matrix |
| `csv` | `table`, `matrix` | Comma-separated values: a header record of the columns, then one record per row, each field quoted as RFC 4180 quotes it; for a spreadsheet or a CSV reader |
| `tsv` | `table`, `matrix` | The same records with a tab between fields; a field holding a tab, a quote or a line break is quoted as CSV quotes it, so a CSV reader set to a tab delimiter reads every one back |
| `dot` | `tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `requirement`, `definition`, `package` | Graphviz DOT, an alternative to Mermaid for Graphviz toolchains and layouts of large graphs |
| `plantuml` | `tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `sequence`, `requirement`, `definition`, `package` | PlantUML in the Pilot visualizer's B&W style, for PlantUML toolchains; an alternative form with a sequence grammar |
| `d2` | `tree`, `interconnection`, `state`, `action`, `sequence`, `requirement`, `definition`, `package` | [D2](https://d2lang.com) in the same look, for D2 toolchains; nested containers, pseudostate glyphs and D2's sequence diagram |
| `drawio` | `tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `requirement`, `definition`, `package` | An uncompressed [diagrams.net](https://www.diagrams.net) (draw.io) file for draw.io desktop, the web editor and the VS Code draw.io extension; stated positions and routes kept, a view that states no layout laid out in layers by Graphviz's `dot` where one is found and on a grid for draw.io's layout otherwise |

A node's label follows the graphical notation's header: the kind leads on its own line in
guillemets, the element's name follows, with ` : Type` after it for a typed usage, and any note
(`initial`, `already shown`, `own flow`) comes after that. An anonymous element leads with its kind and has no
keyword line. The text form keeps the notation's keyword-leading declaration order instead. One node
in each form:

| Form | `part pump : Pump` |
| --- | --- |
| `text` | `part pump : Pump` (a note in parentheses after it: `part sensor : Pump (already shown)`) |
| `mermaid` | Flowchart labels use Markdown when every line is safe: an italic keyword line, then bold head lines and plain details separated by real newlines; unsafe labels fall back to an escaped `<br>` label. State and sequence labels use `<br>` with the same keyword-first order |
| `dot` | `"n1" [label=<<font point-size="10">«part»</font><br/><b>pump : Pump</b>>];` — an HTML-like label, the keyword line at 10pt over the name in bold |
| `plantuml` | `rectangle "<size:10>//«part»//</size>\n**pump : Pump**" as n1 <<part>> <<usage>>` — a creole label, the keyword line italic at 10pt over the name in bold; the stereotypes drive the style and are hidden |
| `d2` | `n1: "«part»\npump : Pump" { class: usage }` — a quoted label with the keyword line over the name, the class the B&W rule the node takes |
| `drawio` | `<object id="n1" label="«part»&#xA;pump : Pump" fqn="…::pump" kind="part" …><mxCell style="swimlane;rounded=1;…" vertex="1">` — the keyword line over the name as the swimlane header, the element's qualified name on the wrapping object |

An association end's name — a composite part's name and multiplicity on the composition from its
owner to its type, a `ref`'s on its reference edge, each end of a connection def drawn as a line
between its end types — is drawn at the end it names, as the graphical notation draws an end name,
not along the edge; a connection's own name stays along the edge. Each form sets it where its
grammar has a place at an end: `dot` as `headlabel` (`taillabel` at the tail; set by
Graphviz beside the head of a laid-out edge, and by `head_lp` beside the last segment of a routed
edge before that end, clear of the line, the boxes and the other labels), `plantuml` in quotes
before the end's alias (`n0 *-- "wheels[4]" n16`), `d2` as the arrowhead's label
(`target-arrowhead: { label: "wheels[4]" }`). `mermaid`'s flowchart and the `text` form have no
place at an end and keep the name in the edge's text (`◆ wheels[4]`), where it reads as the
edge's label; the LSP's render result carries no label positions and keeps it there too.

An action rendering draws the action's own directed parameters as pins on its frame — `in` and
`inout` on the frame's input side, `out` and `return` on the output side; a usage's are the ones its
type gives it — the way it draws each nested node's parameters as pins on the node, and draws a
parameter binding between the frame and a node's pin, or between two nodes' pins, as a binding edge
between the pins: a nested parameter's value naming the action's parameter (`in b = bread;`,
`in bread = ToastBread::bread;`, `out x :>> x = y;`), or an explicit `bind pack.boxed = toast;`. A
name the node declares or inherits itself (`action child { in x; in y = x; }` under a frame with its
own `x`) is the node's, not the frame's, and binds no frame pin; a node whose flow is drawn inside it
binds its own parameters to its nodes' pins as the frame does. A binding one end of which is no pin —
a literal, an expression, an attribute — draws nothing. `dot`
sets the frame's pins on the cluster's border as squares, the way it sets a node's; `text` lists
each pin under its node (`in bread`) and names the pins an edge joins (`heat.t => pack.t`,
`ToastBread.bread == heat.b`); `mermaid`'s flowchart draws the pins an edge ends at, and lists the
rest in a `parameters` compartment of their node (`parameters`, `in x`, `out result`); `plantuml`'s
state grammar has no pin, so it names the edge's pins in the edge's label (`n0 -- n1 : bread = b`)
and lists every pin in its node's `parameters` compartment; `d2` draws the pins an edge ends at as
nodes nested in their owner, and lists the rest in the `parameters` compartment.

A calculation whose body states a result expression (`calc add { in x; in y; return : Integer;
x + y }`) shows it in a `result` compartment of its node, in every form; an action that declares no
nodes is noted `declares no nodes`, and a calculation never is.

A tree rendering draws the directed parameters of a calculation, action or constraint definition or
usage — `in`, `out`, `inout` and `return` — as parameter pins of their owner's node rather than as
nested members, a `return` declaring no name as the `result` output: `text` lists them under the
node direction first (`in x : Integer` with `typings` shown), `dot` and `d2` draw them as pins, and
`mermaid` and `plantuml` list them in a `parameters` compartment of the node's label. A usage typed
by a definition shows each parameter once, the definition's as inherited (`^y`).

Every `subgraph` of a Mermaid flowchart opens on a `direction` statement restating the
flowchart's, because Mermaid lays out a subgraph that states none without regard to the
flowchart's; a tree draws containment as edges, not subgraphs, so it carries none.

The first line of a subgraph or composite-state title puts the keyword and name together, since
Mermaid reserves one title line in layout. Only a flowchart subgraph title that still spans
multiple lines — a name with a line break or additional notes — adds
`flowchart.subGraphTitleMargin.bottom` to the frontmatter, at 24px per extra line. The flowchart
theme CSS that centres multi-line titles remains:

```
---
config:
  themeCSS: ".cluster-label .nodeLabel { text-align: center; }"
---
%% Plant::loopView — interconnection rendering (render asInterconnectionDiagram)
flowchart LR
  subgraph n0 ["`*«part def»* **Loop**`"]
    direction LR
  …
```

The generated title-margin setting travels with the text into every consumer (`-render`,
`-render-all`, `%render`, `opensysml/render`, and the Mermaid fences of a document in Markdown,
HTML and PDF), and Mermaid 10.5 and later reads it. A flowchart with no multi-line container
title has no `subGraphTitleMargin`; a `tree` rendering (its containment is edges), a `state`
and a `sequence` diagram do not use that flowchart setting.

`dot` writes a `digraph` with one `// view:`, `// kind:` and `// layout:` header comment line and
one `// not represented:` line per notice, the same header Mermaid writes as `%%` comments.
Node and cluster labels are HTML-like strings (`label=<…>`) with `&`, `<`, `>` and `"` in a name
written as entities; edge labels, identifiers and geometry stay double-quoted strings.
Containment becomes a `subgraph "cluster_…"`, the flow direction becomes `rankdir`, and edges keep
Mermaid's semantics: a connection is undirected (`arrowhead=none`), a flow is dashed, a transition
or succession is a solid arrow drawn at the Pilot visualizer's thickness (`penwidth=3` for a
connection). A part's ports are drawn on it as small squares labelled `name : Type`, on the edge of
the part's box in a laid-out diagram (`"n2":"n2.0" -> "n1":"n1.0"`) or pinned nodes on the
part's border when the view positions it, and a connector at a port is drawn to the square. An
action's or calculation's parameter pins are drawn the same way, inputs on the top edge and outputs
on the bottom. The
drawing is in the Standard B&W style of the OMG SysML v2 Pilot Implementation's
visualizer, after Hisashi Miyashita's `sysmlbw` PlantUML skin: Helvetica text, white fills, thin
`#181818` lines, square definitions and rounded usages, a bold name over an italic `«keyword»`
line, unfilled black-bordered clusters, and unnamed initial and final pseudo-states as the filled
UML dot ([the translation](../project/view-rendering-forms.md#style)). Producing DOT needs no
Graphviz installation; laying it out does, with the engine the `// layout:` header names
(`dot -Tsvg view.dot`, or `neato -Tsvg view.dot` when the view states positions — below). A typing
edge is written `arrowhead=empty, class=definition`: Graphviz has no arrowhead for the two dots the
notation sets beside the triangle's base, so `dot` alone draws the hollow triangle, and the drawings
OpenSysML has Graphviz make — a rendered document, the language server's and the Jupyter kernel's —
add the dots. A
`sequence` view has no DOT counterpart and, like a `table`, is refused with status 2 when `dot`
is forced.

`plantuml` writes an `@startuml` … `@enduml` file for a PlantUML toolchain — the OMG Pilot's own
visualizer draws with PlantUML — with the same header as `'` comments (`' <view> — <kind> rendering`,
one `' not represented:` line per notice), the Pilot's B&W style inline as a `<style>` block plus
`skinparam wrapWidth 300`, and one grammar per kind: a tree is a class diagram (`hide circle`,
`hide empty members`, containment as `parent -- child` edges as the other forms draw it), an
interconnection nested `rectangle` blocks with a `port "name : Type"` element on the border of each
part that has one, the Pilot's heavy `-[thickness=3]-` connectors and dashed `-[dashed]->` flows
drawn between the ports they name (`n2.0 -[thickness=3]- n1.0`), a state rendering the `state` grammar with composite states, `[*] -->`
starts and PlantUML's pseudostate stereotypes, an action rendering the state grammar too (PlantUML's
activity syntax is procedural and cannot hold an arbitrary graph of successions and flows), and a
sequence `participant`s and `->` messages one for one with the Mermaid form. Each node's keyword is
a stereotype (`<<part def>>`, `<<state>>`) that the style selects on, hidden so the label's `«keyword»`
line is the only one printed. `TB`/`LR` become `top to bottom direction`/`left to right direction`;
PlantUML has no reversed direction, so `BT`/`RL` take the nearest forward one under a
`' not represented:` notice. PlantUML pins no position either, so DiagramLayout geometry is kept as
`' canvas:`, `' layout:` and `' route:` comments and noticed — `-render-form dot` is the form that
honours it ([the PlantUML section](../project/view-rendering-forms.md#plantuml)) — but the diagram
draws the nodes the DOT form draws: in a view that positions some nodes, the placed ones and the
edges between them, with the unplaced accounted for in a `' not represented:` notice, and every
node under `-render-unplaced strip`. Producing PlantUML
needs no Java and no PlantUML jar; drawing the file does (`java -jar plantuml.jar -tsvg view.puml`).

`d2` writes a [D2](https://d2lang.com) file for a D2 toolchain, with the same header as `#`
comments (`# <view> — <kind> rendering`, one `# not represented:` line per notice), the Pilot's
B&W look as a `classes` block every node and edge names (`definition` square, `usage` rounded,
`package` and `region` containers, `connection` heavy, `flow` dashed), and one shape per kind: a
tree is flat nodes joined by `--` containment lines as the other forms draw it, an
interconnection nested containers with a drawn port a small node inside the part that owns it and
connectors between the ports they name (`n0.n1."n1.0" -- n0.n2."n2.0"`), a state or action
rendering nested containers with its control nodes as pseudostate glyphs (a filled dot for a start
or junction, a double-bordered dot for a final, a bar for a fork or join, a diamond for a decision,
choice or merge, an `H` circle for history), a GeneralView graph flat nodes joined in the
class-diagram notation, and a sequence D2's `shape: sequence_diagram` with
its lifelines and `->` messages one for one with the Mermaid form. `TB`/`LR`/`BT`/`RL` become
`direction: down`/`right`/`up`/`left`. D2 lays the diagram out itself, so DiagramLayout geometry is
kept as `# canvas:`, `# layout:` and `# route:` comments and noticed — `-render-form dot` honours
it ([the D2 section](../project/view-rendering-forms.md#d2)) — and the diagram draws the nodes the
DOT form draws under `-render-unplaced`. Producing D2 runs no `d2`; drawing the file does
(`d2 view.d2 view.svg`).

`drawio` writes an uncompressed [diagrams.net](https://www.diagrams.net) (draw.io) file — one
`<diagram>` named for the view in an `<mxfile host="OpenSysML">` — that draw.io desktop, the
diagrams.net editor and the VS Code draw.io extension open and edit as it is: nodes as stacked
swimlanes with the keyword line over the name and a cell per compartment, nested parts and regions
as children of their container, ports on the border, pseudostates as the UML template's shapes,
edges in the §8.2.3 glyphs with their labels, notes and embedded pictures, and every semantic cell
wrapped in an `<object>` carrying the element's qualified name, kind, view and declaration. Stated
positions, routes, colours, fonts and the canvas are kept, and every edge the view leaves unrouted
is routed before writing by libavoid, the orthogonal router the VS Code diagram panel draws with,
so the file carries each bend; a view with no stated layout is laid out
in layers by Graphviz's `dot` (`OPENSYSML_DOT`, else `PATH`), and where none is found it is laid on
a grid and the file opens with comments saying so and why — *Arrange › Layout* in draw.io, or
`drawio --normalize --layout '[{"layout":"elkLayered"}]'` on draw.io desktop's command line (32 and
later), arranges it. The view frame holds the drawing, so such a layout arranges it inside the frame. Every graph-shaped kind but `sequence` has the form, draw.io having no sequence
grammar; the notation of each element is in
[the draw.io section](../project/view-rendering-forms.md#drawio). Producing the file runs no
draw.io.

`-render-palette <name>` fills the Mermaid, DOT, PlantUML, D2 and draw.io nodes with a colourblind-safe palette by
**keyword family** — a `part def` and a `part` share a hue, a `port` takes the next, and so on through
item, port, attribute, action, state, requirement, constraint, connection, interface, use case,
case, allocation, analysis, verification, enum, occurrence and flow. A definition is filled with
the family colour, a usage with a lighter tint of it, both bordered in the colour; every fill is
lightened until black text on it reads at the WCAG AA ratio of 4.5:1, and pseudo-states, control
nodes and cluster borders stay black and white. The palettes are `okabe-ito` (Okabe & Ito),
`tol-bright`, `tol-muted` and `tol-light` (Paul Tol), `brewer-set2` and `brewer-dark2`
(ColorBrewer), and the sequential `viridis` and `cividis` (matplotlib), which are sampled evenly
across the families the view draws, darkest first
([the palettes and their sources](../project/view-rendering-forms.md#palettes)). The palette
applies to the `dot`, `mermaid`, `plantuml`, `d2` and `drawio` forms: DOT, Mermaid, D2 and draw.io draw the same fill and border
hex per graph node (D2 as `style: { fill; stroke }` on the node), while PlantUML draws the same fill (`#hex;line:hex` on an element). PlantUML
sequence participants take their family fill; Mermaid accepts a sequence palette but notes that it
cannot fill individual participants. Text and Markdown ignore palettes. A name that is no palette is refused with
status 2 and the names there are; `-render-palette` without `-render` or `-render-all` is refused
likewise.

`-render-link <template>` gives linkable diagram nodes and edges URLs to their source, and also
links run sequence object participants and PlantUML timeline lanes and single-state spans. A template
may contain `{file}`, `{line}`, `{col}`, `{qname}` and `{id}`. Substituted values are UTF-8
percent-encoded; URL delimiters written literally in the template remain literal. `{file}` is the
path as loaded, not a path resolved against the rendering's output directory: use absolute input
paths when a link must work outside the process's working directory. Synthetic origins, missed
source locations and bundled library declarations are left unlinked. DOT writes `URL` and
`tooltip` attributes; PlantUML writes `[[url]]` on nodes and edges (not ports or initial
pseudostate arrows); D2 writes `link:` on nodes, containers and edges (not pins); Mermaid writes `click` statements for non-composite flowchart and simple state
nodes and `link` statements for sequence participants, but not edges, subgraphs or composite
states. The pinned Mermaid CLI 11.16.0 defaults to `securityLevel: strict`, which strips links
with non-HTTP(S) schemes, including `vscode://` and `file:///`. It rewrites sequence hrefs under
both `strict` and `loose`: `https://example.com/c%5D%22%23#L3` becomes
`https://example.com/c]%22#`, losing its fragment. `{"securityLevel":"loose"}` preserves those
schemes, but not the URL rewriting or fragment loss. In document
output, source links are supported for diagram elements; HTML does not create element-anchored
sections. The option requires `-render`, `-render-all`,
`-render-document` or `-render-documents`.

`-render-style <style>` names the look the DOT and Mermaid forms draw in. DOT defaults to
`blueprint`; `editorial` is an alternative. Both default to the Okabe–Ito semantic palette.
Use `-render-palette carbon` for IBM Carbon, `-render-palette tableau` for Tableau 10, or
`-render-palette none` to disable semantic colours. To reproduce the previous default DOT,
pass `-render-style pilot -render-palette none`. Set `OPENSYSML_RENDER_STYLE` and
`OPENSYSML_RENDER_PALETTE` in your shell profile to remember your CLI preferences; flags override them.

`pilot` remains the Mermaid default and reproduces the Pilot visualizer's Standard B&W;
`cameo` is the look of Cameo Systems Modeler, for a diagram
migrated from a `.mdzip` to keep the look its authors saw: a diagram frame with the
`stm [State Machine] Owner [ Name ]` header tab, 11 pt Arial, Cameo's gradient fills — pale
yellow states, green actions, orange blocks — with thin dark borders, a state's `do / Activity`
compartment under a rule, the initial dot, final bull's-eye, decision diamond and fork bars, and
notes with a folded corner and dashed anchor, each colour measured from Cameo's own output
([the measurements](../project/view-rendering-forms.md#the-cameo-style)). Mermaid draws supported
Cameo details but flattens gradients and omits the frame and header tab. A palette may be named
with it and recolours the plain nodes. The style applies to `-render`, `-render-all` and the
`dot` and `mermaid` diagrams of `-render-document` and `-render-documents` in every `-doc-form`;
PlantUML writes a `not represented: style cameo` notice, and text and Markdown ignore it. A
member's own `DiagramLayout::Style` — fill, line and text colour, font, size,
weight, slant — is drawn over either look, and a `DiagramLayout::Note` beside the member it is
about ([the annotations](../project/diagram-layout-annotations.md)). An unknown
style is refused with status 2 and the list of available styles; `-render-style` without something to
render is refused likewise.

```bash
sysml Project.sysml -render-document Project::DesignDescription \
    -doc-form pdf -diagram-form dot -render-style cameo -o DesignDescription.pdf
```

`-render-ports <display>` is how much of a part's ports an interconnection or mixed rendering draws. `minimal`,
the default, draws on each part the ports a connector, interface, flow or binding of the view
ends at and the ports the part usage declares itself, and no other — each a small square on the
part's border with its name beside it (and, for a port the part usage declares, `: Type` after
the name when `-render-show typings` shows the typings), the connector ending at the square — so a crowded diagram
shows what it connects and what its parts declare, and nothing more; a part that declares no port
and none of whose ports is connected draws as a part without ports does. `full` draws every
port a part has, its own and those from its definition, labelled `name : Type` (with `~` for a
conjugated one) when `-render-show typings` shows the typings. The display applies to the DOT, PlantUML, Mermaid and text forms alike, and to
no kinds but interconnection and mixed renderings; a `Diagram` block of a document states its own
([`ports`](../manual/authoring.md#diagrams)). A name that is neither display is refused with
status 2 and the two there are; `-render-ports` without `-render` or `-render-all` is refused
likewise.

```bash
sysml model.sysml -render Views::loopView -render-form dot -render-ports full -o loop.dot
```

`-render-show <elements>` names the notation elements the SysML v2 notation makes optional that a
rendering draws besides the ones its view's rendering shows. By default a rendering draws port
symbols, compartments and keywords (and an action's or calculation's parameter pins, part of its node
form rather than an optional element) and leaves the rest out; each name adds one: `parameter-symbols`, a case's
`actor`, `subject` and `stakeholder` parameters as squares on the
node's boundary (without them a connection that ended at a parameter ends at the node itself, one
line per connection); `port-symbols`, a part's ports on its boundary (without them a connection
ends at the part); `compartments`, the lists of nested features inside a node; `edge-labels`, the
names of connections, flows and bindings along their lines (a sequence diagram's messages keep
theirs); `keywords`, the `«keyword»` over each
name; `multiplicities`; `typings`, the `: Type` after a name; `qualifiers`, the qualified-name
prefix of each name; `all`, every one of them. A view's rendering chooses its own in the model, by
a rendering subsetting a standard one with Boolean `showParameterSymbols`, `showEdgeLabels`, …
attributes ([rendering forms](../project/view-rendering-forms.md#optional-notation-elements));
the option adds to that choice. The elements apply to the DOT, PlantUML, Mermaid, D2 and text
forms alike, and to document diagrams. A name that is none of them is refused with status 2 and
the names there are; `-render-show` without `-render`, `-render-all`, `-render-document` or
`-render-documents` is refused likewise.

```bash
sysml lab.sysml -render 'Lab::useCases' -render-form dot -render-show parameter-symbols,edge-labels -o use-cases.dot
```

`-render-depth <levels>` bounds how many levels of nested elements a tree or interconnection
rendering draws below each exposed element, for that render only: `1` draws the exposed elements
and what they directly nest, `2` one level more, and so on. It overrides the `depth` attribute the
view states ([limiting what a view draws](../project/view-rendering-forms.md#limiting-what-a-view-draws));
`0`, the default, leaves the view's own depth in force, every level when it states none. An element
at the bound is drawn with its compartment rows and its ports, carries the note `nested deeper than
N levels; not shown`, and the elements directly below the bound are counted once in the notices.
The option applies to `-render` and `-render-all`; a document's diagram blocks draw the depth their
views state. A negative value is refused with status 2, as is `-render-depth` without `-render` or
`-render-all`.

```bash
sysml vehicle.sysml -render 'Fleet::structure' -render-form text -render-depth 1
```

A `GeneralView` whose filters select one of the specializations the OMG library documents —
`filter @SysML::RequirementUsage;`, `expose P::**[@SysML::Definition or @SysML::Usage];`,
`filter @SysML::Package;` — renders as a requirement, definition and usage, or package graph
instead of a tree, and one filtered on a case metaclass (`filter @SysML::UseCaseUsage;`) as the
case diagram a `CaseView` draws ([which filters select which](../project/view-rendering-forms.md#generalview-graphs)).
`-render-overlay verdicts` runs, for each requirement a requirement graph draws, the
verification cases verifying it, and labels the requirement with their verdicts and fills it
with the worst (pass, inconclusive, fail, error); without it nothing runs. A `-render-all`
writes the overlay on its requirement renderings and none on the others. Asking for it on
another kind stops with the reason, an unknown name with status 2 and the overlays there are,
and `-render-overlay` without `-render` or `-render-all` is refused likewise.

```bash
sysml examples/general-views-demo/vehicle.sysml -render GeneralViews::requirementView \
    -render-form dot -render-overlay verdicts -o requirements.dot
```

A rendering is laid out by whatever draws it, unless the model says where things go. The
`DiagramLayout` library (bundled, imported like any other) states that in notation: a
`metadata Layout about <element> { x = …; y = …; width = …; height = …; collapsed = true; }` in a
view's body positions the element in that view, an `@Layout { … }` inside an element's own body is
the position every view that does not place it falls back to, a `Route about <connection> {
points = (x0, y0, x1, y1, …); }` gives an edge its waypoints, and an `@Canvas { unit = "px"; width
= …; height = …; }` in the view body sizes its drawing surface. Coordinates are pixels from the
top-left corner, y downward. Mermaid cannot place a node, so the machine-readable form keeps the
geometry as comments after the header (`%% canvas: unit=px w=1200 h=800`, `%% layout: n1 x=120
y=80 w=200 h=90`, `%% route: n1->n2 320,125 400,125`) and the text form appends `at (120, 80)`,
`size 200×90` and `via (320, 125) (400, 125)` to the nodes and edges concerned. `-render-form dot`
honours it: a positioned node is pinned at the centre of its box (`pos="220,675!", pin=true`, in
points with y measured up from the canvas's bottom edge — negated when no canvas height is
stated — one pixel to one point under `inputscale=72`), a stated size is `width`/`height` in inches
with `fixedsize=true` and the label fitted to it — the name wrapped at the width and shrunk from
14 pt to 8 pt until it fits, the keyword and detail lines kept only while height remains, and a
decision, fork, initial, final or port drawn as its symbol with the name beside it (an unstated
size is fitted to the label, so the box's corner stays put), a
positioned cluster states its `bb`, a route is the edge's `pos` spline (a route of one waypoint
draws no line and is noticed), the canvas is echoed as `// canvas:` and held by an invisible
point pinned at each corner so the drawing's bounding box is the canvas, and the
`// layout:` header names the command that honours it — `neato -n2` when any edge is routed,
`neato -n` when none is — so `neato -n2 -Tsvg view.dot` draws the view where the model put it.
A node the model does not position, in a view that positions others, is left undrawn with
the edges at it — a migrated diagram shows what its source showed, and nothing lands on a
placed box — and a `// not represented:` notice counts what was left out. `-render` and
`-render-all` say the same on stderr, in whichever graph form is written, and name the flag that
draws them (`note: 1 node(s) without a position, left undrawn; -render-unplaced strip draws
them`), as they do when a positioned tree's compartment rows leave nodes undrawn, so an
artifact missing nodes is not mistaken for the whole view;
`-render-unplaced strip` draws those nodes instead, in rows below the canvas or the positioned
boxes, wrapped at the drawing's width and clear of it and of one another. Either way every node
drawn is pinned, so `neato` is never left to place one. The Mermaid and PlantUML forms draw the
same node set and edge set: the placed nodes alone by default, under a `%% not represented:` or
`' not represented:` notice counting the unplaced, and every node under `-render-unplaced strip`,
laid out by the tool that draws them since neither pins a position. So a positioned view's figure
in a document shows the picture its layout describes in whichever `-diagram-form`, and an
exposed package the layout does not place does not expand into a chart of its whole contents.
A model with no layout annotations renders exactly as before. `-validate` reports a `Layout` or
`Route` on an element the rendering does not draw as a node or an edge, a `Route` with an odd
number of values, a `Canvas` outside a view, and two positions for one element in one view (the
first applies). See
[Diagram layout annotations](../project/diagram-layout-annotations.md).

```bash
sysml model.sysml -render Views::vehicleView -render-form text
# part engine : Engine at (120, 80) size 200×90
```

`-render-documents <dir>` renders every document definition the loaded model declares into the
directory, one Markdown file per document, in fully-qualified-name order. Each file name is the
document's fully qualified name with `::` replaced by `-`, any byte outside ASCII letters,
digits and `_` escaped as `.XX` (uppercase hex), plus `.md`; so two documents that share a short
name in different packages (`Reports::Alpha::Summary` and `Reports::Beta::Summary`) get two
files. A stem that would name a Windows device (`CON`, `AUX`) is escaped, and a name too long for
a file system is cut to a fixed prefix plus `~` and a hash of the whole name. Two documents
whose files would meet on a case-insensitive file system (`Reports::Summary` and
`Reports::SUMMARY`) are both written under that tagged `~hash` form, as `-render-all` does, so
the set never puts two documents in one file. The names are deterministic, so cross-document
references (see [the authoring chapter](../manual/authoring.md)) resolve as relative links between
the written files — to the tagged name where one was needed — and repeated runs write identical
bytes.

```bash
sysml model.sysml -render-documents rendered
```

The directory is created if needed; written paths go to stderr and stdout stays empty. A model
that declares no documents or does not analyse cleanly stops the run with status 2 before anything
is written. Once the set is being rendered, each document is compiled and evaluated on its own:
one that fails — a query whose column has no value for a row, a diagram past a form's limit — does
not stop the others. The run writes every document that rendered, writes in place of each one
that did not a page carrying its title, **This document could not be rendered.** and the error, so
links to it from other pages resolve to that explanation rather than dangling (a link into one of
its blocks lands on a line naming that block, under the anchor the link expects), and then reports
each failure on stderr as `document <qualified name> could not be rendered: <reason>` and exits
with status 3 (see [Exit status](#exit-status)). `-render-documents` cannot be combined with
`-render-document`, `-render`, `-render-all`, `-o`, `-convert`, a query flag, or a check flag
other than `-instantiate` (see [Rendering a document over objects](#rendering-a-document-over-objects)).
Rendering a single document with `-render-document` still succeeds when it has cross-document
references: the links point at the file names the set would give the targets and dangle until
those documents are rendered into the same directory.

A document named by its short name alone when the model declares more than one of that name is
ambiguous, and the error names every candidate so one can be copied:

```bash
$ sysml model.sysml -render-document Summary
sysml: symbol "Summary" is ambiguous: Reports::Alpha::Summary, Reports::Beta::Summary (use a qualified name)
```

`-render-document` takes as many model files as the document needs, loaded as one model, so a
document can query elements declared in sibling files:

```bash
sysml model/*.sysml -render-document Reports::MassReport -o report.md
```

## Rendering a document over objects

A document's queries read the model — the elements and what they declare. With `-instantiate`,
the one check flag a render run takes, they read the **objects** the run holds as well: each
`-instantiate <name>` creates its object first, as it does before a check, and the document is
then rendered over a session holding them. A query parameter the document binds to a usage's name
(`in root = car;`) binds the object the run holds under that name while it holds one, and the
element otherwise, so one document renders the declared model in one run and the objects in the
next; `Objects(type = "<type>")` enumerates every object held that is of the type. Over an
object, `OwnedElements`, `Descendants` and `Ancestors` walk the objects it holds and is held by,
`WhereType` tests its types, and `WhereFeature`, `Project` and `OrderBy` read the values it holds
now. See [Objects the session holds](../manual/query-cookbook.md#objects-the-session-holds).

```bash
sysml model.sysml -instantiate Garage::car -render-document Reports::CarReport -o report.md
```

The instantiation report goes to stderr, the document to stdout or `-o`, in every `-doc-form`.
An object renders by its path from the object it was bound through: a row's `name` is
`wheels[2]` for the second wheel of a collection, its `qualifiedName` the whole path
(`car.wheels[2]`), and an object-valued cell (a part's `engine`) is the path of the object held.
In HTML each row or list item over an object carries `data-object="#<id>"`, the id the
instantiation report printed, beside the `data-element` and `data-element-kind` of the usage the
object stands for, and an object-valued value is a `span.sysml-object`. An object that could not
be materialized stops the run with status 2 and the materialization errors; a render run still
takes no other check flag (`-validate`, `-constraint`, `-satisfy`, …): the verdicts about the
objects are a run of their own, or a table of the document itself.

A document lists what holds and what does not through `Verdicts(source = <rows>)`, which runs
the check `-validate=<object>` runs over the object behind each row — the object the run holds
when the binding is one, the element's declared object otherwise — and answers one row per
assertion about it and the objects it holds. Each row is a verdict: it stands for the
constraint, requirement, `satisfy` or verification case checked (so `name` and `WhereType` read
the assertion) and carries `path` (the object checked, `car.wheels[2]`), `kind`, `verdict`
(`holds`, `violated`, `undecided`), `condition`, `reason` and `verification`, which `Project`,
`WhereFeature` and `OrderBy` read. A verdict cell renders as `<assertion> on <path>: <verdict>`
in Markdown and PDF; in HTML it is a `span.sysml-verdict` carrying `data-verdict`, `data-path`
and, over a held object, `data-object`. See
[Which constraints and requirements hold](../manual/query-cookbook.md#which-constraints-and-requirements-hold).

```bash
sysml model.sysml -instantiate Garage::car -run-query "Reports::Violated root=car"
sysml model.sysml -instantiate Garage::car -render-document Reports::CarChecks -o checks.md
```

## Rendering a document as HTML

`-render-document <name> -doc-form html` writes the document as HTML rendered from the compiled
document tree itself, not by converting the Markdown: the model facts Markdown cannot carry survive
into the markup, so a stylesheet, a static-site generator, an accessibility tool or a downstream
processor can address them.

```bash
sysml model.sysml -render-document Reports::MassReport -doc-form html -o report.html
sysml model.sysml -render-documents site -doc-form html
sysml model.sysml -render-document Reports::MassReport -doc-form html \
    -doc-title-page -doc-toc -doc-number-sections -html-css theme.css -o report.html
```

The structure is ordinary semantic HTML — `<article>`, nested `<section>` whose heading levels
follow the nesting, `<p>`, `<table>` with `<caption>`, `<thead>` and `<th scope="col">`,
`<ul>`/`<ol>`, `<dl>` with `<dt>`/`<dd>`, `<figure>` with `<figcaption>`, `<nav>` for the
contents, and `<em>`, `<strong>`, `<code>`, `<a>` inline. Styling hooks are a small `sysml-` class
vocabulary (`sysml-document`, `sysml-section`, `sysml-table`, `sysml-row`, `sysml-cell`,
`sysml-value`, `sysml-list`, `sysml-item`, `sysml-definitions`, `sysml-entry`, `sysml-term`,
`sysml-description`, `sysml-diagram`, `sysml-caption`, `sysml-link`, `sysml-ref` and their kin),
and the model facts ride alongside on `data-` attributes: the content kind and name, the query
behind a table, list or definitions block, the group-by column, each row's, item's or entry's
selected element and its element kind
(`partUsage`, `requirementDef`, …), each cell's projected column and value kind, and a diagram's
view, kind and flow direction. Identifiers are anchors only, matching the Markdown anchors, so a
`Ref` resolves within a page and across a rendered set.

Diagram blocks embed their Mermaid source in `<pre class="mermaid">`, which a page that loads
Mermaid renders as a diagram and any other page shows as source. By default the output loads
nothing over the network, runs no JavaScript of its own, and is byte-identical between runs.
`-html-mermaid cdn` adds one `<script>` before `</body>` that loads a pinned Mermaid release from
jsDelivr so a browser with network access draws the diagrams; `-html-mermaid <url>` loads the
script from a URL of your own instead, such as a copy served beside the pages. A second
`<script>` configures Mermaid to draw every chart on the page whatever its size: Mermaid's
default text and edge limits refuse a large diagram of a large model. The page still
carries only the source, so it degrades to source wherever the script cannot load. The option
does not combine with `-html-fragment`: a fragment has no page shell to hold the script, so the
embedding page loads Mermaid itself.

Formulas follow the same rule. A math span is a `<span class="sysml-math">` and a `Formula` block a
`<figure class="sysml-formula">`, each holding its LaTeX between MathJax's `\(…\)` or `\[…\]`
delimiters; `-html-math cdn` adds one `<script>` loading a pinned MathJax release from jsDelivr,
configured to typeset `.sysml-math` elements alone, and `-html-math <url>` loads the script from a
URL of your own. Without the option the page shows the LaTeX source, and the option does not
combine with `-html-fragment`.

### Styling the HTML

The default stylesheet is inlined in a standalone page and declared in a cascade layer:

```css
@layer opensysml;
@layer opensysml { /* the defaults */ }
```

Your own CSS is unlayered, so it wins on cascade origin rather than specificity — overriding a
default needs neither `!important` nor a matching selector. Every default value comes from a
`--sysml-*` custom property on `.sysml-document`, so retheming can be a handful of properties, and
the renderer emits no `style` attributes to compete with. `-html-theme acm|ieee|modern|nasa|print|report`
layers a bundled theme over the default sheet, in the same layer, so your CSS still wins over both;
`nasa`, `ieee` and `acm` follow the NASA STI report series, IEEE Transactions and ACM `acmart`
manuscript conventions (see [the manual](../manual/outputs.md#html) for what each sets).
`-html-default-css` writes that sheet to copy from (the theme's whole sheet with `-html-theme`),
`-html-css` adds sheets after it (a file is inlined in a single page and written beside a set's pages, a URL is linked), and
`-html-no-default-css` drops it entirely. A `-render-documents` set writes one shared
`sysml-document.css` that every page links, so the styling is edited in one place, and
`-html-fragment` writes the `<article>` alone, with no page shell and no stylesheet, for embedding
in a page that brings its own.

## Rendering a document as PDF

`-render-document <name> -doc-form pdf -o report.pdf` renders the document tree to PDF. The
conversion never runs inside the `sysml` binary: it drives an external converter as a subprocess,
chosen with `-pdf-engine`, so the binary links no PDF renderer and Markdown output needs none of
these tools. An engine reading HTML is handed the page `-doc-form html` writes, with its diagrams
drawn and formulas typeset and a print stylesheet layered over the default sheet; `pandoc` is
handed the Markdown `-doc-form markdown` writes, with a filter marking the artwork up on pandoc's
own syntax tree.

```bash
sysml model.sysml -render-document Reports::MassReport -doc-form pdf -o report.pdf
sysml model.sysml -render-document Reports::MassReport -doc-form pdf \
    -pdf-engine pandoc -doc-title-page -doc-toc -doc-number-sections -o report.pdf
```

The engines. Each is found on `PATH` by its default name unless an environment variable points
at a specific executable:

| Engine | Tools it drives | Override |
|--------|-----------------|----------|
| `weasyprint` (default) | `weasyprint`, an HTML-to-PDF paged-media engine reading the HTML page | `OPENSYSML_WEASYPRINT` |
| `pandoc` | `pandoc` reading the Markdown itself, with WeasyPrint as its PDF engine | `OPENSYSML_PANDOC` (and `OPENSYSML_WEASYPRINT`) |
| `prince` | `prince`, a commercial HTML-to-PDF engine reading the HTML page | `OPENSYSML_PRINCE` |

The title page, table of contents and section numbering belong to this output step alone. They
are flags of the run, never attributes of the document model, so the same document renders to
Markdown unchanged.

A PDF from an HTML-reading engine is styled as an HTML page is: the print stylesheet — page size
and margins, the page-number footer, print faces, page breaks kept out of tables and figures — is
declared in a cascade layer `opensysml-print` after the default sheet's `opensysml` layer, and a
theme's print companion, when the theme carries one, in a layer `opensysml-print-theme` after
that, so the sheets cascade in the order

```text
theme (opensysml) < print sheet (opensysml-print) < theme's print part (opensysml-print-theme) < your -html-css, unlayered
```

All draw their values from the same `--sysml-*` tokens and write no `style` attributes, so
`-html-theme` rethemes a PDF down to its page size, margins, faces, body size, heading scale and
page-number footer, `-html-css` sheets apply unlayered after every layer and win on cascade
origin, and `-html-no-default-css` leaves every bundled layer out so only your sheets (their
`@page` rules included) style the PDF. Without a theme, the print sheet names Times, Arial and
Courier first, then their metric-compatible free equivalents (Liberation, Nimbus), then the
generic family. A sheet's relative `url()` and `@import` references resolve against
the PDF's directory, as a page's resolve against the page's, so a font or image beside the
`-o` path is found under every engine. `pandoc` writes its own HTML, so it refuses `-html-theme`
and `-html-no-default-css` with an `unsupported-option` error naming an engine that reads HTML,
and attaches `-html-css` sheets in its page after its own. `-html-fragment`, `-html-mermaid` and
`-html-math` shape a browser page and are refused with `-doc-form pdf`.

Diagram blocks are pre-rendered to SVG with [mermaid-cli](https://github.com/mermaid-js/mermaid-cli)
(`mmdc`; override with `OPENSYSML_MMDC`. `OPENSYSML_MMDC_PUPPETEER` names a puppeteer configuration
file for a browser that needs launch flags, such as `--no-sandbox` in a container). A document
without Mermaid diagrams needs no diagram tool. Under `-diagram-form dot` the diagrams are drawn
by Graphviz (`dot`; override with `OPENSYSML_DOT`), as SVG under the layout engine each block's
`// layout:` header names, so a positioned view is drawn where the model put it; under
`-diagram-form plantuml` by the PlantUML jar `OPENSYSML_PLANTUML_JAR` names, run by `java`
(override with `OPENSYSML_JAVA`) as `java -jar <jar> -tsvg -pipe`; under `-diagram-form d2` by
the `d2` executable (override with `OPENSYSML_D2`) as `d2 --layout=dagre --pad=16 <block>.d2
<block>.svg`, its connection-label masks moved under `<defs>` so WeasyPrint applies rather than
draws them. All three are optional where
`mmdc` is required: a missing Graphviz, jar, Java or `d2` keeps each diagram's source in the PDF under
a notice naming the variable to set, and the render succeeds; a tool that is present and fails
is a typed `tool-failed` error carrying its output.

Formulas — math spans and `Formula` blocks, wherever the document carries them — are typeset with
[KaTeX](https://katex.org)'s command line (`katex`; override with `OPENSYSML_KATEX`, and name its
stylesheet with `OPENSYSML_KATEX_CSS` when it is not installed beside the command), whose HTML and
fonts every engine embeds, so the PDF shows typeset mathematics rather than LaTeX. A document
without formulas needs no KaTeX; LaTeX KaTeX rejects fails the run with its parse error.

Inline runs keep their meaning in PDF: emphasis, strong and code styling, links, and `Ref`
cross-references as clickable internal links to their targets' invisible anchors, in every engine
(`weasyprint` and `prince` through the HTML page, `pandoc` through the Markdown itself). A
grouped table's group key heads each group, and a caption is a `<caption>` or `<figcaption>` in
the HTML page; `pandoc` tells a caption from an emphasized paragraph by matching the paragraph
ahead of each table, diagram and formula block against the document's captions in order.

A PDF is a binary artifact, so `-doc-form pdf` requires `-o`. A missing tool stops the run with
status 2 and a message naming the tool, its override variable and the other engines; a converter
that fails reports its own output. `scripts/download-doc-pdf-toolchain.sh` installs pinned copies
of WeasyPrint, pandoc, mermaid-cli and KaTeX under `build/doc-pdf/` and prints the variables to export
(Prince is commercial and installed separately). Every tool runs with `SOURCE_DATE_EPOCH=0`, so
an engine that embeds a creation date embeds the same one every run, and the artifact is
reproducible for a given toolchain.

## Sweeping a parameter

`-sweep` runs the analysis case or calc named by `-analysis`/`-calc` once per value of a range,
and reports the runs as a table. Each run is the ordinary run that flag makes on its own, with the
swept parameter bound to that run's value and every other argument as written on the command line,
so nothing about how a case executes changes:

```bash
$ sysml -calc "Dyn::Speed(mass = 1000.0 [SI::kg])" \
    -sweep "power=1000.0 [SI::W]..3000.0 [SI::W]:1000.0 [SI::W]" model.sysml
sweep Dyn::Speed — 3 run(s)
power             | result           | time
------------------+------------------+--------
1000.0 [SI::W]    | 1.0 [SI::'m/s']  | 0.412ms
2000.0 [SI::W]    | 2.0 [SI::'m/s']  | 0.221ms
3000.0 [SI::W]    | 3.0 [SI::'m/s']  | 0.219ms
```

The columns are the swept parameters, the run's `return` or `out` values, the verdict of the
case's `objective` where it has one, the wall time of that run, and an `error` column present only
when a run failed. A failed run keeps its place in the table and numbers its typed error, which is
printed in full under the table — the table continues, and the check as a whole fails:

```bash
$ sysml -instantiate Sub::car -analysis "Dyn::DynamicsAnalysis(deltaT = 1.0 [SI::s]) Sub::car" \
    -sweep "initialSpeed=0.0 [SI::'m/s']..1.0 [SI::'m/s']:1.0 [SI::'m/s']" model.sysml subject.sysml
sweep Dyn::DynamicsAnalysis — 2 run(s)
initialSpeed    | accelerationProfile | time    | error
----------------+---------------------+---------+------
0.0 [SI::'m/s'] |                     | 0.617ms | 1
1.0 [SI::'m/s'] | [1.0 …, 0.5 …]      | 0.469ms |
error 1: analysis Dyn::DynamicsAnalysis: … calc Dyn::Acceleration: division by zero
```

**Rows.** Each row is a run in a context of its own: the `-instantiate`d subject is instantiated
afresh for it and the arguments, evaluated once, are carried in — one naming an `-instantiate`d
object binds the row's own — so a case that writes a feature of its subject writes its own row's
object and no row sees another's. Rows run [`-jobs`](#running-in-parallel) at a time and the table
is in range order whatever order they finish in; the `time` column is each row's own wall time. An
`-instantiate`d subject whose type exhibits or performs a behavior sweeps as any other: its
execution, fresh from `-instantiate`, is as its start left it, and each row's subject starts so.

**Ranges.** `<from>`, `<to>` and `<step>` carry the literal syntax an argument carries, units
included; a quantity range's endpoints and step must be compatible, and the values are converted
to the unit `<from>` is written in. `<to>` is included when the step lands on it. A range between
whole numbers with no `:<step>` steps by one, up or down as the endpoints direct; a range with a
fractional endpoint and no step is refused, because no step is the obviously intended one. A range
read as reals takes an Integer endpoint or step only where a Real holds it without rounding, and
steps only where the reals tell its rows apart, so a range no two rows of which would differ is
refused rather than run. A step
of zero, a step whose sign never reaches `<to>`, an endpoint that is no number or is not finite, a
parameter the case or calc does not declare, a case's subject — which an `-instantiate`d object
binds, not a range — a parameter the arguments already bind, by name or by holding the position it
is bound from, and a `-sweep`/`-samples` without an `-analysis` or `-calc` are each refused with
status 2 before any run is made.

**Types.** The values a range produces are typed by the parameter it sweeps, not by how its
endpoints are spelled. A `Real` or `Rational` parameter swept over `1..4:1` is bound to the reals
`1.0`, `2.0`, `3.0`, `4.0`, and the table shows them so; an `Integer`, `Natural` or `Positive`
parameter swept over `1.0..3.0:1.0` is bound to the Integers `1`, `2`, `3`, and an endpoint or
step of it that is no Integer (`1.0..3.0:0.5`, `1.5..3`) — or below what a `Natural` or
`Positive` holds — is refused naming the parameter and its type, before any run, rather than
failing row by row. An `attribute def` specializing a scalar takes that scalar's values. A
quantity-typed parameter (`ISQ::LengthValue`) is typed through its `num`: the library declares
`Number`, which Integers and reals both are, so its magnitudes are read as written, while a
quantity redefining `num : Integer` takes Integers, one redefining it `Natural` or `Positive`
refuses a magnitude below what that holds, and one whose `num` holds no number refuses the range;
the range's unit is the one `<from>` carries, not one the parameter names. A `Number`-typed
parameter, and one declaring no type, take the range as written — Integers between Integer
literals, reals otherwise — and the table notes an untyped one under its rows. A range over a
`Boolean`, `String`, enumeration or non-scalar parameter is refused naming that type.

**Order.** Rows come out in the order the ranges are written: the first `-sweep` flag varies
slowest, the last fastest, each range from `<from>` towards `<to>`. Two runs of one plan produce
the same rows in the same order.

**Samples.** `-samples <n> -seed <s>` draws `n` values for each range instead of running every
value of it, uniformly over `[<from>, <to>]` for a parameter taking Integers and `[<from>, <to>)`
for one taking reals, in draw order — the parameter's type decides, so an `Integer` parameter
sampled over `1.0..4.0` draws the Integers 1 to 4 inclusive and a `Real` parameter sampled over
`1..4` draws reals in `[1, 4)`. A sampled range needs no step, and stating one is refused.
Sampling is uniform because the bundled standard library states no probability distribution: a
range written as a named distribution (`n=normal(1.0, 0.2)`) is refused naming what is missing,
rather than approximated. The generator is `math/rand/v2`'s `PCG` seeded from `<s>`, so the same
seed draws the same table on every platform; `-seed` is required with `-samples` (there is no
wall-clock default) and is echoed in the table header:

```bash
$ sysml -calc "Dyn::Speed(mass = 1000.0 [SI::kg])" \
    -sweep "power=0.0 [SI::W]..3000.0 [SI::W]" -samples 3 -seed 42 model.sysml
samples Dyn::Speed — 3 run(s), seed 42
```

**Budget.** A plan is bounded by `OPENSYSML_MAX_SWEEP_RUNS` (default 1000, see
[Environment variables](environment.md)) and one asking for more runs than that is refused with
the count it asks for, rather than started.

With `-json` the runs are the `rows` array of the check they belong to, inside the same document
`-json` prints without them (`null` where the check made no sweep):

```json
{"checks": [{"kind": "calc", "subject": "Dyn::Speed", "status": "passes",
  "rows": [{"inputs": [{"name": "power", "value": "1000.0 [SI::W]"}],
            "outputs": [{"name": "result", "value": "1.0 [SI::'m/s']"}],
            "verdicts": [], "milliseconds": 0.412, "error": ""}]}]}
```

A row of a [trade study](#trade-studies) carries in addition the `evaluations` the run made, as
the check itself does.

The REPL runs the same tables through [`%sweep` and `%samples`](repl-commands.md), and a service
client through the [`RunSweep` RPC](api.md).

## Running an action many times

A model that states its own odds — a decision whose successions carry
`@Probability { p = … }`, a duration or a value drawn by `uniform`, `uniformInteger`,
`triangular` or `normal` from the `RandomFunctions` library (see
[When a model states its own odds](../guide/06-behavior.md#when-a-model-states-its-own-odds)) —
is a question about a distribution. `-runs <n>` with `-seed <s>` runs the one `-action` to
completion `n` times, each run on a fresh context whose model seed is derived from `<s>` and the
run's number, so run 3 of seed 7 is the same run on every platform and can be made alone with
that run's seed. The table has one row per run, numbered, with each `-observe` feature of the
action and `clock`, the simulation time the run completed at; without `-observe` every feature
the action holds and the clock are tabled. A part or item the action holds exactly one of is tabled
through its attributes (`target.total`), so an action that performs a behavior on an object it
declares reports what the object came to. Below the table each numeric observable is summarised
over the runs that completed — minimum, mean, maximum, the nearest-rank p50 and p90, and a
histogram — and a non-numeric one is counted by value:

```bash
$ sysml -action MC::route -runs 8 -seed 7 -observe taken -observe clock mc.sysml
✓ package MC
runs MC::route — 8 run(s), seed 7
run | taken | clock                  | time
----+-------+------------------------+--------
1   | 1     | 45.771104597451966 [s] | 5.056ms
2   | 1     | 18.029229676573745 [s] | 6.089ms
…
taken: 8 run(s), min 1, mean 1.25, max 2, p50 1, p90 2
  1 ###############      6
  2 #####                2
clock: 8 run(s), min 18.029229676573745 [s], mean 43.490366063934395 [s], max 75.88725335563454 [s], p50 35.38279454977086 [s], p90 75.88725335563454 [s]
  18.03..25.26 [s] ###                  1
  …
  standing: table (observed: 8 rows)
```

The runs are the rows of a [sweep](#sweeping-a-parameter) plan with no range: they run `-jobs`
at a time, a run that fails is a numbered row with its error under the table, the plan is
bounded by `OPENSYSML_MAX_SWEEP_RUNS`, and with `-json` they are the check's `rows`, each run's
number its one input, `run`. `-schedule` is the second, independent knob: it resolves the
concurrency choices — which carry no probability — in every run alike, and `replay:<file>`,
which is one run, is refused with `-runs`. `-runs` needs exactly one `-action` and `-seed` —
unless `-draws` fixes the durations, below — and is refused with `-sweep`, `-samples`,
`-advance`, `-state`, `-check-property`, `-check-diverge` or `-check-input`.

**Draw policy.** `-draws <policy>` is the third knob: how every run resolves the draws of
`RandomFunctions`. `random`, the default, draws each `uniform`, `uniformInteger`, `triangular`
or `normal` call from the seed; `min`, `max` and `average` resolve each call to the least,
greatest or mean value of its distribution instead, `min` and `max` reading a bounded call's interval
closed at both ends — `uniform(2.0, 3.0)` is `2.0`, `3.0` or `2.5` (its `hi` is the bound no random draw
reaches, as a v1 duration interval's tool reads it),
`uniformInteger(1, 6)` is `1`, `6` or `4` (the midpoint, a half rounded toward `hi`), `triangular(1.0, 2.0, 6.0)` is `1.0`, `6.0` or its
mean `3.0`, `normal(m, s)` is `m` under `average` and, with `s > 0`, has no least or greatest value, so a run
that calls it under `min` or `max` stops with a typed error naming the call; `normal(m, 0)` draws
nothing but `m`, so every policy resolves it to `m`. A run whose only
randomness is its durations is therefore deterministic under a fixed policy and needs no seed:
`-runs <n> -draws max` without `-seed` runs `n` times, and every row of an action with no weighted
decision is the same. Weighted decisions are not durations — they draw from `-seed` under every
policy, and unseeded take their most probable branch (the first written, on a tie) — so a
configuration migrated from a tool whose `max` mode still randomizes its decisions is run as
`-draws max -seed <s>`. The policy is recorded in every witness the checker writes, as a
`draws by <policy>` line ahead of its draws (a random run's witness carries no such line, so
one written before reads as before; a witness naming a policy twice, the same or another, is
refused), and `-schedule replay:<file>` runs under the recorded
policy whatever `-draws` says, refusing a recorded draw the policy could not have made; a
witness naming a fixed policy and recording no draw leaves them to it, each call resolving
to the policy's point as the run did, while one recording some but not all is refused. A
`-draws` spelling that is none of the four is refused before anything runs.

**Clock step.** `-clock-step <seconds>` is the fourth knob: the step the clock of every run
ticks by. A simulation tool's fixed-step clock observes the run at its ticks alone, so a wait
ending between two ticks is noticed at the later one: under `-clock-step 1` a wait of `2.3 [s]`
set at `t=0` comes due at `t=3.0`, one of `2.0 [s]` at `t=2.0`, and an `accept at` an instant
off the grid at the first tick after it. The step is read when the wait is set, so a wait
queued before the step changed keeps the instant it was given. `0`, the default, is a
continuous clock, on which every wait comes due exactly when it ends; a step that is no finite,
non-negative number is refused before anything runs. The step is recorded in every witness the
checker writes for a stepped run, as a `clock steps by <seconds>` line after the draw policy
and ahead of the draws (a continuous run's witness carries no such line, so one written before
reads as before; a line naming `0`, a negative step, or a step twice is refused), and
`-schedule replay:<file>` runs on the recorded clock whatever `-clock-step` says. A configuration
migrated from a tool whose `startTime` set its clock going carries the tool's `stepSize` as its
own step, which `-compare-results` runs it under; see below.

**A Monte Carlo analysis case.** `-runs <n>` also runs the one `-analysis` that specializes
`Simulation::MonteCarlo`, the OpenSysML library's analysis of repeated runs (the form a SysML v1
migration gives a simulation tool's Monte Carlo pattern; see
[Monte Carlo analyses](sysml-v1-migration.md#monte-carlo-analyses)). Each run performs the
case's steps on a fresh object of its subject, seeded as an action's run is, and reads the value
the case binds as `observed`; the table has one row per run with that value and its distribution
beneath, and then the case is concluded once over the sample: `runs`, `mean`, `deviation` (the
sample standard deviation, none under two runs) and `outOfSpec` (the runs in which a check of
the case did not hold) are bound and the case's own outputs evaluated over them, a failed run
failing the table. A check any run decides on its own — one of `observed`, say, or of `observed`
and a statistic both — is a check of the runs: once the sample is in, each run's is settled over
it and tabled in the run's row, and the runs it did not hold in are counted as `outOfSpec`, whichever
run came last; a check every run leaves to the sample, one of `mean` or another statistic alone,
is decided once at the conclusion and an unsatisfied one fails the verdict. A count of runs the
sweep budget does not allow is refused
before any run is made. An
`observed` that is a quantity is sampled by its magnitude in the first run's unit — a later run
in a commensurable unit is converted, one of another dimension refuses the sample — and `mean`
and `deviation` are quantities in that unit; the sample is of numbers or of quantities, never
both. The table stands whatever the sample: when every run failed, each run's row and error
are tabled and the case is reported unconcluded rather than refused as a sample of nothing, and
a run observing no number is refused naming the run and what it observed, under the table; a
failed run fails the case whatever comes of the sample, so only a table of completed runs is left
unresolved by a sample or a conclusion that cannot be made. The sample deviation of Reals is
scaled before it is squared, so a finite sample has a finite deviation however large. The runs
make their objects from their declarations, so a subject named by `#id` alone is refused, and
`-observe` belongs to an action's runs, not a case's. Run once, without `-runs`, such a case
leaves its statistics unbound, so a return of one of them is refused naming `-runs`.

```bash
$ sysml out.sysml -instantiate "'settling analysis'" \
    -analysis "'Settling Analysis Monte Carlo' 'settling analysis'" -runs 2 -seed 7
runs Settling Analysis Monte Carlo — 2 run(s), seed 7
run | observed           | time
----+--------------------+--------
1   | 2.4280365013180862 | 3.736ms
2   | 3.3645571860689465 | 3.492ms
observed: 2 run(s), min 2.4280365013180862, mean 2.8962968436935164, max 3.3645571860689465, p50 2.4280365013180862, p90 3.3645571860689465
  …
✓ 'Settling Analysis Monte Carlo' over 2 run(s)
  runs = 2
  mean = 2.8962968436935164
  deviation = 0.6622201269088022
  outOfSpec = 0
  Mean = 2.8962968436935164
  Deviation = 0.6622201269088022
  OutOfSpec = 0
```

```bash
$ sysml -action Sys::align -runs 3 -draws max -observe clock m.sysml
runs Sys::align — 3 run(s), no seed
run | clock    | time
----+----------+--------
1   | 90.2 [s] | 5.7ms
2   | 90.2 [s] | 5.8ms
3   | 90.2 [s] | 5.6ms
clock: 3 run(s), min 90.2 [s], mean 90.2 [s], max 90.2 [s], p50 90.2 [s], p90 90.2 [s]
```

`-seed` alone seeds the one run an invocation makes: `sysml -action MC::route -seed 7` draws the
model's values from `7` whatever `-schedule` shuffles the tokens with, so `-schedule declared
-seed 7` and `-schedule seed:3 -seed 7` make the same draws in two token orders. Without any
seed a run that must draw a value is refused —
`modeled randomness needs a seed: uniform(0.0, 10.0) draws a random value; seed the run, as
-seed <n> or %seed <n>, or schedule it under seed:<n>` — while a weighted decision takes its most
probable branch, so an unseeded run stays deterministic; `-schedule seed:<n>` with no `-seed`
draws the model's values from `n` too, on a stream of its own. Every draw is recorded in the
witness the checker writes, as `draw <call> = <value>` lines, and `-schedule replay:<file>`
consumes them instead of drawing again.

## Recording analysis runs

`-record-run` runs an analysis case as `-analysis` does — the same verdict lines
and the same bindings — and then writes the run into the model as elements of the
bundled `AnalysisRecords` library: a record definition named for the case
(`TimedRun` for `Demo::timed`) specializing `AnalysisRecords::AnalysisRun`, in a
`Records` package beside the case's enclosing package or the one `-record-into`
names, and one part per run carrying a redefinition of each input bound and
output produced, `caseName`, `kind` and `objective` — `iteration` on a sweep or
sample's records — a `ref` to the subject and
`@AnalysisRecords::RecordedRun` provenance metadata (`runAt`, `tool`, `command`,
`kind`). Verdicts a trade study or verification made become
`VerdictRecord`/`EvaluationRecord` parts under `verdicts`/`evaluations`.

```bash
$ sysml model.sysml -record-run "Demo::timed"
✓ Demo::timed
  x = [5.0]
  standing: value (observed: 1 run under reverse)
  recorded Records::timed_run1 (Records::TimedRun)
```

With `-sweep` the case runs once per row and one record per row is written
(`kind = "sweep"`); with `-runs <n>` and `-seed` a `Simulation::MonteCarlo` case
is sampled and each run recorded (`kind = "runs"`). Recording again of the same
case reuses the definition and numbers the parts on (`timed_run2`), including
after the model was saved and reloaded — the probe for the next number reads the
model. `-convert sysml` writes the session text the records joined, so
`-record-run ... -convert sysml -o saved.sysml` is how a recorded model is
saved; `-render-document` composes the same way, the records made before the
document's queries run. A run that fails, or a record submission that produces
diagnostics, records nothing and leaves the model untouched; the submission
re-checks the whole model, but only errors the records introduce refuse them —
errors the model had before the run are not counted against the records, and
a migrated SysML v1 model whose transitions declare `accept s3 : s3` parameters
re-checks as clean as it loaded. See
[Recording analysis runs](../manual/recording-analysis-runs.md).

## Refactoring the model

`-fix`, `-rename`, `-extract-definition` and `-inline-definition` rewrite the files named, in
place. Only the text a change needs is touched, so comments, blank lines and indentation
stay; `-dry-run` prints the change as a unified diff and writes nothing.

```bash
sysml model.sysml -fix                                   # apply the fixes analysis knows
sysml model.sysml -extract-definition Vehicle::engine    # a usage becomes a definition and its usage
sysml model.sysml -inline-definition Vehicle::Engine     # the inverse
sysml model.sysml users.sysml -rename Vehicle::Engine=Motor
```

`-fix` applies the fix of every diagnostic that has one to apply unprompted: the fix marked
preferred, or the only one the diagnostic has. These are the quick fixes an editor offers — a
misspelt name with one candidate, `require <condition>;` written as `require constraint { … }`,
the documentation stub of the `missing-doc` lint when that lint is enabled. Two fixes that touch
the same text are not applied together; the files are analyzed again after each round, up to
ten, until one fixes nothing, so a file that did not parse is analyzed further once it does.
Each fix is reported on standard error as `<file>:<line>:<column>: <message>: fixed (<fix>)`.
A `naming-convention` finding is not fixed by `-fix`, since its fix renames across files; use
`-rename`.

`-extract-definition <usage>` rewrites a usage declared by a kind keyword that has a definition
(`part`, `item`, `attribute`, `port`, `action`, `state`, `constraint`, `requirement`, `calc`
and the like) as a definition of that kind, in the same namespace, followed by the usage defined
by it. The definition takes the usage's types as its generals and its body, visibility included;
the usage keeps its name, multiplicity, subsettings, redefinitions and value:

```sysml
part engine : A [1] { attribute mass; }
```

becomes

```sysml
part def Engine :> A { attribute mass; }
part engine : Engine [1];
```

`-inline-definition <definition>` is the inverse, for a definition that exactly one usage of its
kind names, as its only type, and nothing else does.

The refactorings of one run are applied in the order given as one edit: all are written, or
none. The elements one run names are declared in one file; the references that follow
a rename may be in any file given. A file that was loaded only because a file given refers to
it is not rewritten: name it as well. Nor is a file in another format than the notation (Turtle,
API JSON, a notebook): convert it with `-convert sysml` first. Each is refused, with the reason on standard error and exit status 2, when

- a name anywhere in the files given would reach another element than it does, or none — a body
  member that redefines a feature the usage inherits through a subsetting, a new definition name
  that hides an imported one;
- the declaration is not one the refactoring rewrites: a usage with no kind keyword of its own
  (`ref x`, `perform action a`), a connector, a conjugated port type, an abstract definition;
- the rewritten model would have an error the original had not.

A usage's `doc` and metadata annotations are part of its body and move with it. The same
operations are the editor's code actions, the prompt's `%refactor` and the `extractDefinition`
and `inlineDefinition` operations of [`opensysml/applyModelEdit`](lsp.md).

`-fix`, `-rename`, `-extract-definition` and `-inline-definition` are a feature group of the
default build, which has every refactoring. The RE build ([`sysml_re`](wasm.md#building)),
the browser REPL included, has none, to stay within its download budget: it refuses the four
flags with exit 2, and its prompt has no `%refactor`. `-tags sysml_norewrite` leaves out this
group alone.

## Importing data

`-import` sets feature values from a table or JSON file — a spreadsheet export,
a simulation's results, a script's output — and `-convert sysml -o` writes the
model with the values in place:

```bash
$ sysml vehicle.sysml -import values.csv -convert sysml -o imported.sysml
✓ package Vehicle
✓ imported 3 values into 2 elements from values.csv
  Vehicle::car::count = 4
  Vehicle::car::supplier = "Acme, Inc."
  Vehicle::car::engine::mass = 180 [kg] (redefines Vehicle::Engine::mass)
wrote imported.sysml (sysml, 376 bytes)
```

A feature the element declares has its value replaced; one it inherits gets a
redefinition. The file is checked whole before anything changes — values are
read as the feature's type reads them and units must measure what the feature
does — and a file the model refuses imports nothing. `-import-dry-run` prints
the values without writing, and `-import-map` maps differently named columns
and nested JSON fields. See [Importing data into a model](../manual/importing-data.md).

## Comparing a migrated configuration with the tool's results

A SysML v1 model migrated from a simulation tool (see
[Run configurations](sysml-v1-migration.md#run-configurations)) carries the tool's run
configurations — each an `action def` performing the configured behavior on a `part target` of
the configured classifier, with the tool's `numberOfRuns` and `durationSimulationMode` as
`@Simulation::Configuration` metadata — and, in its result packages, the snapshots the tool
stored of each run. `-migrate sysml -migration-results <file>` writes both as a JSON sidecar:
one entry per configuration with its `name` (the qualified name of the generated `action def`,
which `-action` names), `runs`, `draws`, `clockStep` (the tool's internal clock's step in seconds, once its `startTime` set it going), `target`, `behavior`, `resultLocation`, the
`observables` its snapshots hold, one `snapshots` row per stored run with its numeric slot
values, and `notes` stating every slot left out and why (a value that is no number, a defining
feature the document does not hold, a feature two slots of one snapshot hold numbers for, a
result location holding no snapshot of the target's classifier); result locations that repeat
or nest index each snapshot once. The sidecar is read strictly: an unknown field, a missing `source` or
`configurations`, or malformed JSON is refused naming the file.

`-compare-results <file>` on the migrated model then runs every configuration the sidecar
indexes — or those `-action` names by id, qualified name or a simple name one alone bears (read as
the notation is, so `'Sub::Group'` is one name and `-action Sub::Group` or `-action "'Sub::Group'"`
selects it; a `::` inside its quotes is no qualification), an
`-action` no configuration bears (`no configuration is named Group 9`) or several do (`2
configurations are named Group 1 (…)`) failing the check on its own beside the ones compared — under its recorded
count, policy and clock step, or the `-runs`, `-draws`, `-clock-step` and `-seed` given, and tables the tool's and
OpenSysML's distributions side by side:

```bash
$ sysml tmt.sysml -compare-results tmt.results.json -seed 1 -runs 100 \
    -observe Time_Acq_Total=clock -action "'Acq Time Group0'"
compare Flows::'Acq Time Group0' — 13 stored run(s) in Flows::Results::'Group 0'; 100 run(s) by OpenSysML, draws random, seed 1
observable     | source            | runs | min      | mean     | p50      | p90       | max
---------------+-------------------+------+----------+----------+----------+-----------+----------
Time_Acq_Total | tool              | 13   | 13.25962 | 63.08494 | 80.228   | 105.8     | 119.3
               | OpenSysML (clock) | 100  | 3.16 [s] | 21.55 [s]| 19.90 [s]| 39.17 [s] | 78.75 [s]
               | difference        |      | -76.1%   | -65.8%   | -75.2%   | -63.0%    | -34.0%
note: the slot of MonteCarloAnalysis::Mean is defined outside the document in 13 snapshot(s), so it is not among the results
```

Each stored observable is read, by default, from the target's feature of the same name
(`target.Time_Acq_Total`); `-observe <observable>=<feature>` reads it from another feature of the
run — `clock` for the simulation time, when the tool's total is the elapsed time the migrated
behavior no longer writes itself — and `-observe <observable>` alone narrows the comparison to
that stored observable. The relative difference is `(OpenSysML − tool) / |tool|` per statistic,
`+0.0%` where both are zero and `+1 (of 0)` where only the tool's is; a stored observable the
run holds no value for, one whose value is no number, or one the completed runs produce in more
than one unit (a quantity in some, a bare number or another unit in others, which no one
distribution can pool) is a note under the table rather than a missing row. A configuration the
tool stored no snapshot of is run all the same, its table holding a `tool (no stored result to
compare)` row of zero runs over OpenSysML's statistics of the observable its analysis summarises,
or of every feature the runs produced a number for; one stating no `numberOfRuns` is run once, as
its tool runs it, under a note saying so (`-runs` makes more); one whose behavior was not migrated
is undecided naming it, with the sidecar's notes. A summarising snapshot another configuration's
repeats — the same name and the same statistics (count, mean and deviation), no observable both
hold a different number of — is noted under each as a likely copy naming the other configuration
and its result location, since a Monte Carlo does not come out alike twice, and compared all the
same. Summaries of one observable whose means lie more than three standard errors apart cannot
be of runs of one and the same model — the tool ran them under other values than the snapshots
record — so they are noted by name under the table, and the pooled mean they are compared by is
said to blend them. An observable a migrated Monte Carlo analysis def was written for
(the sidecar's `analysisCase` and `statistics`) is followed by a table of the case's
statistics — its declared returns first (`return Mean`), then the outputs of
`Simulation::MonteCarlo` the tool stored without a return (`out deviation`), the case computing
them all: the tool's `Mean` and `Deviation` pooled over its summaries, the
runs' by the same aggregation (the arithmetic mean, the sample standard deviation) and their
relative difference; `N` side by side, undifferenced, each side's count being its own choice;
`OutOfSpec` the tool's alone, noted as its own criterion, which no migrated check evaluates. A
summary that kept no deviation leaves the tool's `Deviation` blank with a note. A configuration whose tool ran it on a stepped
clock — a `startTime` set, so the tool's clock was going, its `stepSize` (`1.0` when unstated) the
step — is run under that step, named in the header as `clock step <seconds> s`; `-clock-step`
replaces it for every configuration, `-clock-step 0` running them all on a continuous clock. A run that fails is an `error:` line under the
table and fails the comparison (exit status `1`), as it fails a `-runs` table: the statistics
are of the completed runs only, so they are not passed off as the configuration's. The statistics
are nearest-rank on both sides,
so a single stored run has every statistic equal to its value. With `-json` each configuration is
one check of the report, `compare <name>`, whose `lines` are the table and the notes. The numbers
are what the two executions produced — nothing is scaled, filtered or tuned — so a behavior whose
bodies or guards are not migrated compares honestly short, and the configuration's `-runs`
override lets a tool's single stored run be set beside a hundred of OpenSysML's.

The configurations are compared one after another, each printed as soon as it is decided, and
their runs go `-jobs` at a time ([Running in parallel](#running-in-parallel)) over the one loaded
model: the parsed and resolved documents, their symbol index and the index of the model's `about`
metadata are shared read-only by every worker, each worker holding memo tables of its own, and a
run's objects and messages are released once its observables are read — its trace alone is kept
for `-trace`. What a comparison of a large migrated model holds at once is therefore the model,
the workers and the runs in flight, not every run made, so its memory grows with `-jobs` rather
than with `-runs` or the number of configurations. The default job count is bounded by the memory
available (see `-jobs`); set `-jobs` or `OPENSYSML_JOBS` lower on a machine the default still
strains, or run one configuration at a time with `-action`.

## Exploring every linearization

Where a behavior has [choice points](../guide/06-behavior.md) — several steppable tokens in one
step, several holding guards at a decision, several enabled transitions out of one state for one
event, several regions of one parallel state reacting to one event, two tokens writing one
feature in one step, two executors due at one instant of the clock — one run shows one
linearization.
`-schedule explore` runs them all: the first run records the alternative taken at each choice
point, and every later run replays a recorded prefix and takes an untried alternative at its end,
until no alternative is left untried or a budget is hit. The runs vary each choice point of the
first run once, earliest first, before any is varied twice, so an early choice is varied by the
second run however many choices follow it. Every run
starts from a fresh executor on the same loaded model: no object, message, clock, calc memo or
note of one run is seen by the next. Under `explore` an action step is one token advancing one
node, where the fixed policies move every steppable token once per step, so the tokens able to act
are picked among afresh after each move and every interleaving of the nodes the library leaves
unordered is a distinct linearization; a body's statements still run without interruption. The
policy applies to `-action`, `-state`, `-analysis` and `-calc` alike; a body with no choice point
explores in exactly one run. With `-advance`, every
`-action` and `-state` behavior named is started on one clock in each run and the clock advanced
once, as it is under any policy, so the order of executors due at one instant is explored like any
other choice point: several behaviors come to one *joint* outcome, each behavior's observables under
its name and what the object performed on holds under `this.` (`Demo::Beacon::blinking finalState =
"shining"; Demo::watcher.sawLit = true; this.lit = true`), and the witness names which executor
ran first (`t=5.0: state machine blinking of object #1 first of state machine blinking of object
#1, action watcher` — the `-instantiate`d beacon's machine, created first in each run, is listed
first); an action still waiting on the clock when the time
is up is the run's error, as it is undecided under one policy.

Runs that agree on what the harness compares — an action's outputs; a state machine's final state,
the states it visited and its context's values; an analysis case's outputs and verdicts — are one
*outcome*. The report is one row per distinct outcome, sorted by the outcome's rendering, with the
number of linearizations that reached it, its model-draw probability when one exists, and the
choice sequence of one witness run, then a status line. Scheduling choices have no probability,
so outcomes without a weighted model choice say `possible`. When weighted choices occur, each
outcome reports its minimum and maximum probability over schedulers; a range that collapses to
one value is exact. Random-function draws remain fixed by the model seed and are not enumerated,
so these probabilities are conditional on those draws:

```bash
$ sysml -schedule explore -action test::race three-writers.sysml
✓ package test
✓ explored test::race: 3 outcomes
outcome                                      | linearizations | probability | witness
---------------------------------------------+----------------+-------------+------------------------------------------------------------------
aRan = true; bRan = true; cRan = true; x = 1 | 2              | possible    | step 3: 3@b first of 2@a, 3@b, 4@c; step 4: 4@c first of 2@a, 4@c
aRan = true; bRan = true; cRan = true; x = 2 | 2              | possible    | step 3: 2@a first of 2@a, 3@b, 4@c; step 4: 4@c first of 3@b, 4@c
aRan = true; bRan = true; cRan = true; x = 3 | 2              | possible    | step 3: 2@a first of 2@a, 3@b, 4@c; step 4: 3@b first of 3@b, 4@c
complete (6 runs)
```

A root executor creation failure or a pure structural start-check failure before model behavior
runs means no schedule ran: exploration fails without producing an outcome. A run that fails in
an initial behavior or later — a guard that divides by zero on one path, say — is an outcome of
its own, rendered as `error: <message>`, not the end of the exploration; any runtime-error outcome
makes the verdict fail, even for incomplete exploration.
A witness of `no choice points`
marks the one outcome of a behavior with none. The rendering is canonical: the same model tables
the same rows in the same order every time. An object a run holds is spelled by its type and
feature values — `lead = test::Rover#1{id = 2}`, a repeat of the same object `#1` — never by the
id the run gave it, so two runs binding the same object are one outcome even when their ids differ,
and two runs binding different objects under one id are two.

**Budget.** `explore` alone runs at most 1024 runs and resolves at most 64 choice points per run;
`explore:runs=N`, `explore:depth=D` and `explore:runs=N,depth=D` (in either order) set them. `N`
is a decimal integer of at least 1 and `D` of at least 0. Hitting either budget is never silent:
the status line becomes `incomplete: <budget> budget <limit> hit after N runs` (naming both
budgets, `runs` then `depth`, when both were hit); only an incomplete exploration with a weighted
model choice adds `; probabilities are lower bounds` and prefixes numeric probability cells with
`≥`. The outcomes reached so far are still tabled, the check is reported `?` rather than `✓`, and
the exit status is `2` — the exploration could not answer
whether other outcomes exist. `explore:depth=0` therefore explores a behavior with a choice point in one
run and reports `incomplete: depth budget 0 hit after 1 runs`. A choice point met past `depth`
takes its first alternative in every run and is never varied, however many runs remain: a run of
more choice points than `depth` — the witness lists every one its run met — needs `depth` raised
to at least that many before more runs can help. Within `depth`, `runs` of one more than the
first run's choice points varies each of them at least once.

With `-trace`, the table and status come first and the trace of each outcome's witness run follows,
under `trace of outcome <n>'s witness (run <r>):`, so every `choice` line a witness took is
readable beside the row it produced; the other runs' traces are not printed, since a witness per
outcome is what distinguishes the outcomes and the full set would repeat every prefix once per
replay.

With `-json` the check carries the rows as `outcomes` — each with its `values`, `linearizations`,
optional exact `probability`, optional `probabilityRange` (`min`, `max`), `witness` (one choice
per entry, in run order) and, for a failed run, its `error` — and how the exploration ended as
`exploration` (`complete`, `runs`, `budgetsHit`, optional `failedLinearizations`,
`probabilitiesLowerBound`, `coverage`). `coverage` is what every run entered and took, not only
the witness of each outcome: `states[]` and `transitions[]`, each entry's `path` qualified by the
instance that ran the machine (`Cov::sys#1.m.run: s0 -> viaB`, so one definition instantiated
many times is told apart), its `declaration` (`Cov::M::run::s0 -> viaB`) and the number of
`runs` that did so. A transition's entry carries its own name and its trigger when it has them
(`idle -> busy (wake, event: accept Go)`), so two transitions between the same two states stay
apart. The text verdict prints the same after the table, as
`coverage over all runs: 5 states entered, 4 transitions taken` followed by one `state …` or
`transition …` line each:

```json
{
  "status": "unresolved",
  "exit": 2,
  "checks": [
    {
      "subject": "test::race",
      "status": "unresolved",
      "outcomes": [
        {
          "values": [
            { "name": "aRan", "value": "true" },
            { "name": "bRan", "value": "true" },
            { "name": "cRan", "value": "true" },
            { "name": "x", "value": "3" }
          ],
          "linearizations": 1,
          "witness": [
            "step 3: 2@a first of 2@a, 3@b, 4@c",
            "step 4: 3@b first of 2@a, 3@b, 4@c"
          ]
        }
      ],
      "exploration": {
        "complete": false,
        "runs": 1,
        "budgetsHit": ["runs"],
        "probabilitiesLowerBound": false,
        "coverage": { "states": [], "transitions": [] }
      }
    }
  ]
}
```

The REPL's `%schedule` refuses `explore`, since its `%action` and `%state` debuggers step one run
([`%schedule`](repl-commands.md)); a service client explores through the same `schedule` field
and reads the outcomes off the response ([API](api.md), [wire contract](wire-contract.md)).

### Objects an exploration runs on

Every explored run creates its objects afresh, so the object a `-state`, `-action` or `-analysis`
names is not one the session holds but a *recipe* each run follows. Three spellings name one:

- **A declaration** — a `part`/`item` usage or definition, as `-state "Fleet::Rover::modes
  Fleet::rover"`: each run instantiates it and runs the machine on that object.
- **A path from a declaration** into a part it holds — `<declaration>.<usage>[.<usage>…]`, with
  `[i]` on a multi-valued usage: `-state "Comms::Craft::modes Comms::pair.craft"`,
  `-analysis "Dyn::Analysis Fleet::fleet.rovers[2]"`. The run instantiates the declaration the path
  starts from, its parts and connectors with it, then walks the rest of the path inside that
  object exactly as `%state` walks `pair.craft` in the session's. The declaration is created **once
  per run** however many behaviors name paths under it, so `-state "Comms::Ground::listen
  Comms::pair.ground" -state "Comms::Craft::modes Comms::pair.craft"` runs both machines on the
  parts of one `pair` and the messages the pair's connector carries between them are what the
  exploration tables — the point of exploring an assembly rather than a part on its own.
- **An `-instantiate`d declaration**, given to every run: `-instantiate Comms::pair` makes each run
  create its own `pair` before its behaviors start. A machine or action named alone (`-state
  Comms::Ground::listen`, `-action Tank::Tank::fill`) then attaches to the performance the run's one
  object exhibiting or performing it already runs, so the outcome is that object's; several objects
  running it are refused by name, as `%state` refuses the session's. A path under the declaration
  (`Comms::pair.ground`) walks into the same object rather than creating another. A declaration
  `-instantiate`d twice gives each run two objects of it, as the session holds two: the name and a
  path from it denote the later, the earlier is the run's by id alone (`#3.ground`), and a machine
  named alone that both run is ambiguous between them.

The path is planned once, under the session's lock, before any run starts: an unknown usage
(`Comms::pair.tower`), an index on a usage of one value (`Comms::pair.ground[2]`) or a step through
a usage that holds a value for certain — a scalar, or a product or quotient where it is bound
(`:>> comp = base / s`) — are refused by name with nothing run. A usage typed by a coordinate frame,
a scale or a transformation, or by a type those specialize (`DataValue`), may hold an object the
path follows, as it does on a held object. What only a run can know — a part its recipe left
unbuilt, an index past what the run created, a value where such a usage could have held an object, a
member the object bound there lacks — is that run's error, an outcome of its own in the table. The
id the report prints (`#2`) and a path rooted at it (`#2.ground`) name an object of *this* session,
which no run sees, and are refused saying so: name the declaration instead. The prompt's
`%instantiate` likewise creates the session's object alone, which no run sees; only the CLI's
`-instantiate` is given to the runs. The same spellings name the performer and subject of a service
request ([wire contract](wire-contract.md)), and `-engine check`, `smt` and `all` plan their runs'
objects by the same rules, so a witness the checker writes for a machine on `Comms::pair.ground`
replays on it.

### Running in parallel

`-jobs <n>` (default `OPENSYSML_JOBS`, else one per CPU — fewer where the memory available at
startup leaves less than 512 MiB per worker, read on Linux from `MemAvailable` and the cgroup's
`memory.max`, and never fewer than one) lets `n` runs of one exploration go at once, each on a
worker of its own — a resolver and semantic model per worker over the one loaded model, so no run
sees another's memo or object. The prefixes explore discovers form a work queue
ordered as the sequential exploration would take them, and the report is assembled in that order:
the outcome table, each outcome's witness (the least prefix reaching it), the run count and the
budget hit are the ones `-jobs 1` reports, byte for byte, whatever `n` is. A `runs` budget is a
cut in that order — runs past it are discarded and charged to nothing. At most `n` runs beyond
the cut are ever started, so an exploration performs at most `runs + n` executions. A run that
fails is an outcome of the table, as it is under `-jobs 1`; no run is cancelled for it, because
the table is the answer to a question about every linearization. A count below one, or one
that is no integer, is refused before anything runs. `-engine all` consults its covering engines
on the same count, `n` at most at once with the count shared out among them. A sweep runs its
rows `n` at a time, each in a context of its own — the subject and arguments instantiated there,
so no row sees another's writes — and prints them in range order whatever order they finish in:
the rows, their outputs, verdicts, evaluations and errors are those of `-jobs 1`, only each row's
`time` (its own wall time) and the report's `workers`/`warming` varying with `n`.

With `-json` the check's `plan` carries `workers`, how many workers the plan built, and
`warming`, the milliseconds spent building them; the human-readable report does not print them.

The same count sets how many files of one load are parsed and validated at once. The files named
on the command line are parsed on `n` workers, indexed together once, and analysed on `n` workers,
each file as a document of its own; the diagnostics are those of `-jobs 1`, in command-line order,
whatever `n` is. A model split over several files therefore validates faster on more CPUs where a
single file does not; `docs/project/satellite-network-stress-test.md` records the measurements.

## Diagnostic codes

Every diagnostic carries the stable, kebab-case code of the rule that reported it, between the
severity and the message of the text line and as `code` under `-json`:

```text
model.sysml:4:18: error[unresolved]: unresolved reference: Whel — did you mean Wheel?
```

`-explain <code>` prints what a code means, how to resolve it and the clause or validation
constraint behind it, and needs no model; it is repeatable, and an unknown code is a usage
error (exit 2). Bare `-explain` lists every code with a one-line summary, grouped by the tier
that reports it. The [diagnostics reference](diagnostics.md#catalogue) is the same catalogue,
generated from the registry.

```bash
$ sysml -explain unresolved
$ sysml -explain
```

## The language reference

Three flags answer about the SysML v2 / KerML release itself rather than about a model, so a
run that gives one loads no file and a file argument is a usage error. They are the
`reference_releases`, `reference_lookup` and `reference_search` tools of
[`sysml-mcp`](sysml-mcp.md#runtime), for an environment that cannot run an MCP server, and read
the same release data.

```bash
$ sysml -reference-releases
release 2026-10 (metamodel 20250201, commit 82d26f18a72569263f1971e1156c0f5f100e0b05, bundled) of https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation
other releases: off; set OPENSYSML_REFERENCE_REMOTE=1 in the environment to fetch one by its tag

$ sysml -reference-lookup PartUsage              # a metaclass, its own and inherited properties
$ sysml -reference-lookup Feature::direction     # one property
$ sysml -reference-lookup FeatureDirectionKind   # an enumeration and its literals
$ sysml -reference-lookup ScalarValues::Real     # a library declaration: file, line, text
$ sysml -reference-search Parts::Part -reference-limit 2
```

A metaclass may be qualified by the reflective package that holds it (`SysML::PartUsage`,
`KerML::Feature`) and a library declaration by its short name. Every answer opens with the
release it was read from and links each source at that release's tag in the
[pilot implementation repository](https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation).
`-reference-search` writes at most `-reference-limit` hits (50 by default, 500 at most) and says
how many matched when it wrote fewer. `-reference-form json` writes the answer as one JSON
document instead, with the fields of the MCP tool's structured answer.

The bundled release is read from the binary with no network. `-reference-release <tag>` names
another (`2025-12`), which is answered only where `OPENSYSML_REFERENCE_REMOTE=1` is set: the
tag's archive is then downloaded once from GitHub (`codeload.github.com`) and cached under the
user cache directory (`sysml-ls/reference/<tag>`), as [the MCP tools](sysml-mcp.md#runtime)
describe. Unset, a release other than the bundled one is refused, and the message names the
variable. Models are analyzed against the bundled release whatever is fetched.

A reference question is refused beside `-help`, `-man` and `-check-trace` as beside any other
work: nothing is written to stdout, and the run exits 2.

The reference flags are a feature group of the default build. The RE build
([`sysml_re`](wasm.md#building)), the browser REPL included, leaves them and the bundled
reference out to stay within its download budget, and refuses them with exit 2;
`-tags sysml_noreference` leaves out this group alone.

A name the release does not hold, a release that is unavailable or could not be fetched, a
malformed question (two of the three flags at once, `-reference-limit` without
`-reference-search`, an unknown form), a file argument and any flag that is no part of a
reference question (`-version`, `-metamodel-table`, `-o`: a reference question is asked alone)
are all exit 2 with the reason on stderr and nothing on stdout. An answer that could not be
written to stdout is exit 2 as well.
The flags that measure a run (`-memstats`, `-cpuprofile`, `-memprofile`) ask for no other
work, so they may accompany a reference question.

## Analysis engines

Every check is a question put to an analysis engine, and every verdict line is followed by its
**standing**: the claim, the strength of the evidence behind it, and what earned that strength.

```bash
$ sysml -constraint Rover::MassBudget -constraint Rover::Overweight model.sysml
✓ package Rover
✓ Constraint Rover::MassBudget passed
  standing: holds (observed: 1 run under reverse)
✗ Constraint Rover::Overweight failed
  Assertion evaluated to false: 250.0 <= 200.0
  standing: violated (witnessed: 1 run under reverse)
```

The strengths, weakest first: *not covered* (no claim is made, and the standing says why —
the engine's refusal, a solver's `unknown`, a witness that did not replay), *observed* (one
execution, or an exploration that stopped at its budget), *witnessed* (an existential claim
exhibited by an execution the interpreter replayed — a violation, a satisfying assignment),
*bounded* (every case within a stated budget) and *proved* (every case). A universal claim states
what it ranges over — `holds (proved over schedules: 6 linearizations, inputs as written)` —
and a budget the engine reached is named in the standing and lowers the strength:
`outcomes (observed: 1 linearization, inputs as written, runs=1 (reached))`. A budget reached is
never a proof.

`-engines` tables the engines of the build, in name order, with the kind of each (`built-in`,
or the manifest entry kind that registered it), the protocol it is spoken by (`-` for one built
in, `object` for a tool, `stdio/1` for an external engine), the authority it carries (the
strongest strength it may claim for a universal answer), the question kinds it answers and its
status — `ready`, `ready (z3 at /usr/bin/z3)` for one whose process was found, or
`unavailable: <why>`:

```bash
$ sysml -engines
engine    kind      protocol  authority  answers                     status
check     built-in  -         bounded    outcomes, holds, sensitive  ready
explore   built-in  -         proved     outcomes                    ready
run       built-in  -         observed   evaluate                    ready
smt       built-in  -         proved     holds, sensitive            ready (z3 at /usr/bin/z3)
solve     built-in  -         proved     satisfiable, holds          ready (z3 at /usr/bin/z3)
sweep     built-in  -         observed   sweep                       ready
tool:fmi  tool      fmi/1     observed   compute                     unavailable: OPENSYSML_FMI_RUNNER is not set: the fmi engine runs an FMU's native code through the runner that variable names
```

Every tool the manifest directory `OPENSYSML_TOOLS` names adds a `tool:<name>` engine, listed
the same way with its executable's status (`tool:ModelCenter  tool  object  observed  compute
ready (ModelCenter 14.1 at /opt/modelcenter/bin/mc-batch)`); it answers the `compute` a
performance of an action — or an invocation of a `calc def` or calc usage — annotated
`ToolExecution` asks, and nothing else does, so a tool that
is unregistered or fails stops that performance or calculation rather than falling back to the body
([External tools](environment.md#external-tools)). Every engine the manifest directory
`OPENSYSML_ENGINES` names is listed under its own name, with the manifest's authority and
answers and the status its file can tell; a `policy`, `sampler` or `module` entry is listed as
`unavailable: … is not served in this build: …` naming the stage that serves it. After the
table, one line per manifest entry names its file and the command it runs, and `not admitted`
for an engine, since no engine is admitted by this build. Nothing is started:

```bash
$ OPENSYSML_ENGINES=/etc/opensysml/engines sysml -engines
engine       kind      protocol  authority    answers                     status
check        built-in  -         bounded      outcomes, holds, sensitive  ready
explore      built-in  -         proved       outcomes                    ready
priority     policy    stdio/1   not covered                              unavailable: policy "priority" is not served in this build: scheduling policies are the strategies stage
run          built-in  -         observed     evaluate                    ready
smt          built-in  -         proved       holds, sensitive            ready (z3 at /usr/bin/z3)
solve        built-in  -         proved       satisfiable, holds          ready (z3 at /usr/bin/z3)
spin-bridge  engine    stdio/1   bounded      holds, outcomes             ready (spin-bridge 1.4.0 at /opt/spin-bridge/bin/spin-bridge)
sweep        built-in  -         observed     sweep                       ready
tool:fmi     tool      fmi/1     observed     compute                     unavailable: OPENSYSML_FMI_RUNNER is not set: the fmi engine runs an FMU's native code through the runner that variable names
priority 0.3: policy from /etc/opensysml/engines/priority.json, runs /opt/priority/bin/priority-policy
spin-bridge 1.4.0: engine from /etc/opensysml/engines/spin-bridge.json, runs /opt/spin-bridge/bin/spin-bridge, not admitted
```

`-engines -probe` also starts each external engine once, asks it to `describe` itself, checks
the answer against the manifest field by field and ends it; the status becomes `ready (…;
describe agrees)` or names the first disagreement (`engine "spin-bridge" describes its version
as "1.5.0"; the manifest says "1.4.0"`), a process that does not start or answer in
`OPENSYSML_TOOL_TIMEOUT` being reported as such. The manifest, the protocol, what an external
answer is worth and every way one fails are on [External engines](external-engines.md).

`-engine` selects. `auto`, the default, is the dispatch every check has always had: the engine
of highest authority that covers the question answers it, and one that refuses or answers *not
covered* is passed over for the next, each kept in the plan with its reason. `-engine <name>`
puts the question to that engine alone, and its refusal is the verdict — nothing answers in its
place, so `-engine explore -constraint C` reports the constraint as not evaluated with
`explore does not answer evaluate questions` and exits 2:

```bash
$ sysml -engine explore -constraint Rover::MassBudget model.sysml
✓ package Rover
? Constraint Rover::MassBudget could not be evaluated
  Error: explore does not answer evaluate questions
  standing: not covered (explore refused: explore does not answer evaluate questions)
```

`-engine explore -action <name>` explores every linearization exactly as `-schedule explore`
does, and a budget spelled on `-schedule explore:runs=N,depth=D` bounds it. `-engine
spin-bridge -action <name>` puts the action to that external engine alone, and its answer
stands at the strength the interpreter's replay of its witness earns, never at the one it
claimed ([External engines](external-engines.md#the-standing-of-an-answer)); under
`auto` an external engine is reached only once every built-in engine has refused or answered
*not covered*, whatever authority its manifest declares. `-engine all` puts the question to
every engine that covers it, one after another in name order, and composes what they answered: a witnessed violation stands over any universal claim, agreeing universal claims
stand at the strongest strength any of them earned (never promoted past it), differing
observed values become a witnessed sensitivity, and a universal claim an execution refutes is a
**disagreement** — the witness stands, the refuted result is demoted to *not covered* with the
disagreement as its reason, and the plan records both. The standing under `all` lists each
engine's part after the composed result:

```
  standing: holds (observed: 1 run under reverse); all: run holds (observed)
```

An engine `all` stopped before it answered — the plan's deadline was met — is kept in the plan
as cancelled with the bound it reached, and the composed result is what the engines that
finished earned. A name no engine is registered under is refused before anything runs:

```bash
$ sysml -engine bogus -constraint Rover::MassBudget model.sysml
invalid value "bogus" for flag -engine: analysis: no engine named "bogus"; the engines are check, explore, run, smt, solve, sweep, tool:fmi, or auto, or all
```

With `-json` each check carries how it was answered beside the fields it always carried. `plan`
holds the selection (`engine`: `auto`, `all` or the name), the composed `standing`, one `steps[]`
entry per engine consulted — its `engine` and `status` (`answered`, `refused`, `failed`,
`cancelled`), the `detail` of a refusal or fault, the `bounds` a cancelled engine reached — and
the `disagreements[]` the composition under `all` resolved (`stands`, `demoted`, the demoted
`claim` and `strength`, `reason`). `results[]` holds one entry per engine that answered:
`engine`, `claim`, `strength`, `bounds` (every bound the engine took, each with `name`, `limit`
and whether it was `reached`), `witness` (the replayable execution behind a witnessed claim —
its `schedule`, its `choices` and, when the run drew modeled randomness, its `draws` — or
`null`), the `reason` of a result claiming nothing, and its
`standing`. The verdict's `lines` end with the standing line. `results` is `[]` when no engine
answered (every one refused), and a check decided before any engine was asked — a subject that
did not resolve — carries neither key.

```json
{"checks": [{"subject": "Rover::Overweight", "status": "fails",
  "lines": ["✗ Constraint Rover::Overweight failed",
            "  Assertion evaluated to false: 250.0 <= 200.0",
            "  standing: violated (witnessed: 1 run under reverse)"],
  "plan": {"engine": "auto", "standing": "violated (witnessed: 1 run under reverse)",
           "steps": [{"engine": "run", "status": "answered"}]},
  "results": [{"engine": "run", "claim": "violated", "strength": "witnessed",
               "bounds": [{"name": "steps", "limit": 650000, "reached": false},
                          {"name": "elements", "limit": 1000000, "reached": false}],
               "witness": {"schedule": "reverse", "choices": []},
               "reason": "constraint Overweight: assertion evaluated to false: 250.0 <= 200.0",
               "standing": "violated (witnessed: 1 run under reverse)"}]}]}
```

The REPL selects with [`%engine`](repl-commands.md) and lists with `%engines` (`%engines
probe` probing as `-engines -probe` does); a service client sends the same selection in the
`engine` field of a request and reads `engine`, `strength` and `bounds` off the response
([wire contract](wire-contract.md)). The service lists external engines but runs none until
started with `-serve-external-engines` ([sysml-grpc](service-transports.md)).

## Checking every schedule of an action or a state machine

`-engine check` puts the behaviors of the invocation — each `-action` and each `-state` — to
the `check` engine, an explicit-state model checker over the interpreter: instead of running
the behavior once, or once per linearization as `-schedule explore` does, it searches the
schedules the library leaves open one move at a time — one token advancing one node, one
event dispatched, one `do` behavior stepped — taking a snapshot of the run before each choice
and restoring it to try the next, and reports the first state on any schedule where a property
is false, the run deadlocks or a body raises a typed error, or, with none, whether a feature
ends differently on different schedules. Two moves that touch disjoint features, messages and
control nodes reach the same state in either order, so the search explores one order of each
such pair (a static partial-order reduction over the reads, writes, sends, accepts and joins
each node's body names and over the guards, triggers and effects of the transitions an event
can select, computed once when the behavior is lowered), and a state it has visited — the same
tokens at the same nodes, the same configuration, the same values, the same messages and
clock, whatever ids the run handed out — is not searched again. The design is in
[bounded model checking](../internals/design/bounded-model-checking.md).

```bash
$ sysml -engine check -action Mission::race -check-witness witnesses race.sysml; echo $?
✓ package Mission
✗ Action Mission::race: divergent (11 states, 10 moves, depth 6)
  divergent: x ends as 1 or 2
    x = 1 (witness witnesses/Mission.race-x-1.witness)
    x = 2 (witness witnesses/Mission.race-x-2.witness)
  outcome: leftRan = true; rightRan = true; x = 1
  outcome: leftRan = true; rightRan = true; x = 2
  standing: sensitive (witnessed: 11 states, 10 moves searched, witness of 1 choice replayed)
1
```

The verdict line names the search: the distinct states visited, the moves made and the deepest
schedule. The verdicts:

| Verdict | Means | Status |
|---------|-------|--------|
| `no violation, exhaustive` | every schedule ended complete, no bound was hit and no property was false. The one verdict that is a proof — relative to the atomic step and the properties named — and the standing is *bounded over schedules*, never *proved*, because the checker's atomic step is coarser than the interpreter's; a machine's `do` behavior is stepped one token move at a time, the dispatch drawn against each move, so the fixed policies' whole round is one of the schedules searched ([the guide](../guide/06-behavior.md#a-do-behavior-under-explore-and-check)) | `0` |
| `no violation within bounds` | no violation on the schedules searched, but a bound cut some of them, named after `bounds hit:`; the standing is *bounded* with the bound marked `(reached)` | `2` |
| `no violation found, not every satisfaction evaluated` | no violation, but a requirement the performing object satisfies could not be evaluated at some state (a feature with no value yet, one value asked of several); the reason follows and the result is *not covered* | `2` |
| `violation` | a `-check-property` false at a reached state, a deadlock (`ErrActionDeadlock`, `ErrAcceptDeadlock` on that schedule), or a typed error a body raised — an unbound parameter, a dangling succession, a division by zero, an `accept` whose `via` port does not resolve — each with the schedule that reaches it and a `(probability <mass>)` on its line: the share of the schedule space reaching it, `≥`-prefixed when the search was bounded, revisited a state or left a move out; a budget the executor exhausts is a bound, not a violation | `1` |
| `divergent` | no violation, and a feature `-check-diverge` names (or, absent one, an attribute of a behavior or its performing object, a machine's `finalState`) ends with different values on different schedules; each value with one witness. The library admits the divergence; the model depends on a tool's choice | `1` |
| `incomplete: time` | `-check-timeout` ended the plan before the search did; the states and depth it reached are named and the result is *not covered* | `2` |

The final values every complete schedule reaches are listed as `outcome:` lines, as
`-schedule explore` tables them, and the two agree: where an exploration completes, the set of
outcomes the checker reaches is the set the exploration tabled, and `-engine all` composes the
two with `explore` as the referee: any `-check-*` flag under `-engine all` puts the invocation
to both engines, `-check-depth` and `-check-states` being the one figure each bounds in its own
unit (else the exploration's own, 64 deep and 1024), and the `standing:` line names what each
found.

Properties are named by `-check-property`, not by `-requirement`/`-constraint` — those ask an
`evaluate` question of the object, which `run` answers once and `check` refuses by name — and
are evaluated at every stable state of the action (no body mid-statement) and at its
completion, on the performing object when the action is one an `-instantiate`d object performs:

```bash
$ sysml -engine check -instantiate Fleet::truck -action "Fleet::Truck::dispatch truck" \
    -check-property Fleet::NeverOverloaded -check-diverge this.load model.sysml
```

A **witness** is the schedule that reaches a violation or a divergent value: its choice lines,
as `-trace` prints a `choice` under `-schedule explore` (`step 3: 3@right first of 2@left,
3@right`), then a blank line, then the trace of the run under that schedule, so it reads like
any `-trace` and is reviewed the same way; a witness of a deadlock or a failure ends, after a
blank line, in `fails: <the error>` as the run raises it, since the failing move may leave no
trace of its own. `-check-witness <dir>` writes one file per witness,
named for the behavior, the object performing it when `-action` or `-state` names one, and
what it witnesses (`Mission.race-x-1.witness`, `Mission.race.violation-1.witness`,
`Plant.Tank.fill@Plant.tank-this.level-1.witness`; behaviors checked together on one clock are
joined by `+` and a feature of one of them spelled under its name,
`Shine.Lamp.peek+Shine.Lamp.glow@Shine.Lamp-Shine.Lamp.peek.saw-1.witness`; a character of a
name that is no letter, digit or `_` is spelled `%XX`, so two features spelled apart never share
a file, and one behavior checked on two objects writes two sets), and the verdict names each
path. Every witness is
**replayed** before it is reported: the interpreter re-runs the action under
`-schedule replay:<file>`, the schedule policy that follows a witness file's choice lines, and
the standing is *witnessed* only when that run reaches the state the witness claims with the
same trace — failing as it claims, or going on where it claims a state; one that does not is
reported *not covered* with the disagreement as its reason.
The same file replays by hand, with the trace showing every choice taken as the witness fixed
it:

```bash
$ sysml -schedule replay:witnesses/Mission.race-x-1.witness -action Mission::race -trace race.sysml
✓ package Mission
[trace] step 1: token 1@f
[trace] step 2: token 2@left, token 3@right
…
[trace] choice step 3: tokens 2@left, 3@right (unordered; took 3@right first)
…
```

**Bounds.** `-check-depth` cuts a schedule after that many moves (a merge loop that never
completes is cut here rather than searched forever), `-check-states` cuts the search after that
many distinct states, `-check-timeout` ends the plan on the wall clock, and the executor's own
budgets (`OPENSYSML_MAX_ACTION_STEPS` and its kin) cut a schedule as they cut any run; each is
named in the verdict when hit, and every bound the search ran under is listed under `bounds`
with `-json`. A search that hits one never claims exhaustiveness:

```bash
$ sysml -engine check -action Mission::race -check-depth 3 race.sysml; echo $?
✓ package Mission
? Action Mission::race: no violation within bounds (5 states, 4 moves, depth 3; bounds hit: depth)
  standing: outcomes (bounded over schedules: 5 states, 4 moves searched, depth=3 (reached))
2
```

**State machines and the clock.** A `-state` is searched as an `-action` is: one move is one
dispatch — the event at the head of the queue taken, the transitions it enables selected and
fired, entries and effects run — or one step of a `do` behavior that is due, and the choice
points are the machine's (which transition of those enabled, which region reacts first, which
of the events due at one instant dispatches first, and, for a `do` action, which of the states
with one due acts first). Without `-advance` the search runs the clock until nothing more is
due; a machine whose timer re-arms forever is searched until a bound cuts it, so give it a
horizon. With `-advance D` the behaviors named are **one invocation on one clock**, answered by
one verdict named for them all (`Behaviors Shine::Lamp::peek, Shine::Lamp::glow`), the machines
of the objects they materialize on that clock beside them: an action's wait and a machine's
timer due at one instant are a choice the search draws, so what the action reads of the machine
may diverge. The search runs the clock to the horizon as `-advance` alone does, so a property
is evaluated there — the verdict reads `exhaustive up to t=D`, a wait past it left unreached —
and a machine resting where nothing wakes it is a complete schedule,
not a deadlock; its `outcome:` line names its `finalState` and the states it visited under its
name. Without `-advance` each behavior named is its own search. A body paused mid-statement — an
action performing another that waits inside its body, a `do` behavior waiting at an `accept` —
is a state the search holds and resumes like any other.

The checker searches one invocation under a single executor, so `-jobs` does not divide a
search; it runs the replay of each witness on the plan's workers.

Misuse is refused before anything runs: a `-check-*` flag without `-engine check` or `-engine
all`, a `-check-*` flag without an `-action` or `-state` to check (`-engine check` alone, like
any `-engine`, is the prompt's selection), `-advance` or a `-state` under `-engine smt` (whose
search is an action's alone, and which is [not covered under cvc5](#deciding-a-property-over-the-inputs)), and a bound that is no positive integer (`-check-depth 0`,
`-check-states x`) or no duration.

With `-json` the check's `results[]` entry for the `check` engine carries, beside `claim`,
`strength`, `bounds` and `witness`, a `check` object: `verdict`, `states`, `moves`, `depth`,
`boundsHit[]`, `violations[]` (each with its `kind`, `detail`, `witness`
choices, the `draws` the run made when it drew, and file `path`), `divergent[]` (each `feature`
with its `values[]`, each with `value`, `witness`, `draws` and `path`) and `outcomes[]`. Each
violation also carries `mass`: the sum of the path probabilities of the search paths reaching it —
a weighted pick its stated share, an unweighted choice the uniform `1/n` a `seed:<n>` takes each
alternative with — and the check object carries `massLowerBound`, true when a bound was hit, a state was reached again or the persistent-set reduction left a move
out, since the masses then bound the true figure from below. The check object also carries
`coverage`: every state entered and transition taken over all the searched schedules, in the
form the `explore` report uses (`states[]`, `transitions[]`, each `path`, `declaration` and the
number of schedules, as `runs`, that did so); the text verdict lists the same under
`coverage over all schedules: …`.

### Deciding a property over the inputs

The `smt` engine answers the same `-check-property` question symbolically: it encodes the
action's schedules as a relation over its states, hands the property to an SMT solver (z3, found on `PATH`; cvc5 is discovered too, but
`-engine smt` is verified against z3 only and is not covered under cvc5: cvc5 1.3.4 answers some of the engine's questions as z3 4.8.12 does and leaves others undecided, reported `not covered`, where z3 decides them) and decides it for **every schedule and every value of the free
inputs**, not for the one value each input was written with. A feature the model binds — an
attribute with a default, a value the performing object holds, an argument the invocation
passes — is pinned at that value, as `check` and `explore` run it; a feature the model leaves
unbound, or one `-check-input` names, ranges over the domain of its declared type: `Boolean`;
`Integer`, unbounded, as the solver's integers; `Natural` as an integer that is not negative;
`Real`, `Rational` and a quantity type over them as the solver's reals; an enumeration or a
variation as its constructors. A declared type the encoding cannot narrow to a domain —
`String`, a collection, an object-valued feature, a type with no translation — is reported *not
covered* naming the feature and the type before the solver is asked, never left as a silent
unconstrained variable. The design is in [SMT model
checking](../internals/design/smt-model-checking.md).

A property reads a feature as the run holds it at each state: the action's own attribute
first, then the performing object's, then the declaration. A constraint an action asserts of
itself — `assert constraint small { n < 3 }` in the action's body — must hold at all times
(SysML v2 7.20.3, 8.4.16.3), so `run`, `check` and `smt` each evaluate it at every state of the
action's performance without `-check-property`, and the standing names it (`checking assert
constraint small`); a state where it is false fails a plain run and is a violation of a check,
one where it cannot be evaluated is neither. A satisfaction of the object (below) that cannot be
evaluated at some state is no violation either, but no clean answer: `check` reports it *not
covered* (`no violation found, not every satisfaction evaluated`), `explore` reports the
exploration `incomplete` (`not evaluated: satisfaction satisfy bounded: ...`), both exit 2, and a
plain run, which claims no more than its values, completes. Over gRPC such an exploration is
`complete: false` with no field saying why. A constraint is asserted alike by an action declared
in another's body, over its own performance, by a single step of a paused action, and by a state
definition, which is an action definition: its asserted constraint is evaluated at every state
of the machine. A `satisfy` the performing object's type states with no `by`, whose subject
is the object (SysML v2 7.21.4, 8.4.17.3), holds at all times too: it is evaluated at every
state of an action or machine the object performs (`checking satisfy bounded`), the
requirement reading the performance under way through its subject (`subject.fill.level`) and
its own features ahead of a same-named feature of the action or machine. `-engine smt` decides
it as it does a constraint the action asserts, the subject's features read as the performing
object holds them (`standing: holds (proved over schedules: checking satisfy bounded)`), and a
property named with `-check-property` beside it; a feature the object's type redefines is the
one feature an action of the general type writes. A requirement reading a feature of a part of the
subject (`c.tank.level`) or of an action of it other than the one run, a feature of an object other than
the subject (`peer.n`, also where an attribute of the subject or of the requirement is valued over it), a feature of the subject that
subsets or is subset by another the object holds, read by name or through an attribute valued
over it, or a feature of its own valued with `default` or `:=`
(`attribute limit : Integer default 3`) is *not covered*, naming the feature, and so is a satisfaction stated by another object, such
as a part the performing object holds (`satisfaction sat of another object`). An action the object performs (`perform action`) or a machine it
exhibits that has no time to wait for runs while the object is created, so a satisfaction it
breaks fails it there: the plain run reports that failure and `-engine check` reports it as a
violation with no move (`failure after 0 moves: performed action run of object #1:
satisfaction satisfy bounded: ...`), as it does any other failure of that start.
That holds of a machine with no initial state (`no initial state found`), of an object a
part holds, and of each side of a succession between two performed actions; a constraint the
action itself asserts is worded as that failure too (`failure after 0 moves: performed action
run of object #1: constraint small: ...`). `-engine explore` reports the same failure as the
one outcome of the run (`error: performed action run of object #1: satisfaction satisfy
bounded: ...`, exit 1), for an action and for a machine.
`-engine smt` still encodes that performance, so it reports a constraint the action itself
asserts as before and leaves a satisfaction not covered, and `-engine all` then answers with
`check`'s violation. An action the subject declares without `perform` (`action run`) is read
the same way once it is run on the object: `subject.run.x` is what the run under way holds and,
after it, what the latest run left, for a plain run, `check`, `explore` and `smt` alike, and an
attribute of the object valued over it follows. One run
of `action run [0..1]` or `action run [0..*]` is read so too, and is a value of the feature:
`isEmpty(subject.run)` is false once it ran, and `size(subject.run)` is 1. Beside actions
subsetting the feature the run is one value more (3 with two of them on `[0..*]` or `[2..*]`), unless
they already fill the declared upper bound: on `[2]` two of them are all the values there are, the run is a
performance of one, and the size stays 2. A count is never cut to the bound, so three
on `[2]` are counted as 3. An attribute of the run it has not written yet counts as many values as its
multiplicity fixes (2 for `[2]`) or, where that is open, the fewest it allows (1 for `[1..3]`), as an attribute of
any object does, and holds what the attributes subsetting it hold; the size of an unwritten `out` parameter of an open multiplicity (`[0..1]`, `[0..*]`, `[1..3]`, `[2..*]`) is any its bounds allow, so a comparison with an integer is decided where every such size answers alike (`== 4` on `[1..3]` is violated, `>= 1` holds) and cannot be evaluated otherwise (`== 2`), though it adds nothing
to an attribute it subsets. While such a feature
holds several values at once (several runs under way, or another action subsetting it) a
condition comparing it as one value cannot be evaluated, whatever else it reads first. Nor can
one on the size of a `[0..*]` action run again after it ended: only the latest run is kept, so
the size is known to be at least that. Both are reported as above. `smt` leaves a feature of an open count, one
another subsets, and `isEmpty` or `size` of any, *not covered*. A
requirement the object only carries, a satisfaction naming another object with `by`, and an
`assert constraint` of the object's type are asserted of no state of the run: `-validate`
reports them of the object as the run left it. Two behaviors checked together that assert a constraint of one name have each
named by its behavior (`assert constraint small of Proof::Kept`). Asked with no property of an action that asserts
none, `smt` proves only that no schedule deadlocks or fails, and says so:

```bash
$ sysml -engine smt -action Gate::open gate.sysml
✓ package Gate
✓ Action Gate::open: no deadlock or failure (no property named)
  inputs: n = 1, limit = 5
  standing: no deadlock or failure (proved over schedules: inputs as written)
```

```bash
$ sysml -engine smt -action Gate::open -check-property Gate::open::positive gate.sysml
✓ package Gate
✓ Action Gate::open: holds
  inputs: n = 1, limit = 5
  standing: holds (proved over schedules: inputs as written)
$ sysml -engine smt -action Gate::open -check-property Gate::open::positive \
    -check-input limit -check-witness witnesses gate.sysml; echo $?
✓ package Gate
✗ Action Gate::open: at step 0: requirement positive: require condition evaluated to false: n + limit > 0
  inputs: n = 1, limit = -1
  witness: witnesses/Gate.open.violation-1.witness
  standing: violated (witnessed: witness of 1 input replayed, inputs chosen from their domains: limit = -1)
1
```

The `inputs:` line lists every feature the encoding pinned or freed — `limit = 5` pinned,
`limit : Integer free` ranging — and the standing says which claim was made: *proved over
schedules: inputs as written* when every input was pinned, *proved over schedules and inputs:
inputs free in their domains: …* when some ranged, *inputs chosen from their domains* on a
violation, naming the values the solver picked. `-engine check` and `-engine explore` without
the release still find no violation, since they run the inputs as written, and their standing
says so; under `-engine all` the plan shows `check refused (check cannot leave the inputs
free)` beside `smt`'s answer whenever an input is free. Any of `-check-input`, `-check-assume`
and `-check-unroll` alone, with no `-check-property`, makes the question one of what holds, so
under `-engine all` it reaches `smt` (and `check`, which refuses the first two) rather than the
exploration.

`-check-assume <name>` asserts a constraint or requirement over the initial state, so the
claim is made only for the inputs it admits; each assumption is listed on an `assumed:` line
and in the standing. A set no initial state satisfies is reported *not covered* with
`assumptions admit no initial state` as its reason — there is nothing to prove over — never
*proved*:

```bash
$ sysml -engine smt -action Gate::open -check-property Gate::open::positive \
    -check-input limit -check-assume Gate::open::wide gate.sysml
✓ package Gate
✓ Action Gate::open: holds
  inputs: n = 1, limit : Integer free
  assumed: constraint wide
  standing: holds (proved over schedules and inputs: inputs free in their domains: limit : Integer free, assumed constraint wide)
```

A **witness** of the solver's opens with the input values it chose, one `input <feature> =
<value>` line per free input — an enumeration value spelled as its qualified constructor, a
real as the exact rational the solver returned, `null` for a feature declared `[0..1]` the
solver left without a value — ahead of the choice lines `check` writes, so a witness without
inputs is the format it always was:

```
input limit = -1
no choice points

…
```

`-schedule replay:<file>` pins those features before the run starts, as an argument the
invocation passes is pinned, then follows the moves; every solver witness is replayed this way
before it is reported, and one whose inputs cannot be set, or that does not reach the state it
claims, is *not covered* in the interpreter's favor. An input line naming a feature the action
does not have is refused naming it.

**Bounds.** `-check-depth` is the number of moves the action is unrolled to (default 40 under
`smt`), `-check-unroll` the iterations of one loop unrolled within it (default 4) and
`-check-timeout` the solver's clock per query, `OPENSYSML_SMT_TIMEOUT` (default 10 s) without
it; a bound hit is named in the standing and the claim is *bounded*, not *proved*.
`-check-input`, `-check-assume` or `-check-unroll` without `-engine smt`
or `-engine all` is refused before anything runs, naming the flag as the `smt` engine's, as
`-check-states` under `-engine smt` alone is refused as the `check` engine's — a flag only the
engine left out would read is never dropped silently;
`-check-input` naming no feature the action reads, and `-check-assume` naming a constraint the translator cannot encode, are refused naming
it before the solver is asked, and the check is *not covered*.

With `-json` the `smt` engine's `results[]` entry carries `inputs[]` — each with its `name`,
`type`, `domain`, whether it was `free`, whether it is `optional` (declared `[0..1]`, so the
solver ranged over its absence too) and, when pinned or chosen, its `value` — and `assumptions[]`,
and its `witness` carries `inputs[]` (each `feature` and `value`) beside `schedule` and
`choices`, with the `path` of the file `-check-witness` wrote.

The `smt` engine is registered at authority *proved*, so `-engines` lists it with its solver
(`ready (z3 at /usr/bin/z3)`) or the solver's absence, and a check put to it without a solver is
*not covered: no solver*. The outputs in this section are z3's: the engine is not covered under
cvc5, which answers `standing: not covered` to some of these checks, `Gate::open` among them. `auto` never asks a `holds` question today — a property is checked
only under `-engine check`, `-engine smt` or `-engine all` — so no plan line of an invocation
without `-engine` goes through the solver.

### Deciding whether the schedule decides a feature

`-check-diverge <feature>` asks whether the feature's final value depends on the order the
schedule takes, and both engines answer it: `check` by the divergence search above, `smt` by a
**two-copy query** — two copies of the action's schedules from one initial state, both complete
within `-check-depth` moves, ending with different values of the feature. Naming a feature makes
the question one of *sensitivity* rather than of what holds, so under `-engine all` one
question reaches both engines and the standing compares their answers. A `-check-property`
beside it is still checked first: a violation, a deadlock or a typed error on any schedule is
the verdict, the feature having no final value there.

```bash
$ sysml -engine smt -action Mission::race -check-diverge x -check-witness witnesses race.sysml; echo $?
✓ package Mission
✗ Action Mission::race: sensitive: x ends as 2 or 1; the schedules part at step 3: step 3: 2@left first of 2@left, 3@right against step 3: 3@right first of 2@left, 3@right
  inputs: x = 0, leftRan = false, rightRan = false
  witness A: witnesses/Mission.race-x-A.witness
  witness B: witnesses/Mission.race-x-B.witness
  standing: sensitive (witnessed: witness of 1 choice replayed, inputs as written)
1
$ sysml -engine smt -action Mission::race -check-diverge leftRan race.sysml; echo $?
✓ package Mission
✓ Action Mission::race: holds
  inputs: x = 0, leftRan = false, rightRan = false
  standing: holds (proved over schedules: inputs as written)
0
$ sysml -engine smt -action Mission::race -check-diverge x -check-depth 3 race.sysml; echo $?
✓ package Mission
? Action Mission::race: holds (bounded)
  no sensitivity found within 3 moves: a schedule is still live after move 3 (step 3: 3@right first of 2@left, 3@right)
  inputs: x = 0, leftRan = false, rightRan = false
  standing: holds (bounded over schedules: inputs as written, moves=3 (reached))
2
```

A *sensitive* verdict names the two final values, the earliest move at which the two schedules
part and the move each takes there, and is *witnessed* only once **both** schedules were
replayed by the interpreter to the values the solver claimed; a schedule that replays to another
value is *not covered* with the disagreement, in the interpreter's favor. `-check-witness`
writes the pair as `<checked>-<feature>-A.witness` and `-B.witness`, each a file
`-schedule replay:<file>` and `%replay` follow. A feature the schedule does not decide is
*holds* at *proved*: every schedule completes within the bound and all of them end with one
value, for the inputs as written or free in their domains. A bound that cuts some schedule
short — the depth, a loop's unrolling — leaves the question open on that schedule, so the verdict
is *holds* at *bounded* with `no sensitivity found within k moves` and the still-live schedule
or the cut loop as its reason, never *proved*; and a question the solver cannot decide
(`unknown`, a timeout) is *not covered*. Where every schedule deadlocks or raises a typed
error, that violation is the verdict. The performing object's own features (`this.level`) are
not encoded by the `smt` engine, so asking about one is *not covered* naming it; `check`
answers it beside `smt` under `-engine all`.

With `-json` the `smt` engine's `results[]` entry carries the pair as `witness` and `contrast`,
each with its `schedule`, `choices`, `inputs[]` and the `path` `-check-witness` wrote, and the
verdict's `reason` names the two values and the parting move.

## Reading and pushing a repository branch

A `-convert` run may name a Flexo MMS project branch on either side, in one of two URL forms:
`http(s)://host[:port][/base]/projects/{project}/branches/{branch}` — the SysML v2 API's own
branch resource, where everything before `/projects/` is the endpoint and must be the
one `FLEXO_SYSMLV2_URL` configures — a URL for another endpoint is refused, since the
read and the push go through `FLEXO_LAYER1_URL` — or `flexo://{project}/{branch}`, the
shorthand for that configured endpoint (default `http://localhost:8083`). Both need the
bearer token `FLEXO_INTEROP_TOKEN`, and a plaintext `http://` endpoint off this machine
is refused unless `FLEXO_ALLOW_PLAIN_HTTP=1`.

As the model argument the branch is **read** as its head commit's RDF graph — the same read
`-sync-diff` makes through Layer 1 — so `-convert sysml` writes it back as notation and
`-convert ttl` as normalized Turtle, and `-from` accepts only the RDF spellings (`ttl`,
`turtle`, `rdf`). As `-o` the branch is **pushed**: `-convert ttl` replaces the branch's whole
model graph with the converted Turtle, conditional on the branch's etag (`If-Match` against
Layer 1), so a head the sync state says has moved is refused with exit 1 and nothing is
written; `-convert api-json -o <url>` pushes the same graph, which the service reads back
as its JSON element form; `-convert sysml -o <url>` is refused, since a branch holds a graph,
not notation.
A run takes one side as a URL — reading a branch into a branch is refused — and `-o` naming
the same file `-sync-state` does is refused, since the model would replace the recorded commit.

```bash
sysml flexo://demo/main -convert sysml                       # branch to notation on stdout
sysml flexo://demo/main -convert sysml -o model.sysml        # ...to a file, recording the head
sysml model.sysml -convert ttl -o flexo://demo/main          # replace the branch's model graph
sysml model.sysml -convert ttl -o https://mms.example.com/projects/demo/branches/main
# ...when FLEXO_SYSMLV2_URL and FLEXO_LAYER1_URL point at that same stack
```

The head commit a read or push stood at is recorded in the sync state — `-sync-state <file>`,
or `<output>.sync.json` beside a `-o` file on a read and `<model>.sync.json` on a push — so a
later push is refused rather than silently overwriting another writer's commit, exactly the
moved-head refusal `-sync-apply` gives. A stdout-only read records nothing unless `-sync-state`
names a file. `FLEXO_TIMEOUT` bounds each request, as a Go duration (`60s` unless set); a
whole-graph write of a large model needs more.

## Publishing the standard library

`-stdlib` converts the bundled standard library — every KerML and SysML file under the
Kernel, Systems, Domain and OpenSysML libraries, as one model — instead of a model file, to
`ttl` or `api-json`, to stdout, to a `-o` file, or pushed to the branch `-o` names. Every element
carries its normative id: the named ones the pilot implementation's library XMI assigns (the
ids `tests/identity` is gated over), the derived ones — memberships, parameters, expressions —
name-based uuids under them, as `-id uuid` spells them; `-id qualified` asks for the
qualified-name spelling instead. No model file, `-from`, `-import` or check joins the run.
`-include-implied` includes the library's implied relationships and writes their record beside a
`-o` file, as for a model.

```bash
sysml -stdlib -convert api-json -o stdlib.json                   # the library as one element set
sysml -stdlib -convert ttl -o stdlib.ttl                          # ...as one graph
FLEXO_TIMEOUT=10m sysml -stdlib -convert api-json -o flexo://StandardLibrary/main
```

The push replaces the branch's graph with the whole library, a write Layer 1 takes minutes
over — `tools/referee/flexo/testdata/library_expected.txt` records the measured size — so
`FLEXO_TIMEOUT` has to allow for it. The project and branch exist beforehand: the SysML v2 API creates them
(`POST {FLEXO_SYSMLV2_URL}/projects` with `{"@type": "Project", "@id": "StandardLibrary",
"name": "StandardLibrary", "defaultBranch": {"@id": "main", "name": "main"}}` under the bearer
token). The head commit is reported, and recorded only where `-sync-state` names a file: the
library is no model a later `-sync-diff` compares against. Once published, another project
types a part by a library element's `@id` (`ScalarValues::Real` is
`14c0aa22-5489-59b5-b438-ded26e83ba31` in every publication, as in the pilot's XMI), names the
library project in a `ProjectUsage`, and a query over the library project walks into the
element the id names. What the service delivers of the library, element by element and property
by property, is measured against a live stack by `TestFlexoInterop` in `tools/referee/flexo`
and recorded in its `testdata/library_expected.txt`.

## Output Format

All evaluations include checkmark and result:

```bash
$ sysml -e "10 * 2"
✓ 10 * 2
  = 20
```

For file loads, declarations are summarized:

```bash
$ sysml demo.sysml
✓ package Demo
SysML v2 REPL — %help for commands, Ctrl-D to exit
sysml> 
```

## Error Handling

**On every non-interactive run, results go to stdout and findings go to stderr.**
Evaluated values, conversion output, verdict lines and the `✓` echoes of what a
load declared are results. Model diagnostics (errors and warnings alike) and
anything that stopped the run are findings, and so is the `wrote <file> …` note a
successful `-convert -o` prints, which stays off stdout so a conversion can be
piped.

A file that cannot be read ends the run:

```bash
$ sysml missing.sysml
sysml: cannot read missing.sysml: no such file or directory
$ echo $?
2
```

A model that does not analyse cleanly answers nothing, so its diagnostics end the
run rather than reporting an evaluation against a model nobody could read:

```bash
$ sysml -e "1+1" bad.sysml 2>/dev/null
$ echo $?
2
$ sysml -e "1+1" bad.sysml 2>&1 >/dev/null
bad.sysml:2:39: error[syntax]: expected an expression
  part def Vehicle { attribute mass = ; }
                                      ^
sysml: bad.sysml did not analyse cleanly
```

An expression that cannot be evaluated is reported the same way, leaving what the
load declared on stdout:

```bash
$ sysml -e "Demo::Vehicle::nope" model.sysml
✓ package Demo
sysml: unresolved reference: Demo::Vehicle::nope
$ echo $?
2
```

A name that needs quoting and was written without them is such an expression, and its
failure names the quoted declaration ([writing names](#command-reference)):

```bash
$ sysml -e "T::SA-506" model.sysml
✓ package T
sysml: evaluation failed: unresolved reference: T::SA — did you mean T::'SA-506'? Names containing '-' must be quoted.
```

So `2> errors.log` collects everything a script would otherwise have to pick out
of the results, plus the `wrote …` note of a successful `-convert -o` and any
warning the model raised. Neither of those changes the status, so a non-empty
log is not by itself a failure; the exit status is what to check.

## Exit status

The exit status contract is the same whatever the run was asked to do. This is
the one place it is written down; [the guide](../guide/) links here.

| Status | Means |
|--------|-------|
| `0` | What was asked for was done: every file loaded and analysed cleanly, every `-e` expression produced a value (`<undetermined>`, the model-level value of an expression over a feature the model leaves open, is one), every check held, a conversion was written. Warnings leave the status `0`. |
| `1` | The model answered false: a constraint, requirement or satisfaction assertion the model decided did not hold. Only a verdict reports this status. |
| `2` | What was asked for could not be done, so the model answered nothing: a file that could not be read, a model that did not analyse cleanly, an object whose feature values did not materialize, an unresolved name, a check that could not be made (including a condition that is `<undetermined>`: it is reported as `no value`, naming the feature the model leaves open, never as a verdict), an exploration that hit its budget before every linearization was tried, a conversion that could not be written because the RDF graph cannot rebuild a source construct, a misused flag or an invalid `OPENSYSML_MAX_*` value. |
| `3` | Part of what was asked for was done: a `-render-documents` set in which at least one document could not be rendered. Every document that rendered was written, a page stating the error was written in place of each one that did not, and each failure was reported on stderr with the document's qualified name. Only a set of independent outputs reports this status. |
| `130`, `143` | SIGINT or SIGTERM ended the run, at a prompt too. The command under way is stopped first and the [external engines](external-engines.md) it started are ended with their children. A command that has not ended 5 seconds after the signal is left: every engine still running is ended with its children, one being probed by `-engines -probe` included, and the run exits. On Windows a console close, a logoff or a shutdown arrives as SIGTERM and waits 2 seconds instead, since Windows ends the process 5 seconds after any of them. A second signal exits at once and leaves those processes running. |

```bash
$ printf '%s\n' 'constraint MassBudget { 1 > 2 }' > model.sysml
$ sysml -constraint MassBudget model.sysml; echo $?      # a verdict the model decided
✓ constraint MassBudget
✗ Constraint MassBudget failed
  Assertion evaluated to false: 1 > 2
1

$ sysml -debug -quiet model.sysml; echo $?
sysml: -debug and -quiet are mutually exclusive
2

$ OPENSYSML_MAX_STEPS=abc sysml -e "1+1"; echo $?
sysml: OPENSYSML_MAX_STEPS="abc" is not an integer: set it to a positive number of evaluation steps (default 650000)
2

$ sysml legacy.xmi -convert ttl; echo $?
sysml: legacy.xmi is a SysML v1 model, which is migrated, not converted: every element is mapped, approximated or left unmapped and reported element by element; write `sysml legacy.xmi -migrate ttl -o legacy.ttl -migration-report legacy.report.txt`
2

$ sysml examples/state-machine-demo.sysml -convert ttl -o /tmp/state-machine.ttl; echo $?
note: RDF conversion — Turtle and the API's JSON element form alike — is experimental: the mapping covers model structure and the behavior its bodies state, refuses what it cannot write back, and does not yet read every graph another tool writes; see docs/reference/rdf-mapping.md § Status
wrote /tmp/state-machine.ttl (ttl, 10216 bytes)
0
```

Instantiating an object is part of the run, so what it finds is a diagnostic
about the model. `-instantiate` reports every feature value it could not build, such
as a default whose number of values does not fit the feature's multiplicity (which is
`1..1` for a feature that declares none), and `-validate` reports `no errors` only
when the run found none. The REPL follows the same rule: a command that showed a
feature value it could not build (a `%features` listing containing `<error: …>`, or an
`%eval` of such a value, with or without a context via `%eval in <name> : <expr>`)
has answered nothing about it, so a session driven from a pipe exits `2` rather than
reporting success, whatever analysis found. Asking for a name that is not a feature of
the object is a mistake in the request, not a feature value that failed to build, and
does not change the status.

```bash
$ cat > model.sysml <<'EOF'
package test {
  part def Sub;
  part def Craft {
    part left : Sub;
    part right : Sub;
    part volumes : Sub = (left, right);
  }
  part craft : Craft;
}
EOF
$ sysml model.sysml -instantiate test::craft -validate; echo $?
✓ package test
✓ Created instance of test::craft
  ID: 1
  Use %features test::craft to inspect
error: feature value craft.volumes: multiplicity violation: 2 value(s) bound to a feature with multiplicity upper bound 1
error: subsetting feature subparts of subitems: subsetting feature volumes of subparts: feature value craft.volumes: multiplicity violation: 2 value(s) bound to a feature with multiplicity upper bound 1
error: subsetted feature subitems of subparts: subsetting feature subparts of subitems: subsetting feature volumes of subparts: feature value craft.volumes: multiplicity violation: 2 value(s) bound to a feature with multiplicity upper bound 1
sysml: model.sysml did not materialize cleanly
2

$ printf '%%instantiate test::craft\n%%features test::craft\n' | sysml model.sysml; echo $?
✓ package test
Instance: test::craft (ID: 1)
Features:
  left = Instance(ID: 2)
    ownedPorts = []
    performedActions = []
    ownedActions = []
    exhibitedStates = []
    ownedStates = []
    shape = []
    envelopingShapes = []
    boundingShapes = []
    voids = []
    isSolid = true
    subitems = []
    subparts = []
    checkedConstraints = []
  right = Instance(ID: 3)
    …
  volumes: <error: feature value craft.volumes: multiplicity violation: 2 value(s) bound to a feature with multiplicity upper bound 1>
  …
2
```

Nesting multiplies, and reading a feature value builds the objects it holds, so the
check is bounded, just as the `%features` listing is. A model wide enough to use up that
budget, deeper than the walk descends, or with a part that contains its own kind is
reported as partly checked (`warning: … materialization is bounded; not every
feature value was checked`, and `no errors in the feature values checked`) rather than
read to the end. That is not a model error, so the status stays `0`.

The interactive prompt is the exception: a line it could not carry out is reported
and the session goes on, and `%quit` or Ctrl-D exits `0`. `sysml model.sysml` at a
terminal loads the model, reports what analysis found, and opens the prompt with
status `0`, because the prompt is where the model gets fixed. The same command with
its lines coming from a pipe or a file does gate: it exits `2` for a model that did
not analyse cleanly, and for one whose feature values a command could not build.

## Use Cases

1. **Quick Calculations**: Use as a calculator with `-e`
2. **Automated Testing**: Run model evaluations in CI/CD pipelines
3. **Scripting**: Extract calculated values for other tools
4. **Validation**: Check model properties without manual interaction
5. **Batch Processing**: Process multiple models programmatically
6. **Interactive Development**: Load files and explore in REPL

## Tips

- Use `%help` in REPL to see all meta commands
- Combine multiple `-e` flags to evaluate related expressions
- Load common definitions before custom models
- Read [Exit status](#exit-status) before gating a pipeline on it: `0` means the
  model answered what was asked, `1` that it answered false, `2` that it answered
  nothing
- Results go to **stdout** and findings (diagnostics, warnings, whatever
  stopped the run) to **stderr**, so `> model.ttl` and `2> errors.log` separate
  them
- Use shell pipes for REPL automation: `echo "%load file.sysml" | sysml`
