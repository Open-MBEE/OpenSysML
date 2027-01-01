# LSP extensions

`sysml-lsp` speaks the Language Server Protocol, plus the methods on this
page. They are not part of the protocol, so a client must ask for them by name,
and the server announces that it serves them by advertising, in the `initialize`
result:

```json
{ "capabilities": { "experimental": {
    "openSysmlRender": true, "openSysmlRenderDocument": true, "openSysmlStdlibContent": true,
    "openSysmlApplyModelEdit": true, "openSysmlDebug": true,
    "openSysmlCrossDocumentLayout": true, "openSysmlRenderPalette": true, "openSysmlLayout": true,
    "openSysmlRenderDepth": true, "openSysmlRenderInclude": true, "openSysmlRenderNodeShape": true,
    "openSysmlRenderForms": ["text", "mermaid", "markdown", "dot", "plantuml", "d2", "drawio", "csv", "tsv"],
    "openSysmlRenderStyles": ["blueprint", "editorial", "pilot", "cameo"], "openSysmlRenderPorts": ["minimal", "full"],
    "openSysmlRenderLines": ["splines", "ortho", "polyline"],
    "openSysmlRenderCompartments": ["positioned", "most", "ports"],
    "openSysmlRenderRoles": ["separate", "shared"],
    "openSysmlRenderElements": ["parameter-symbols", "port-symbols", "compartments", "edge-labels",
      "keywords", "multiplicities", "typings", "qualifiers", "annotations", "all"],
    "openSysmlRenderOverlays": ["verdicts"],
    "openSysmlRelatedElements": ["generalizations", "specializations", "types", "typedUsages",
      "owner", "ownedMembers", "connections", "flows", "bindings", "successions"] } } }
```

`openSysmlRender` covers the view-rendering methods, `openSysmlRenderDocument`
the document-rendering ones, `openSysmlStdlibContent` the request that serves
the bundled standard library's text, `openSysmlApplyModelEdit` the request
that turns model operations into text edits, `openSysmlDebug` the
[`opensysml/debug/*`](#opensysmldebug-requests) requests that run a drawn
behavior and report where it stands, and `openSysmlRenderPalette` that
`opensysml/render` accepts a named `palette` for supported graph artifacts and
can return palette-derived node colours (`fill`, `border`). Blueprint and
Editorial DOT use title accents instead and do not populate those fields.
`openSysmlRenderForms` lists
the forms `opensysml/render` writes and `openSysmlRenderStyles` the drawing styles its `style`
draws the DOT or Mermaid form in, the first the default (`openSysmlRenderPorts` lists likewise the port
displays its `ports` draws an interconnection or mixed rendering's parts with, a server without
it drawing every port; `openSysmlRenderLines` the edge routings its `lines` draws the DOT or
PlantUML form with, a server without it routing every edge as splines; `openSysmlRenderCompartments` the
foldings its `compartments` folds a tree rendering's owned members into compartment rows of their owner
with (`positioned`, the default, the layout-less members of a positioned tree alone; `most` every owned
usage no `Layout`, nested definition or package keeps a node; `ports` the port usages with the ports
nested under them), a server without it folding the positioned tree alone; `openSysmlRenderRoles` the
drawings its `roles` draws the actors and subjects of cases with (`separate`, the default, a node for each
role of each case; `shared` one node for those with the same name and type in several cases), a server
without it drawing them separate; `openSysmlRenderOverlays` lists the overlays its `overlay` draws, a server
without it drawing none); a server without the former draws the Pilot look
alone.

A client that does not see that capability must not send these methods. That is
how a new client and an older server stay compatible.

`openSysmlRenderForms` lists the values `opensysml/render` accepts as `form`, so
a client offering a *save as* can show what the server it is connected to
writes rather than a list of its own. If the server does not list forms, the
VS Code extension falls back to `text`, `mermaid`, `markdown`, `dot`,
`plantuml`, `d2` and `drawio`.

`openSysmlCrossDocumentLayout` is the one capability both sides advertise, the
client among its own `experimental` capabilities in the `initialize` request. It
names the contract by which a rendering reaches into the workspace's other
documents: a node or edge another document declares carries its `fqn` or
`declaration`, the requested document's own are marked `declaredHere`, and a
`setLayout` or `setRoute` of another document's element pins it with `declaredIn`
and `digest`. Each side reads the other's absence of it as the contract before:
to a client without it, the server names the requested document's declarations
alone, since such a client would place another document's by name, unpinned to
the text it drew; from a server without it, a client reads every named node as
the requested document's own, since that is all such a server named.

`openSysmlWatchesFiles` is advertised by the client alone, among its
`experimental` capabilities, when it watches `**/*.sysml`, `**/*.kerml`,
`**/*.kpar` and `**/.project.json` itself and sends
`workspace/didChangeWatchedFiles` for them unasked. The server then registers no
watcher for those files, which a client accepting dynamic registration is
otherwise asked for in `initialized`, so each change is reported once.

None of these methods writes to a document. The rendering methods render what a
document says, with the same renderer [`%render`](repl-commands.md) and `sysml -render`
use; `opensysml/applyModelEdit` computes the edits that would make a document say
something else and hands them back for the client to apply, so the change lands
in the editor's own buffer and undo history.

## Notebook documents

The server synchronizes notebooks as the protocol defines them (`notebookDocumentSync`, for
notebooks holding a cell in `sysml` or `kerml`; `notebookDocument/didOpen`, `didChange`, `didSave`
and `didClose`), and a client that syncs a notebook this way may make every `textDocument/*`
request on its cells. A notebook is one document to the server: the text of its `sysml` and
`kerml` code cells in notebook order, each cell's `%` command lines and bare expressions blank
(the kernel's reading of a loaded notebook, see [the kernel](jupyter-kernel.md)), so a later
cell resolves names an earlier cell declares. The document's language is its first model
cell's: a `kerml` cell in a notebook whose first model cell is `sysml` (or the reverse) is not
part of it and receives one information diagnostic saying so. A cell of another kind or
language is not part of it; a cell whose language changes joins or leaves it.

Every answer is in the cell's terms. Diagnostics are published per cell, each cell receiving
its own set after every change (an edit, an inserted, deleted or moved cell), and an empty set
when the cell leaves the notebook or the notebook closes; a reference to a declaration in a
later cell is reported as a warning from source `notebook`. Positions in a request are read in
the cell; positions in an answer — hover and lens ranges, locations, text and workspace edits,
document symbols, inlay hints, folding ranges, semantic tokens — are the cell's, and a location in another
open notebook's document names that notebook's cell. `textDocument/documentSymbol`,
`codeLens`, `foldingRange` and `semanticTokens` on a cell answer that cell's part of the notebook
(a fold that another cell opens or closes is in neither);
`textDocument/formatting` on a cell formats that cell's lines, laying its statements out one
per line with every edit within the cell. A cell's code lenses are its
reference counts only: the kernel runs a cell, so the *Run* and *Evaluate* lenses, which hand
`sysml` a model file on disk, are offered on a document with a `file:` URI alone.

## Strict conformance (setting)

Whether the server judges a document as conforming SysML v2 (reporting notation
only OpenSysML accepts, and a namespace whose memberships are indistinguishable, as an
error instead of a warning) is controlled by a boolean
setting, `strictConformance`. It is read from `initialize`'s `initializationOptions`
and from `workspace/didChangeConfiguration`, in any of the three shapes clients
nest settings in:

```json
{ "strictConformance": true }
{ "sysml": { "strictConformance": true } }
{ "sysml.strictConformance": true }
```

A payload that does not mention it leaves the mode alone, and a value that is not
a boolean is ignored rather than read as either answer. Changing it republishes
the diagnostics of every open document, so the editor never keeps the other
mode's verdict. A client that cannot send settings can start the server with
`-strict` instead. Both correspond to the CLI's `-strict` and the REPL's `%strict`;
[the guide](../guide/03-command-line.md#strict-conformance) explains what the mode
changes.

## Keep line breaks (setting)

Whether formatting keeps the author's line breaks instead of laying the statements out one
per line is controlled by a boolean setting, `keepLineBreaks` (default `false`). It is read
from `initialize`'s `initializationOptions` and from `workspace/didChangeConfiguration`, in
the same three shapes:

```json
{ "keepLineBreaks": true }
{ "sysml": { "keepLineBreaks": true } }
{ "sysml.keepLineBreaks": true }
```

A payload that does not mention it leaves the setting alone, and a value that is not a
boolean is ignored. While it is on, `textDocument/formatting`, `textDocument/rangeFormatting`
and a notebook cell's formatting normalize indentation, spacing and blank lines without
inserting statement breaks, so a one-line body such as
`enum def Color { red; green; blue; }` stays on its line; the client's `tabSize` and
`insertSpaces` are honoured either way. A client that cannot send settings can start the
server with `-keep-line-breaks` instead. Both correspond to the CLI's
`-convert sysml -keep-line-breaks` and to the `keepLineBreaks` field of the syntax service's
`Format` request ([WebAssembly](wasm.md#the-syntax-service)).

A project's [`.editorconfig`](../guide/07-saving-and-rdf.md#editorconfig) outranks both this
setting and the client's `tabSize` and `insertSpaces`: for a document on disk the server reads
the files beside and above it on every formatting request, and each property one of them states
— `indent_style`, `indent_size`, `tab_width`, `end_of_line`, `insert_final_newline`,
`sysml_keep_line_breaks` — replaces the client's value. A property no file states keeps the
client's. A bundled library document and a notebook cell with no file path read none.

## Hover member summary (settings)

A hover on a definition or usage, or on a reference to one, lists its named members after
the signature and documentation: each member's visibility when not public, direction, kind,
name, type and multiplicity, as its declaration would open. The multiplicity is the one the
member declares, or the one it takes from the features it redefines or subsets
(KerML 7.3.4.5); a member left to its default multiplicity shows none.

```text
part def Record

A record.

Members:
attribute name : ScalarValues::String
part items : Base[0..*]
in port p : ~PD

Inherited from P::Base:
attribute id : ScalarValues::String

… 3 more members
```

Two settings shape it, read from `initialize`'s `initializationOptions` and from
`workspace/didChangeConfiguration` in the same three shapes as the settings above:

| Setting | Default | Meaning |
|---|---|---|
| `hoverMemberLimit` | `10` | The most members a hover lists; the rest are counted in a closing `… N more members` line. `0` leaves the summary out. |
| `hoverInheritedMembers` | `false` | Also list the members the element inherits — through specialization, typing, subsetting — after the ones it owns, grouped under the qualified name of the type each comes from, nearest first. |

The limit counts owned and inherited members together. A limit that is not a whole number
of at least 0, or an inherited flag that is not a boolean, is ignored. A member a feature of
the element redefines is not inherited, nor is a private one; an unnamed member is listed
under the name it takes from the feature it redefines, and left out when it has none. A
direction is the one the element sees, reversed through a conjugated port typing. The summary
is the same in a model file and in a notebook cell, in Markdown or plain text as the client
asks.

## Diagnostic codes

Every published diagnostic carries `code`, the stable kebab-case code of the rule that
reported it (`unresolved`, `name-conflict`, `nonstandard-notation`, …), and a
`codeDescription` whose `href` opens the [diagnostics reference](diagnostics.md#catalogue) at
that code's section, so an editor that shows a diagnostic's code as a link lands on its
meaning, remediation and spec clause. The codes are the ones `sysml -explain` explains and
the `-json` output carries; `source` stays the reporting pass.

## Disabled lints (setting)

The [lints](diagnostics.md) the server leaves out of what it publishes are named by a
list setting, `disabledLints`, read from the same payloads and in the same three shapes as
`strictConformance`:

```json
{ "disabledLints": ["undeclared-signal"] }
{ "sysml": { "disabledLints": ["undeclared-signal", "deferred-keeper-unmarked"] } }
{ "sysml.disabledLints": [] }
```

The list replaces the previous one, so `[]` switches every lint back on. A value that is not
a list of strings is ignored, and a code naming no lint is shown to the client as an error
and changes nothing. Changing it republishes the diagnostics of every open document. It
corresponds to the CLI's `-disable-lint` and the REPL's `%lint`. Strict conformance leaves a
lint a warning.

The opt-in lints, off until switched on, are named by a second list setting, `enabledLints`,
read the same way and corresponding to the CLI's `-enable-lint`:

```json
{ "sysml": { "enabledLints": ["rounded-real-literal"] } }
```

The opt-in lints are `rounded-real-literal`, `redefinition-outside-inheritance`,
`unit-precedence` and the six
[model hygiene lints](diagnostics.md#model-hygiene-lints-in-detail): `unused-definition`,
`missing-doc`, `naming-convention`, `empty-enum`, `untyped-usage` and `unused-parameter`. Once
enabled, `missing-doc`, `naming-convention`, `empty-enum` and `unit-precedence` offer a quick
fix as a code action: a documentation stub, a rename of the declaration and every name reaching
it across the workspace, a placeholder enumerated value, and the parentheses that measure a
whole result in its unit.

A lint named by both settings is off.

## Refactorings and fix-all (code actions)

Besides the quick fixes of the diagnostics in range, `textDocument/codeAction` answers three
kinds that are planned only when asked for, since planning one reads the whole workspace:

| Kind | Offered on | Edit |
| --- | --- | --- |
| `refactor.extract` | The header of a usage | *Extract into a definition*: the usage becomes a definition of its kind carrying its types and body, followed by the usage defined by it, as the CLI's [`-extract-definition`](cli.md#refactoring-the-model) writes it |
| `refactor.inline` | The header of a definition | *Inline into the usage it defines*: the inverse, for a definition only one usage names |
| `source.fixAll` | The document | The fixes of the document's diagnostics that apply unprompted — each diagnostic's preferred fix, or its only one — less any that touch the text of another; what one analysis found, so a client that runs it on save converges as `sysml -fix` does |

A refactoring is answered when the request's `only` names its kind or `refactor`, or when its
`triggerKind` is `Invoked` (the user opened the menu); a request sent as the cursor moves plans
none. `source.fixAll` is answered when `only` names it or `source`. A refactoring the model
editor refuses — a reference would no longer reach what it does, the declaration is not one it
rewrites — is answered `disabled`, with the refusal as its `reason`. The edit of a refactoring
is a `documentChanges` pinned to the version it was computed against.

The [WebAssembly language server](wasm.md#the-language-server) serves `source.fixAll` but
neither refactoring yet, and does not advertise their kinds: they run the model editor, which
the lean build leaves out to stay inside its size budget.

## Library roots (setting)

The directories installed projects are looked for under, besides the well-known library
directories of a workspace folder's project (`.sysand/lib`), are named by a list setting,
`libraryRoots`, read from the same payloads and in the same three shapes as
`strictConformance`:

```json
{ "libraryRoots": ["/path/to/store"] }
{ "sysml": { "libraryRoots": ["vendor/sysml"] } }
{ "sysml.libraryRoots": [] }
```

A relative directory is taken from each workspace folder. An installed project under a root
may be a directory or a project interchange archive (`.kpar`); an archive's model files are
indexed from the archive, named `<archive>.kpar/<member>`, and a malformed archive is passed
over. The list replaces the previous
one; changing it walks the folders again, indexing the projects the new roots hold and
dropping the sources only the old ones contributed, and republishes the diagnostics of every
open document. A value that is not a list of strings is ignored. It corresponds to the
server's `-library-root` flag and `OPENSYSML_LIBRARY_ROOTS`, which set the roots the server
starts with; see [Working inside a package-manager project](../guide/03-command-line.md#working-inside-a-package-manager-project).

## Interface records

A document the server holds but no editor has open — one it read from the disk
for another's diagnostics, or one closed clean — is held as its interface record
when the record cache has one for its bytes: its scopes and symbols without its
tree, and the diagnostics its analysis found, which is what the workspace reports
for it. Opening it, renaming into it, asking for references or a debugger over
it hydrates it — parses it and invalidates what read it, as an edit does —
saving a document writes its record, and closing it unchanged demotes it again.
`sysml-lsp -no-record-cache`, or
`OPENSYSML_RECORD_CACHE=0`, holds every document loaded and writes no record; see
[Interface records](../internals/interface-records.md).

## `opensysml/render` (request)

Renders one view of a document.

```json
{
  "textDocument": { "uri": "file:///tmp/kit.sysml" },
  "view": "KitViews::widgetTree",
  "form": "mermaid"
}
```

| Field | Meaning |
| --- | --- |
| `textDocument.uri` | The document to render. It must be one the session holds — an open document, or a workspace file the server read. |
| `view` | The qualified name of a view the document declares, a pseudo-view (below), or omitted. |
| `form` | `mermaid`, `text`, `markdown`, `dot`, `plantuml`, `d2`, `drawio`, `csv` or `tsv`. Omitted writes the machine form of the rendering's kind: `markdown` for a table or matrix, `mermaid` otherwise. `dot` writes Graphviz DOT for a `tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `requirement`, `definition` or `package` rendering, without needing Graphviz installed; `plantuml` writes PlantUML for those kinds and a `sequence`, without needing a PlantUML jar; `d2` writes a [D2](https://d2lang.com) diagram for a `tree`, `interconnection`, `state`, `action`, `sequence`, `requirement`, `definition` or `package` rendering, without needing `d2`; case and mixed renderings are refused with a typed `WrongFormError`; `csv` and `tsv` write a `table` or matrix rendering as comma- or tab-separated values, a header record of its columns and then one record per row.; `drawio` writes an uncompressed [diagrams.net](https://www.diagrams.net) file for a `tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `requirement`, `definition` or `package` rendering, for draw.io desktop, the web editor and the VS Code draw.io extension ([the draw.io form](../project/view-rendering-forms.md#drawio)) |
| `palette` | Optional. `okabe-ito`, `carbon`, `tableau`, `tol-bright`, `tol-muted`, `tol-light`, `brewer-set2`, `brewer-dark2`, `viridis`, `cividis` or `none` ([the palettes](../project/view-rendering-forms.md#palettes)). Blueprint and Editorial DOT use semantic accents and default to Okabe–Ito; `none` disables palette colour. Other graph forms use keyword-family colours on request. Mermaid sequence diagrams cannot fill individual participants; `text` and `markdown` ignore palettes. For an explicit palette, a server advertising `openSysmlRenderPalette` can return keyword-family `fill` and `border` colours (including for Pilot and Cameo DOT). Blueprint and Editorial DOT do not report their title accents in those fields. |
| `style` | Optional. DOT supports `blueprint` (default), `editorial`, `pilot` (legacy DOT) and `cameo` ([drawing styles](../project/view-rendering-forms.md#style)). Mermaid defaults to `pilot` and draws supported Cameo details without gradients, frame or header tab. PlantUML and D2 note a style other than `pilot` as not represented; `text` and `markdown` ignore it. The result's `style` names the selected style. |
| `ports` | Optional. How much of a part's ports an interconnection or mixed rendering draws: `minimal` (the default), the ports an interconnection edge ends at, each a small square on the part's border named beside it, or `full`, every port a part has, labelled `name : Type`. Other kinds ignore it. |
| `roles` | Optional. How a case rendering draws the actors and subjects of its cases, a name the `openSysmlRenderRoles` capability lists: `separate` (the default) each role of each case a node of its own, `shared` the actors, and the subjects, with the same name and type in several cases one node associated with each of them. The artifact and the `nodes` and `edges` of the result are drawn alike. An unknown name is an error naming the drawings there are. |
| `show` | Optional. The notation elements the SysML v2 notation makes optional that the rendering draws besides the ones its view's rendering shows, each a name the `openSysmlRenderElements` capability lists: `parameter-symbols` (a case's actor, subject and stakeholder parameters on the node's boundary; without them a connection ends at the node itself; an action's parameter pins are always drawn), `port-symbols`, `compartments`, `edge-labels`, `keywords`, `multiplicities`, `typings`, `qualifiers`, `annotations`, or `all`. Port symbols, compartments and keywords are drawn by default; the result's `shown` lists what was drawn. |
| `depth` | Optional. How many levels of nested elements a tree or interconnection rendering draws below each exposed element, overriding the `depth` attribute the view states, on a server advertising the `openSysmlRenderDepth` capability; absent or `0` leaves the view's own depth in force. An element at the bound keeps its compartment rows and ports and carries the detail `nested deeper than N levels; not shown`; the elements directly below the bound are counted once in `notices`. A negative value is refused. |
| `include` | Optional. Qualified names of elements drawn besides what the view exposes, as if the view exposed them too, with the edges between them and the view's own nodes, on a server advertising the `openSysmlRenderInclude` capability; each name is one a node carries in `fqn`, resolved in the requested document first and then among the documents the session holds. Nothing is written to the model: a panel adds and removes included elements on its own. Each node drawn this way is marked `included`; naming what the view already draws changes nothing; a name resolving to no element, or to several documents' declarations, is reported in `notices` and the rest of the rendering stands. An element the rendering's kind draws nothing for is reported as every exposed element of that kind is. |
| `overlay` | Optional. `verdicts` runs the verification cases verifying each requirement of a `requirement` rendering and labels and colours the requirement by their verdicts, each node carrying the worst as `verdict` (`pass`, `inconclusive`, `fail`, `error`). Omitted, nothing runs. Refused on another kind, and when unknown. |
| `linkTemplate` | Optional. Template for source links on diagram elements, with `{file}`, `{line}`, `{col}`, `{qname}` and `{id}` placeholders. `{file}` is the path as loaded. Only on-disk workspace documents are linked; bundled libraries and non-file documents have no source link. |

The VS Code export sends `<uriScheme>://file/{file}:{line}:{col}`. Those links survive in DOT
and PlantUML SVG, but Mermaid CLI 11.16.0's default strict-mode renderer strips them because
their scheme is not HTTP(S).

Omitting `view` renders the view the document declares. If the document declares
several, the request is ambiguous and fails, naming them
(`declares 7 views (KitViews::widgetActions, …); name the one to render`) rather
than picking one. If it declares none, the request fails and points at the pseudo-views.

A `form` the rendering kind cannot be written in (Mermaid for a table or matrix, Markdown for a
diagram, DOT for a table, matrix or sequence, PlantUML or D2 for a table or matrix, D2 for a case or
mixed rendering) is refused, and the reply names the form the kind does use. A `form` that is not
one of the eight is refused, and the reply names all eight. A
`palette` that names none of the eight is refused, and the reply names them
(`unknown palette "rainbow"; the palettes are okabe-ito, …, cividis`). A `style` that is neither is refused likewise
(`unknown drawing style "sketch"; the styles are blueprint, editorial, pilot, cameo`), and a `ports` that is neither
display (`unknown port display "all"; the displays are minimal, full`), and a `show` element that is none
(`unknown notation element "boxes"; the elements are parameter-symbols, …, all`); an `overlay` that is unknown names the overlays there are (`unknown overlay "colours"; the overlays are verdicts`).

**Pseudo-views.** A document that is still being written usually declares no `view`,
so a rendering can be requested as if one had been declared:

| `view` | Renders |
| --- | --- |
| `#tree` | Everything the document declares, as a tree |
| `#interconnection` | …as an interconnection diagram |
| `#state` | …as a state diagram |
| `#action` | …as an action flow |
| `#case` | …as a case diagram |
| `#mixed` | …as a mixed diagram |
| `#sequence` | …as a message sequence |
| `#table` | …as an element table |
| `#matrix` | …as a relationship matrix |
| `#state:Kit::WidgetStates` | One element the document declares, here as a state diagram |
| `#matrix:Kit::System` | One element the document declares, here as a relationship matrix |
| `#case:Kit::Inspection` | One element the document declares, here as a case diagram |
| `#mixed:Kit::Inspection` | One element the document declares, here as a mixed diagram |

A pseudo-view adds nothing to the model and nothing to the symbol index: the
exposed set is passed to the renderer directly, and the result says so in
`stated`, as `no view declared; rendering Kit::WidgetStates directly`.

The result, for `{"view": "KitViews::widgetTree"}` over a document declaring
`part def Widget { part cog : Cog; part gear : Cog; connect cog to gear; }`:

```json
{
  "view": "KitViews::widgetTree",
  "kind": "tree",
  "stated": "",
  "form": "mermaid",
  "artifact": "%% KitViews::widgetTree — tree rendering\nflowchart TD\n  n0[\"«part def»<br>Widget\"]\n  n1[\"«part»<br>cog : Cog\"]\n  n0 --- n1\n  …",
  "nodes": [
    {
      "id": "n0",
      "kind": "part def",
      "name": "Kit::Widget",
      "type": "",
      "detail": "",
      "origin": {
        "uri": "file:///tmp/kit.sysml",
        "range": { "start": { "line": 1, "character": 1 }, "end": { "line": 6, "character": 1 } },
        "selectionRange": { "start": { "line": 1, "character": 10 }, "end": { "line": 1, "character": 16 } },
        "digest": "9b0f3c7a1d2e4f56a7b8c9d0e1f20314"
      }
    },
    {
      "id": "n1",
      "kind": "part",
      "name": "cog",
      "type": "Cog",
      "detail": "",
      "parent": "n0",
      "origin": { "uri": "file:///tmp/kit.sysml", "range": { "…": "…" }, "digest": "9b0f3c7a1d2e4f56a7b8c9d0e1f20314" }
    }
  ],
  "edges": [{ "from": "n0", "to": "n1", "label": "", "kind": "connection" }],
  "notices": [],
  "version": 7
}
```

| Field | Meaning |
| --- | --- |
| `view` | The view rendered, by qualified name; empty for a pseudo-view. |
| `kind` | `tree`, `interconnection`, `state`, `action`, `case`, `mixed`, `sequence`, `table`, `matrix`, `requirement`, `definition` or `package`. |
| `stated` | How the kind was decided — the rendering the view names, the standard view definition it specializes, or that no view was declared. Empty when the view took the default. |
| `direction` | The flow direction the view states with a `DiagramLayout::Arrangement`, its own or that of the view definition it is typed by: `TB`, `BT`, `LR` or `RL`. Absent when none is stated. |
| `artifact` | What to draw or show: a Mermaid diagram, a Graphviz DOT graph, a PlantUML diagram, a D2 diagram, the text form, or a Markdown table or relationship matrix. |
| `textTree` | On a text artifact that writes a node tree: the lines the tree takes, as `{"start", "end"}`, counted from zero with `end` excluded. The header, edges, notes and notices around it are prose, and a multi-line string literal in a row can mimic their layout, so a client that treats the tree apart (highlighting its declarations as SysML) reads this range rather than the artifact's layout. Absent for every other form, and for a table, an empty rendering or a run's timeline. |
| `nodes`, `edges` | What the artifact is made of, so a client can map a click on it back to the source. A node's `kind` is the keyword the notation declares it with (`part def`, `state`), its `name` the qualified name of an element the view exposes or the simple name of one nested in it, its `type` the declared type of a typed usage (`Cog` for `part cog : Cog`, empty otherwise), and its `detail` the notes the artifact draws after the name (`initial`, `already shown`); a client never parses the type out of the detail. A node's `parent` is the node containing it, when one does, and under a `compartments` folding its `compartment` names the compartment of that parent it is drawn as a row of (`attributes`, `parts`, `ports`, ...). An edge's `kind` is `connection`, `transition`, `succession`, `flow`, `composition`, `association`, `include`, `anchor`, `typing`, `specialization` or `reference`. |
| `ports`, `fromPort`, `toPort` | A node's optional `ports` array contains the port pins drawn on it, each with an `id`, `name`, optional `type` and optional `direction` (`in`, `out`, `inout`; omitted for an undirected port). A request's `ports` display controls which pins appear in interconnection and mixed renderings: `minimal` lists pins reached by an interconnection edge, while `full` lists every pin. An edge's optional `fromPort` and `toPort` are the IDs of its endpoint pins in those arrays. |
| `rows`, `columns` | A table or matrix rendering's cells, in place of nodes and edges. Matrix rows are relationship sources, columns are targets, and each cell carries its ordered relationship keywords. |
| `origin` | Where the element was declared, as a document URI, the `range` of the whole declaration and, when the declaration names one, the `selectionRange` of the identifier alone. A client highlights the element whose `range` holds the cursor and navigates to its `selectionRange`, as `textDocument/definition` does. `digest` fingerprints the text the ranges are of, the same for the same text whatever its version: a `setLayout` or `setRoute` of an element another document declares hands it back as its `digest`, with the URI as `declaredIn`, so the target is read in the text it was rendered from or answered `stale`. Every `origin` of one rendering is of the text the rendering was made from, read under one lock, whatever a document holds since. Absent for an element with no locatable declaration: a standard library symbol the index served from its cache, or a step a lowering sequenced without a declaration of its own, carries none rather than a bogus range. |
| `notices` | What the rendering could not represent, as the text form reports it; includes reasoned notices for refused diagram pictures. A result with no node, no edge and no row always carries at least one notice saying why, the same line the text form ends with: the view exposes nothing; every element it exposes is rejected by its filter, naming the filter as written (`every element the view exposes is rejected by its filter @ActionUsage; the rendering is empty`); what it exposes does not resolve (`the view exposes the members of Nowhere, which does not resolve; …`), or is nothing; nothing it exposes is shown by a rendering of this kind; or the view shows pictures alone. When the document has an error, the first error comes first, in the CLI's words (`<file> did not analyse cleanly; nothing was rendered: <line>:<col>: <message>`), since an element the parser could not read is one no view exposes. A client never shows such a result as an empty drawing. |
| `fqn` | On a node: the qualified name `opensysml/applyModelEdit` targets the node's declaration by, each name quoted on its own as the notation spells it, so `'x::y'` (one name) and `x::y` (`y` in `x`) are two targets. A node another document of the workspace declares — a part a view of this document exposes, a state a usage inherits from a definition elsewhere — carries it as any node does when the client advertised `openSysmlCrossDocumentLayout`, and `origin.uri` says which document; a layout on it writes there. To a client that did not, such a node carries its `origin` alone. Absent for a node whose declaration is in no document of the workspace — a library element, a step a lowering sequenced — or is reached only through an unnamed one, so a client offers no edit on it. On an edge: the qualified name of the declaring connection, transition, succession, flow, include, or relationship, absent likewise. |
| `placedAs` | On an inherited node drawn for the owner inheriting it — a role of a case that has it from a case it specializes, a state or step of a behavior that has it from its general — and on the edge joining such a role to its case: `target`, the name a `setLayout` (on an edge, a `setRoute`) targets in place of `fqn` (`Trips::Trip::driver` for `Trips::Base::driver` drawn for `Trip`), and `origin`, where that owner is declared, which the operation hands back as `declaredIn` and `digest`. The `Layout` then names the node as that owner's member and places the node of that owner and of those specializing it, not the declaring owner's or a sibling's; targeting `fqn` places every node no nearer `Layout` does. A `Route` so named steers the edges of the same cases by the same rule. Without a `view` the annotation is stated in that owner's own body, about the member by its name (`metadata DiagramLayout::Layout about driver` in `Trip`), in the document declaring the owner. A member drawn inside a usage that inherits it (`valve` of `part def Tank` drawn in `Plant::tank1 : Tank`) carries a `placedAs` as well, its `target` the member's name through that usage (`Plant::tank1::valve`): a `setLayout` so targeted is about that usage's node alone, and splits its name out of a statement about several usages' (`about Plant::tank1::valve, Plant::tank2::valve`). A swimlane and a `performed by` row stand for a performer, which is neither a member of the action they are drawn in nor the owner of what the lane holds: neither carries a `placedAs` for being drawn there, and an action in a swimlane, with what is nested in it, is named as it is outside one. |
| `declaredHere` | On a node with an `fqn`: `true` when the requested document declares the node. Only such a node takes `rename`, `delete`, `move`, or a member or connection written into it; a node another workspace document declares carries its `fqn` for `setLayout` and `setRoute` alone, and a client offers it nothing else. A server that does not advertise `openSysmlCrossDocumentLayout` never sends it, and names no other document's nodes either, so a client reads its every `fqn` as the requested document's own. |
| `included` | On a node: `true` when the request's `include` drew it rather than the view, so a client can mark it and offer to leave it out again. A node the view's own content draws is never marked, even when `include` names it; one the view's filter conditions reject is drawn in place under its owner by the `include` alone, and is marked. |
| `rank` | On a node a `DiagramLayout::Rank` of the view orders: its place among its siblings, from 1, siblings ranked alike sharing a number. Absent for a node the view does not rank. |
| `notation` | On a node with an `fqn`: the keyword the declaration was written with (`part def`, `port`, `state`), which is the `memberKind` a `move` asks the new owner to admit. |
| `declaration` | On a node or edge a workspace document declares but no qualified name reaches — an unnamed transition, a connection inside an unnamed part — the `range` of that declaration, in place of `fqn`; the range is one of the document `origin.uri` names, this one or, for a client advertising `openSysmlCrossDocumentLayout`, another of the workspace. `opensysml/applyModelEdit`'s `setLayout` and `setRoute` take it, with `declaredIn` when it is another document's, as the target of an inline annotation, since a view body has no name to state one about; no other operation reaches such an element. |
| `owners` | On a node with an `fqn`: the namespaces declaring it, nearest first, each as its `fqn`, whether it is a `feature`, and its `visibility` when hidden, whether or not the view draws them. A client writes a connection into the nearest owner two nodes share, or into the document when they share none, and spells each end from there — through a feature by `.`, into any other namespace by `::` (`tank.fuelOut`, `Car::tank.fuelOut`). Absent for a top-level declaration. |
| `visibility` | On a node with an `fqn`, and on each of its `owners`: `private` or `protected` when the declaration is so, absent when it is public. A path chains only through public members after its first name, so a client offers no connection end whose path from the owner it would be written in passes a hidden one. |
| `palette` | What a diagram of this kind offers to add, in the document's language: `members` are member kinds for `applyModelEdit`'s `addMember`, `connections` are connection kinds for `addConnection`, `typed` are the `members` that may be given a `type`, and `owners` lists, for each member only some bodies declare (`subject`, `actor`, `stakeholder` in a requirement or case, `objective` in a case), the ids of the nodes whose declaration opens such a body — a client offers such a member on those nodes alone, and a member absent from `owners` on every declared node. The same admission decides where a node may be moved: `owners` also lists, under the `notation` of each drawn node that only some bodies declare (`entry action`, `subject`), the nodes that admit it, so a client offers as the new owner of a node the declared nodes, and the document, that its `notation` finds in `owners` — or every one when it is absent. An `interconnection` offers parts, ports, items, attributes and the connection kinds; a `state` diagram states and transitions; an `action` or `sequence` diagram actions, control nodes and successions; a `tree` every kind the language has. Absent for a kind that is not edited from a diagram — a `table`, whose rows name no owner or endpoint to act on, included. |
| `fill`, `border` | On a node, when the request named a `palette`: the `#RRGGBB` colours the palette gives the node's box and its outline, the same the DOT and Mermaid forms draw it with — a definition its keyword family's colour, a usage a lighter tint of it, both lightened until black text reads on them. PlantUML draws the same fill. A `sequence` participant carries `fill` alone when PlantUML fills it; Mermaid sequence diagrams accept a palette but cannot fill individual participants. Absent for a node the palette leaves black and white — a control node, a container drawn around its children (a `tree` fills those too, drawing containment as edges) — and for every node when no palette was named. Blueprint and Editorial DOT palettes colour the title accents, not the node boxes, so they do not populate these fields. A server that does not advertise `openSysmlRenderPalette` never sends them. |
| `nameSynthesized` | On a node: `true` when the model did not give the `name`: a migration made it up for an element its source left unnamed (`MigrationMetadata::SynthesizedName`), or it is the language's own `start` or `done` of an action's flow. Such a name keys the node but a diagram does not show it — the DOT form draws the node unnamed, a control node as its bare symbol. Absent otherwise. An edge whose only text would be such a name carries no `label`, as one the source left unnamed. |
| `x`, `y`, `width`, `height`, `collapsed` | On a node: where the model places it, from a `DiagramLayout::Layout` annotation, in pixels from the canvas's top-left corner with y increasing downward. Absent for a node the model does not place; `width` and `height` only when the annotation sizes it; `collapsed` only when it says so — alone, with no `x` and `y`, for a `Layout` that only folds. |
| `fitted` | On a swimlane the `Layout` about its performer does not place: the performer has several lanes in the view and the `Layout` is the first one's, the outermost and then the first in the view's order, whether that lane is drawn or folded away. A fitted lane is drawn around its nodes and a client does not offer to move it. |
| `route` | On an edge: the waypoints a `DiagramLayout::Route` annotation gives it, as an array of `{"x", "y"}` in the same coordinates. Absent for an edge with none. |
| `style` | On a node or an edge: what a `DiagramLayout::Style` annotation says about how it is drawn — `fill`, `line` and `text` as `#RRGGBB`, `lineWidth` in points, `font`, `fontSize` in points, `bold`, `italic` — each present only when stated. Absent for a node or edge with none. |
| `canvas` | The drawing surface the view states with a `DiagramLayout::Canvas` annotation: its `unit` when given, and `width` and `height` together when the annotation sizes it (an explicit `0` is a size). Absent for a view stating none and for every pseudo-view. |
| `version` | The version of the document the rendering was made from, so a client can tell a rendering of the text it is showing from a stale one. |

A node placed by `metadata Layout about cog { x = 120; y = 80; width = 90; height = 40; }`
in the view's body arrives as
`{ "id": "n1", …, "x": 120, "y": 80, "width": 90, "height": 40 }`; the `artifact`
carries the same geometry in the writer's own notation (`%% layout: n1 x=120 y=80 w=90 h=40`
in Mermaid, `at (120, 80) size 90×40` in text). A client that lets the user drag the
node writes the position back with `opensysml/applyModelEdit`'s `setLayout`, so the
rendering it gets next carries the new `x` and `y`. See
[Diagram layout annotations](../project/diagram-layout-annotations.md) for how a
position is resolved when a view and the element itself both state one.

A view that asks for a rendering this implementation does not produce (`geometry`,
`textual`) fails with the reason, e.g.
`KitViews::widgetGeometry: geometry rendering (view def GeometryView) is not supported`.

## `opensysml/views` (request)

Lists the views a document declares, which is what fills a diagram panel's view
picker.

```json
{ "textDocument": { "uri": "file:///tmp/kit.sysml" } }
```

```json
{
  "views": [
    {
      "name": "KitViews::widgetParts",
      "kind": "interconnection",
      "supported": true,
      "range": { "start": { "line": 8, "character": 1 }, "end": { "line": 10, "character": 2 } },
      "selectionRange": { "start": { "line": 8, "character": 6 }, "end": { "line": 8, "character": 17 } }
    },
    {
      "name": "KitViews::widgetSequence",
      "kind": "sequence",
      "supported": true,
      "range": { "start": { "line": 12, "character": 1 }, "end": { "line": 14, "character": 2 } },
      "selectionRange": { "start": { "line": 12, "character": 6 }, "end": { "line": 12, "character": 20 } }
    },
    {
      "name": "KitViews::widgetGeometry",
      "kind": "geometry",
      "supported": false,
      "reason": "KitViews::widgetGeometry: geometry rendering (view def GeometryView) is not supported",
      "range": { "start": { "line": 16, "character": 1 }, "end": { "line": 18, "character": 2 } },
      "selectionRange": { "start": { "line": 16, "character": 6 }, "end": { "line": 16, "character": 20 } }
    }
  ],
  "pseudoViews": ["#action", "#case", "#interconnection", "#matrix", "#mixed", "#sequence", "#state", "#table", "#tree"]
}
```

Views are listed in qualified-name order. An unsupported one stays in the listing,
with `supported: false` and the reason, so a client can say why it cannot be
drawn instead of hiding it. `pseudoViews` lists the supported `#<kind>` specs
in sorted order; a client can use it to offer pseudo-views without duplicating
the server's list of supported kinds.

`range` is the view's whole declaration in the document and `selectionRange`
its name, in the same positions as every other LSP range, so a client can tell
which view the cursor is in and open that one without asking. The trailing
whitespace between two declarations belongs to neither range. Both fields are
optional: a server that does not locate views omits them, and a client then
falls back to asking.

## `opensysml/relatedElements` (request)

Answers what relates to one element and how, grouped by relationship kind, so a
diagram panel can offer a drawn node's related elements for a rendering's
`include` without editing the view. Served on a server advertising the
`openSysmlRelatedElements` capability, whose value lists the relationship kinds
a result groups by, in listing order.

```json
{ "textDocument": { "uri": "file:///tmp/kit.sysml" }, "element": "Kit::Car" }
```

```json
{
  "element": { "fqn": "Kit::Car", "name": "Car", "kind": "part def", "declaredHere": true, "origin": { "uri": "file:///tmp/kit.sysml", "range": { "start": { "line": 3, "character": 1 }, "end": { "line": 3, "character": 24 } }, "digest": "…" } },
  "groups": [
    { "kind": "generalizations", "label": "Generalizations (specializes, subsets, redefines)", "elements": [ { "fqn": "Kit::Vehicle", "name": "Vehicle", "kind": "part def", "declaredHere": true, "origin": { "…": "…" } } ] },
    { "kind": "typedUsages", "label": "Typed usages (types)", "elements": [ { "fqn": "Kit::car", "name": "car", "kind": "part", "declaredHere": true, "origin": { "…": "…" } } ] },
    { "kind": "owner", "label": "Owner", "elements": [ { "fqn": "Kit", "name": "Kit", "kind": "package", "declaredHere": true, "origin": { "…": "…" } } ] }
  ]
}
```

| Field | Meaning |
| --- | --- |
| `textDocument.uri` | The document the element is named from: one the session holds. |
| `element` | The qualified name of the element, as a rendering's node carries it in `fqn`; resolved in the document first and then among the documents the session holds. An element no held document declares is refused, as is a name several documents declare. |

The result's `element` describes the element asked about and `groups` the
elements related to it, one group per relationship kind relating anything, in
the order the capability lists the kinds: `generalizations` (what the element
specializes, subsets or redefines), `specializations` (what specializes,
subsets or redefines it), `types` (the definitions typing it), `typedUsages`
(the usages it types), `owner`, `ownedMembers`, `connections`, `flows` and
`bindings` (the elements connectors, flows and bindings join it to — the part
an end is written from, `car` of `car.port`) and `successions` (the actions its
owner's successions join it to; a state has no transitions group, being drawn
only within its machine). They are the relationships a
rendering draws edges for, read from the same model information, so including
a listed element draws the edge. Each group has a `label` for a client listing
it, and each element its `fqn` (what `include` takes), `name`, `kind` (the
keyword the notation declares it with), `declaredHere` and `origin` as a
rendering's nodes carry them. An element is listed once per group, never the
element itself, and never an unnamed element or a standard library element: a
rendering draws neither when a view exposes them.

## `opensysml/layout` (request)

Places the boxes of a drawing the client sized itself, with the Graphviz layered
layout the `dot` and `drawio` forms are placed with, so a client drawing a
rendering's `nodes` and `edges` on its own canvas arranges them as those forms
do. Served on a server advertising the `openSysmlLayout` capability; the
WebAssembly language server, which starts no process, does not.

```json
{
  "direction": "LR", "gap": 48, "rankGap": 64, "pad": 16,
  "nodes": [
    { "id": "n0", "width": 120, "height": 44 },
    { "id": "n1", "parent": "n0", "width": 96, "height": 40, "rank": 1 },
    { "id": "n2", "parent": "n0", "width": 96, "height": 40, "rank": 2 }
  ],
  "edges": [ { "from": "n1", "to": "n2" } ]
}
```

```json
{ "boxes": {
    "n0": { "x": 8, "y": 8, "width": 288, "height": 124 },
    "n1": { "x": 24, "y": 76, "width": 96, "height": 40 },
    "n2": { "x": 184, "y": 76, "width": 96, "height": 40 } } }
```

| Field | Meaning |
| --- | --- |
| `direction` | Optional. The way the ranks run: `TB`, `BT`, `LR` or `RL`, as a rendering's `direction` states it; absent is top to bottom. |
| `nodes` | The boxes, in the order the rendering lists them. `id` names a box; `parent` the box it is drawn inside, one naming no box making it a root; `width` and `height` its size in pixels — of a box others name as `parent`, the size of the header kept clear above its members; `beside`, optional, the room in pixels the box keeps clear to its left and its right, over the `gap`, for what the client writes beside it, such as a port's name — a container keeps it all round; `rank` the rendering node's `rank`, absent when it has none. |
| `edges` | Optional. The edges the ranks follow, each `from` one box `to` another; one naming no box is skipped. |
| `gap` | The room left between neighbouring boxes, in pixels; a container keeps it from a box beside it too. |
| `rankGap` | Optional. The room left between ranks where it differs from `gap`. |
| `pad` | The room a container keeps between its border and its members, in pixels. |

The result's `boxes` gives every box by `id`: its top-left corner and size in
whole pixels from the drawing's top-left corner, a leaf at the size sent and a
container grown round its members. The request states no routes: the client
routes its edges over the boxes. Boxes no edge reaches are wrapped into rows
rather than strung along one rank, and ranked siblings keep their order, as in
the server's own forms.

On a host with no Graphviz — no `dot` on `PATH` or at `OPENSYSML_DOT` — the
request succeeds with no `boxes` and `unavailable` saying why, and the client
lays the drawing out itself. A drawing of more than 5,000 nodes or 20,000 edges
(counting the unseen links its ranks ask for, one from each box of a rank to each
of the next), a repeated or empty `id`, a box nested in itself, a size that is not
a length from 0 to 100,000 pixels and an unknown `direction` are refused, with or
without a Graphviz on the host. A layout Graphviz has not finished in 15 seconds, or by the time the
client cancels the request, is stopped and the request fails.

## `opensysml/documents` (request)

Lists the document definitions the workspace holds (the `part def`s
specializing `DocumentQueries::Document`), which is what fills a Render
Document command's picker. It takes no parameters.

```json
{
  "documents": [
    { "name": "Observatory::MassReport", "uri": "file:///tmp/observatory.sysml" }
  ]
}
```

Documents are listed in qualified-name order; `uri` is the file that declares each
one. Standard-library documents are not listed: the listing covers what the
workspace's own files declare.

## `opensysml/renderDocument` (request)

Renders one document definition to Markdown: the document is compiled to a plan,
its queries are executed against the workspace model, and the result is written
the way the REPL's `%render-document` and `sysml -render-document` write it. It is
the same pipeline, run against the same workspace the diagnostics are computed from,
so a cross-document reference links the file name `sysml -render-documents <dir>`
gives its target, tagged where the set would tag it.

```json
{ "name": "Observatory::MassReport" }
```

```json
{ "name": "Observatory::MassReport", "markdown": "# Telescope Mass Report\n…" }
```

`name` is the qualified name of a document definition, as `opensysml/documents`
lists it. An optional `diagramForm`, `"mermaid"`, `"dot"`, `"plantuml"` or `"d2"`, is the form every
graph-shaped diagram block of the document is written in — a ` ```dot ` fence of Graphviz DOT
under `"dot"`, a ` ```plantuml ` fence under `"plantuml"`, a ` ```d2 ` fence under `"d2"`, as
`sysml -render-document -diagram-form dot|plantuml|d2` writes. Omitted, the form is chosen per
diagram as the CLI chooses it: a view some `DiagramLayout::Layout` or `Route` positions is drawn
by Graphviz where it states (inline SVG when `dot` is installed, a ` ```dot ` fence otherwise, and
Mermaid under a visible notice naming the missing tool when it is not), every other graph-shaped
view is a ` ```mermaid ` fence; a table- or matrix-kind view is a pipe table whichever form. Any other value fails the request with the typed
error's message naming the three forms, as does `"dot"` on a document holding a `sequence`
diagram, which has no DOT form. If the name resolves to nothing, names an element that is not a
document, or names a document whose planning or query execution fails, the
request fails with the typed error's message (for example `Observatory::Subsystem
is not a document: one is a part def specializing DocumentQueries::Document`)
rather than crashing or answering with partial output.

An optional `show` array names the [optional notation elements](../project/view-rendering-forms.md#optional-notation-elements) every
diagram draws besides those its view's rendering and its diagram block's `show` attribute show —
`parameter-symbols`, `port-symbols`, `compartments`, `edge-labels`, `keywords`, `multiplicities`,
`typings`, `qualifiers`, `annotations`, or `all` — as `-render-show` does; a name none of them has is an
`InvalidParams` error naming the elements there are.

An optional `linkTemplate` request field applies `{file}`, `{line}`, `{col}`, `{qname}` and `{id}`
to linkable diagram elements. Only on-disk workspace documents are linked; bundled libraries and
non-file documents have no source link.

## `opensysml/stdlibContent` (request)

The server bundles the standard library, so a definition, reference, hover or
rendering origin may land in a library file no client has on disk. Such a
location is reported under the `sysml-stdlib` scheme, whose path is the file's
path within the library, percent-encoded:

```json
{ "uri": "sysml-stdlib:/Kernel%20Libraries/Kernel%20Data%20Type%20Library/ScalarValues.kerml",
  "range": { "start": { "line": 19, "character": 1 }, "end": { "line": 20, "character": 1 } } }
```

That is where `ScalarValues.kerml` declares `datatype Integer specializes Rational;`.

Positions are in UTF-16 code units of the bundled text, as they are for workspace
files. This request serves that text, so a client can show the location:

```json
{ "uri": "sysml-stdlib:/Kernel%20Libraries/Kernel%20Data%20Type%20Library/ScalarValues.kerml" }
```

```json
{ "text": "standard library package ScalarValues {\n\tdoc\n\t/*\n…" }
```

A URI of another scheme, or one naming no library file, fails with an
invalid-params error. A client that opens the document may then send it the
ordinary requests — hover, definition, references, document symbols, semantic
tokens — against the `sysml-stdlib:` URI; the server answers from the bundled
text, so navigation continues from one library file into another. References
list the workspace's uses of a library element and, with the declaration asked
for, its library declaration; uses inside the library itself are not enumerated.
`textDocument/didOpen` and `didClose` for such a URI are accepted and change
nothing: the text a client sends is ignored in favour of the bundled one, and
closing removes nothing from the library. `textDocument/didChange` is refused
with an invalid-request error — reported to the user through `window/showMessage`
as well — and is never applied: the library is read-only.

The VS Code extension registers a content provider for the scheme that calls this
request, so <kbd>Ctrl</kbd>+click on a library name opens the file in a read-only
editor. Another client needs the same: a provider for `sysml-stdlib` documents
that fetches their text with `opensysml/stdlibContent`.

## `opensysml/applyModelEdit` (request)

Computes the text edits that make a document say what a list of model
operations asks, and returns them as a `WorkspaceEdit` for the client to apply.
The server never writes: the client applies the edit to its own buffer, so the
change takes part in the editor's undo history, and the server learns of it
through `textDocument/didChange` like any typed change, re-analyzes, and sends
`opensysml/renderChanged`. A diagram redraws from the changed document, never
from the operation it asked for.

```json
{
  "textDocument": { "uri": "file:///tmp/kit.sysml" },
  "version": 7,
  "operations": [
    { "kind": "addMember", "owner": "Kit::Widget", "memberKind": "part", "name": "axle", "type": "Axle" },
    { "kind": "addConnection", "owner": "Kit::Widget", "memberKind": "connection", "from": "cog", "to": "axle" }
  ]
}
```

| Field | Meaning |
| --- | --- |
| `textDocument.uri` | The document to edit. It must be one the session holds. |
| `version` | The version of the document the operations were read from — for a diagram action, the `version` of the rendering it was taken on. The edit is computed against exactly that text; any other version is answered `stale` (below). |
| `operations` | Applied together, in order, as one edit: either every operation is written or none is. |

The operations are the source-preserving edits the service's
[`ApplyEdits`](wire-contract.md) also performs, here with `kind` naming the
operation and its fields beside it:

| `kind` | Fields | Writes |
| --- | --- | --- |
| `setValue` | `target`, `value` | A new value expression for an attribute, replacing the old one's bytes alone. |
| `rename` | `target`, `newName` | A new name at the declaration and at every reference that writes it, in the document and in every other document of the workspace — respelled as the editor's rename (`textDocument/rename`) respells them: a shorthand redefinition is declaration and reference at one span, a use of an alias keeps the alias. A name a document's prose body links (`[](sysml:telescope.mount)`, the document of `[](sysml:Report::budget)`) is rewritten in the body as well. Refused as `referenced-elsewhere` while the name is written by a document the server cannot rewrite: a bundled library file, or one the index holds without the workspace holding its source. |
| `extractDefinition` | `target`, `newName?` | The usage `target` rewritten as a definition of its kind carrying its types and body, followed by the usage defined by it; `newName` names the definition, by default the usage's name with its initial in upper case. Refused (`move-referenced`) when a name of the workspace would no longer reach what it does, and (`illegal-kind`) for a usage the refactoring does not rewrite. |
| `inlineDefinition` | `target` | The inverse: the one usage the definition `target` defines takes its generals as its types and its body, and the definition is removed. Refused (`illegal-kind`) when anything else names the definition. |
| `addMember` | `owner`, `memberKind`, `name`, `type?`, `multiplicity?`, `value?`, `specializes?` | A member at the end of the owner's body, indented like its neighbors; an owner declared without a body gets one. `memberKind` is a keyword the language declares members with (`part`, `port def`, `state`, `fork`, KerML `feature`); `type` is legal only for a usage, `specializes` only for a definition. A connector definition (`connection def`, `interface def`, `flow def`, KerML `assoc`, `interaction`) is not a member kind: declared by name alone it lacks the ends the analyzer requires, so the request is refused as `illegal-kind`. |
| `addConnection` | `owner`, `memberKind`, `from`, `to`, `name?`, `type?` | A `connection`, `interface`, `allocation`, `binding`, `flow`, `succession` or `transition` (KerML: `connector`, `binding`, `flow`, `succession`) in the owner's body, with `from` and `to` written as they resolve from the owner's scope (`tank.fuelOut`). |
| `delete` | `target`, `cascade?` | The declaration and the trivia that belongs to it — its own line, a line comment after it and the comment block above it. Refused as `delete-referenced` when something still refers to it, in the document or in another of the workspace, unless `cascade` is set, in which case the referring declarations go too — an import of the target, the usage typed by it, whatever refers to those, in whichever workspace document declares them — until nothing left behind refers to anything removed. Refused as `referenced-elsewhere`, cascade or not, while a document the server cannot rewrite (a bundled library file, or one indexed without its source held) refers to anything the delete would remove. |
| `move` | `target`, `owner` | The declaration — with its body, its comments and the trivia a `delete` takes — removed from where it is and written at the end of the owner's body, as an `addMember` would write it, re-indented to its neighbors; an owner declared without a body gets one, and the empty `owner` is the document. Every reference the move would break is respelled to reach the declaration where it now is, by the shortest qualified name that still resolves to it, and an import the move leaves redundant or dangling is dropped or respelled with the rest. The move rewrites its own document only: it is refused as `referenced-elsewhere` while another document of the workspace refers to the target or anything within it. Refused as `owner-inside-target` when the owner is the target or declared within it, as `illegal-kind` when the owner's body does not admit the target's kind (the `palette`'s admission), as `member-name-taken` when the owner already declares the name, and as `move-referenced` when a reference has no spelling that reaches the moved declaration. |
| `setLayout` | `target` or `declaration`, `declaredIn?`, `digest?`, `view?`, `within?`, `rendering?`, `layout?` | The `DiagramLayout::Layout` annotation placing the target: `layout` is `{ "x"?, "y"?, "width"?, "height"?, "collapsed"? }` in the coordinates `opensysml/render` reports, `x` and `y` given together or not at all (neither, with `collapsed` and no size, writes a `Layout` that only folds and places nothing; neither without `collapsed`, or with a size, is refused as `invalid-value`), `width` and `height` likewise. With a `view`, the annotation is stated about the target in that view's body, in the document declaring the view, and places it there alone; without one, it is written inline in the target's own body, in the document declaring the target, and places it in every view that states nothing. An annotation already there is rewritten in place, value by value; a target declared without a body gets one; omitting `layout` removes the annotation with the line it stood on (and the body it alone filled). A `target` that is the performer of a swimlane takes `within`, an array of the qualified names of the nodes that swimlane is drawn in, outermost first (the `fqn` of each node up its `parent` chain, the empty string for a node with none): when the performer has several swimlanes in the `view`, the `Layout` places the first only, so a `setLayout` whose `within` is absent or names the nodes of another lane is refused as `not-drawn` and writes nothing, rather than move a lane the client did not. A performer with one swimlane in the view needs no `within`. Each name stands for the declaration the rendering drew there, whatever namesakes other documents declare. Without a `view` the same holds in the rendering the node was dragged in, which `rendering` names: the pseudo-view asked of `opensysml/render` (`#action:Pkg::run`), read in the edited document, or a view. An inline `setLayout` about an element that performs in several actions and names no `rendering` is refused as `not-drawn`, since some rendering may draw it several lanes; one naming a rendering that draws it no lane, or one, is placed. Refused as `referenced-elsewhere`, naming the file, when the document to write is one the server cannot rewrite: a bundled library file, or one the index holds without the workspace holding its source. |
| `setRoute` | `target` or `declaration`, `declaredIn?`, `digest?`, `view?`, `route?` | The `DiagramLayout::Route` annotation of a connection, transition, succession or flow, `route` being its waypoints as an array of `{"x", "y"}`; `view`, the document written and an omitted or empty `route` mean what they do for `setLayout`. Clearing the `Route` of an edge `placedAs` an inheriting case's, where a general states waypoints, removes no statement: that case's `Route` is left with no waypoint, its own emptied or one added, which is automatic routing for it and its specializations, and the general's keeps steering the other cases. A `setLayout` or `setRoute` through an inheriting owner of a statement about other targets too splits that owner's name out into a statement of its own, the others keeping theirs. |
| `setCanvas` | `target`, `canvas?` | The `DiagramLayout::Canvas` annotation of the view `target` names, written into the view's body in the document declaring it: `{ "unit"?, "width"?, "height"? }`, the sizes together or not at all; omitted, the annotation is removed. Refused as `setLayout` is when that document cannot be rewritten. |
| `setStyle` | `target` or `declaration`, `declaredIn?`, `digest?`, `view?`, `style?` | The `DiagramLayout::Style` annotation of the node or edge the target is drawn as: `style` is `{ "fill"?, "line"?, "text"?, "lineWidth"?, "font"?, "fontSize"?, "bold"?, "italic"? }`, each a colour as `#RRGGBB`, a line thickness in points, a font family, a size in points or a flag; omitted, the annotation is removed. Written, located and refused as `setLayout` is: into the view `view` names, inline into the element's own body when none is. |
| `setNote` | `target` or `declaration`, `declaredIn?`, `digest?`, `view?`, `note?` | The `DiagramLayout::Note` annotation about the node or edge `target` is drawn as, in the body of `view` or inline on the target without one; `target` naming the view itself writes a note about nothing in particular into its body. `note` is `{ "text", "x", "y", "width"?, "height"? }`, the sizes together or not at all; omitted, the annotation is removed. An element may carry several notes, so `declaration` here is the range of the annotation itself — as a rendering reports a note's `origin` — and rewrites or removes that one wherever it is stated, with no `view`. |
| `setPicture` | `target` or `declaration`, `declaredIn?`, `digest?`, `picture?` | The `DiagramLayout::Picture` annotation in the body of the view `target` names, as a `setCanvas` finds its view: `picture` is `{ "location", "x", "y", "width", "height", "alt"?, "above"? }`, the file relative to the view's document; omitted, the annotation is removed. `declaration` is the range of the annotation itself, as for `setNote`. |

`target` and `owner` are qualified names, as `nodes[].fqn` and `nodes[].owners[].fqn` in a
rendering give them, each name quoted on its own where the notation requires it; the empty
`owner` is the document. A `view` is the rendering's `view`; the `target` of a `setRoute`
is the edge's `fqn`. A `setLayout` or `setRoute` may give `declaration`, the node's or
edge's `declaration` range, in place of `target` — one or the other, not both — for an
element no qualified name reaches; such an annotation goes inline, and is refused as
`not-named` with a `view`, whose body could not name what it is about. Either way,
`declaredIn` names the document declaring the target, the node's or edge's `origin.uri`,
with `digest` the `origin.digest` it was rendered with: the document a `declaration` range
is one of, and the one a `target` must be declared in — a namesake another document
declares is refused as `unknown-target`, not placed in its stead. Left out, the requested
document is meant for a range, and any document for a name. A `view`, and the `target`
of a `setCanvas` given no `declaredIn`, name the view the requested document declares when
it declares one — the one a rendering of it shows, whatever namesakes other documents
declare — else the one view of the workspace so named; a namesake that is no view is
passed over, and a name naming no view is refused as `not-a-view`. A `declaredIn` naming a
document the server does not hold, given on an operation other than these two, or naming
another document without a `digest`, is an invalid-params error, as an operation giving
both `target` and `declaration` is. A `setNote` or `setPicture` takes a `declaration` too, the
annotation's own range rather than an element's. No other operation takes a `declaration`. Every target
of a request is read in the text the server holds of its document — the request's
`version` for the requested one, the text `digest` fingerprints for another, which the
answer is `stale` for when that document's text has changed since the rendering, whether
or not a namesake declaration now stands at the range or bears the name: when an earlier
operation of the same request moves or lengthens a declaration, the later one's range
still reaches it, and is refused as `unknown-target` only when the earlier one rewrote the
declaration itself. A `setLayout` followed by a `move` of the same target in one request
places the declaration and moves it as one edit: the annotation's `about` name is respelled
with every other reference, so a client that drops a node on a new owner writes both in the
request the drop makes. The three layout operations write into whichever document of the
workspace declares what holds the annotation — the view for a view-local one and a canvas,
the target for an inline one — whether that is the requested document or another, so a
view exposing another document's parts places them in its own body, and a document drawn
directly places what it draws from another document in that document. They are refused as
`not-a-view` when `view` or a canvas `target` is not a view, `not-exposed` when the view
does not expose the target, `not-drawn` when no rendering the annotation applies in draws
the target as the node or edge it positions, `not-annotated` when there is nothing to
clear, and `referenced-elsewhere` when the document to write is one the server cannot
rewrite. The
result is one of three shapes:

```json
{ "version": 7,
  "edit": { "documentChanges": [ { "textDocument": { "uri": "file:///tmp/kit.sysml", "version": 7 },
                                    "edits": [ { "range": { "…": "…" }, "newText": "  part axle : Axle;\n  connect cog to axle;\n" } ] } ] } }
```

A rename or delete that reaches into other documents, or a layout operation whose
annotation belongs in one, answers one `TextDocumentEdit` per document it rewrites, the
requested document first. A document the operations read a target's declaration in and
leave as it was is answered too, at its version with no `edits`, so that a client pins
the edit to it:

```json
{ "version": 7,
  "edit": { "documentChanges": [
    { "textDocument": { "uri": "file:///tmp/kit.sysml", "version": 7 },
      "edits": [ { "range": { "…": "…" }, "newText": "Cog" } ] },
    { "textDocument": { "uri": "file:///tmp/fleet.sysml", "version": 12 },
      "edits": [ { "range": { "…": "…" }, "newText": "Cog" } ] } ] } }
```

```json
{ "version": 7,
  "refused": [ { "operation": 0, "failure": "result-invalid", "message": "edit introduces 1 error",
                 "diagnostics": [ { "range": { "…": "…" }, "severity": 1, "message": "unresolved name Axle" } ] } ] }
```

```json
{ "version": 8, "stale": true }
```

| Field | Meaning |
| --- | --- |
| `version` | The document version the answer is about. |
| `edit` | A `WorkspaceEdit` with one versioned `TextDocumentEdit` per document the operations rewrite or read a target's declaration in (`declaredIn`) — the requested document first, at the request's `version`; every other document at the version the server holds for it, or `null` for one it read from disk and has no open buffer of. A document the operations leave as it was — the requested one when a layout is written into another document alone, or the one a view-local layout's target is declared in — carries its version and no `edits`. Each document's edits, applied to the version named, produce the text the operations ask for. Every byte outside the edited spans is unchanged: comments, blank lines and indentation survive. The documents are read and the edits computed together, under one lock, so they agree with each other and with the diagnostics the server had published. |
| `refused` | Why nothing was written. `operation` is the index of the operation at fault, or `-1` when the request as a whole was; `failure` is a stable name (`unknown-target`, `invalid-name`, `owner-unknown`, `owner-inside-target`, `illegal-kind`, `member-name-taken`, `rename-referenced`, `delete-referenced`, `move-referenced`, `referenced-elsewhere`, `not-a-view`, `not-exposed`, `not-drawn`, `not-annotated`, `result-invalid`, …); `message` says it in words. `diagnostics` carries the errors the edited text would have had, located in that text; `referring` names the declarations that still refer to a target whose delete was refused, the reference a rename would capture or a move cannot respell, or the declarations of other documents that refer to what a delete or rename would change and the server cannot rewrite, or to what a move would change — a declaration of another document is qualified by that document. `referrers` names the same declarations one by one, each as `{ "name", "uri" }` with the document declaring it, for a client that groups them by file. |
| `stale` | The client's `version` is not the document's; nothing was computed. The operations may name declarations that version no longer has, or namesakes that replaced them, so a client does not resend them at the newer version: it shows the newer text or rendering and lets the action be taken again. |

An edit across documents is all of them or none: a reference the server cannot follow, or
a document the rewrite would leave with an error, refuses the whole request, and no
document's change is answered alone. The request names the requested document's version,
and the digest of each other document a target is declared in; the answer is `stale`
when either does not match what the server holds. The version each other document's
change carries is the one its edits were computed against, and a client applies the edit
only while every document it names is open and still at that version. A document it names
that the client has no buffer of — one the server read from disk, so that its change
carries no version — the client opens first and asks again, so that every document the
answer names is a buffer, versioned and synced to the server. When one has moved on —
typed into while the request was in flight, or opened since the server read it — the
client applies nothing, says which document moved, and lets the action be taken again on
the newer text; a change is never landed on text the server did not see. The VS Code
extension does exactly that, since the language client library applies a
`TextDocumentEdit` without checking its version: it compares the versions and calls
`workspace.applyEdit` in one turn, and VS Code pins each document to the version it holds
at that call, so a document changing before the edit lands makes the call fail rather than
misapply.

An edit is refused, rather than written, whenever the edited document would
parse or analyze with an error the original did not have. The check is the same
one diagnostics come from, so what the panel refuses is exactly what the editor
would have underlined.

## `opensysml/importDiagram` (request)

Imports a diagrams.net (draw.io) file that `opensysml/render` wrote with form `drawio` and a user
edited in draw.io, as the `DiagramLayout` edits `opensysml/applyModelEdit` would write.

```json
{ "textDocument": { "uri": "file:///…/plant.sysml" }, "path": "/…/loop.drawio", "view": "PlantViews::loopView", "dryRun": true }
```

| Field | Meaning |
|---|---|
| `textDocument` | The document the view is rendered through, as `opensysml/render` takes it. |
| `path` / `content` | The draw.io file, by path on the server's host or as its text; one of the two. The compressed form draw.io desktop saves is read as the uncompressed one is. |
| `view` | The view to import when the file has several pages; omitted, the one page's view. With `structure`, also the view a one-page file drawn in draw.io from scratch is drawn into: such a page records no view, and nothing is deleted for what it lacks. |
| `inline` | Write the annotations beside the elements rather than in the view's body (for a node a view nested in the imported one draws, the body of that nested view, which is the one it reads). A `Layout`, `Route` or `Style` the view's body already states about an element is rewritten there, as that is the one the view draws. |
| `structure` | Let the file author the model: shapes and lines drawn in draw.io are declared and elements whose cells were deleted are deleted (see below). Omitted, they are reported as `unknown` and `deleted` and the model keeps its structure. |
| `seed` | The text a document holding nothing but blanks is imported into as if it held it: the view is rendered from it and `edit` writes it with what the file adds, over the document's own text. The document is not changed, and one that holds text is refused. |
| `dryRun` | Echoed in the result; the server never writes files, so a client applying nothing gets the same answer. |

The server renders the view, exports it again as the writer would, and compares the file with
that export cell by cell: only what differs becomes an edit, matched to the model by the `fqn`
each cell carries (edges by their ends and kind, notes and pictures by position). The result lists
the planned `edits` (`kind`, `target`, `label`, `cell`, and `newName` on a `Rename`, which a cell
retyped with only its name changed amounts to; a retyped note is a `Note`, a picture pointed at
another file a `Picture`), what is reported rather than imported — `unmatched` elements the
rendering lacks, `unknown` cells naming no element, `deleted` cells, and `notices` for changes no
annotation carries yet and retypings the rename rule does not cover (a label edited beyond its
name, an invalid or taken name, an emptied note, a picture given embedded data or a file outside
the view's directory) — and either
`edit`, a `WorkspaceEdit` the client
applies as it applies `opensysml/applyModelEdit`'s, or `refused`, the planned edit the model
editor refused and why. An untouched export answers no edits and no `edit`.

With `structure` set, the structural edits come first in `edits`, each with the `kind` `add`,
`connect` or `delete`, a `target` describing it (`add part valve to Plant::Loop`) and the `cell`
it was read from: a shape labelled `«kind» name` or `kind name`, a named shape of the draw.io
shape library (an `<object>` whose `kind` is its only stamp; its whole label is the name, several
words as one quoted name) or a copy of an exported shape
retyped to a new name is declared in the element it is drawn inside, or in the namespace of the
elements the view draws at its top; a line between two elements is declared as a `connection` (a
`transition` between states, a `succession` between actions, or the kind its label states as
`«kind» name` or its library stamp names) in the innermost namespace holding both ends; an element none of whose cells the
file kept, or a named connection, transition, succession, flow or binding whose line it dropped,
is deleted without cascading — and only when the file's cells record the render options the
import renders with; otherwise the missing cells stay in `deleted` with a notice. A structural edit the model editor refuses — an unknown kind, a
taken name, an element something still refers to — and a shape or line that declares nothing are
listed in `notices`, and the rest is imported.

```json
{ "view": "PlantViews::loopView", "dryRun": true, "version": 3,
  "edits": [{ "kind": "Layout", "target": "Plant::Loop::pump", "label": "«part»\npump : Pump", "cell": "n2" },
            { "kind": "Rename", "target": "Plant::Loop::tank", "newName": "reservoir", "label": "«part»\nreservoir : Tank", "cell": "n3" }],
  "edit": { "documentChanges": [ … ] } }
```

## `opensysml/renderChanged` (notification, server → client)

```json
{ "textDocument": { "uri": "file:///tmp/kit.sysml" }, "version": 8 }
```

Sent after the analysis that publishes the document's diagnostics, so a client
sees the diagnostics of a version before the notification for it. It is
debounced on the same window the cross-document diagnostics sweep uses, so a burst
of keystrokes costs one notification rather than one per keystroke.

It carries no rendering: the client responds with a fresh `opensysml/render` if it
is showing the document, and does nothing if it is not. This keeps a large
diagram off the wire for a panel nobody is looking at.

## `opensysml/debug/*` (requests)

Runs the state machine or action flow a `state` or `action` rendering draws,
with the same executors the REPL's [`%state` and `%action`
debuggers](repl-commands.md) use, and reports where it stands in the IDs of
that rendering: the `id` of each node and the position of each edge in the
`opensysml/render` result. A client that drew the result overlays the execution
on it — fills the active states, places a token on each node one sits at, flashes
the edges just taken — without a mapping of its own.

Every request answers a *snapshot* (below). A session runs in a runtime built
from the workspace as it is when the session starts, so later edits do not move
the behavior underneath it; see `opensysml/debugChanged` for what an edit does.

### `opensysml/debug/start`

```json
{
  "textDocument": { "uri": "file:///tmp/lander.sysml" },
  "view": "LanderViews::descentStates",
  "target": "Lander::Descent",
  "object": "Lander::lander"
}
```

`view` is a view the document declares, or a built-in `#` view, as for
`opensysml/render`; it must render a `state` or `action` kind. `target` is the
qualified name of the state machine or action the rendering draws — a `state def`
or `state` usage for a state rendering, an `action def` or `action` usage for an
action one. Both are looked up in the document first, then among the other
documents of the workspace, since a view usually exposes a behavior another file
declares; a qualified name two documents declare is refused as ambiguous. `object`,
optional, names an object — a `part`, `item` or `occurrence`
definition or usage, looked up the same way; when it is given the object is instantiated first and
performs the behavior, so `send … via` and references to the performer's
features resolve the way they do
under `%instantiate`. An object whose type exhibits or performs the target
already runs it once instantiated, and the session debugs that running behavior
rather than starting a second one beside it; a type running the target under
several usages is refused with `InvalidParams` until `target` names the usage,
as `%state` refuses it. Without an object the behavior runs on its own.

The answer is the initial snapshot: the machine in the state its entry transition
selects, or the action's first token on its start node. The rendering it is
reported in and the runtime it runs in come from one reading of the workspace,
so its `version` is the document version both were built from; an edit that
lands while the session is being built is handled as `opensysml/debugChanged`
describes — the snapshot is answered under the new IDs, or the start is refused
with `InvalidParams` when the edit rewrote the behavior. Errors are answered with
`InvalidParams` when the request itself is wrong — a view of another kind, a
target no document declares or that is not a behavior the kind draws, an
object that does not exist or is no object (an attribute, a package, a behavior)
— and as a plain error when the object cannot be instantiated or the behavior
cannot be initialized (no entry transition, an initial node the flow lacks).

### `opensysml/debug/step`, `opensysml/debug/continue`, `opensysml/debug/stop`

```json
{ "session": "debug-1" }
```

`step` moves the behavior by one step: for an action, one token move (a token
leaving a node, a fork spawning its branches, a join firing); for a state machine,
the next of a change condition firing, an event being dispatched, or a round of
`do` behaviors, in that order of preference — the same step `%state` takes, so
an event due later is dispatched too, and the clock moves to its instant. A
step that finds nothing to do leaves the machine `suspended` (quiescent) or an
action `waiting` on the clock.

`continue` runs until the behavior completes, waits for something the clock or a
signal must bring, reaches a breakpoint, or spends the runtime's step budget,
which it reports as a failure. The clock does not move: a behavior waiting on
`accept after` stays `waiting` until `advance`, a machine whose only pending
event is due later included.

`stop` ends the session and releases its runtime. The session's ID is then
unknown to the server, and any request naming it is answered with
`InvalidParams`.

The server holds at most eight sessions. A `start` beyond that ends the one
longest without a request, as `stop` would, and sends its last snapshot, `ended`
with the `reason`, as `opensysml/debugChanged`.

### `opensysml/debug/send`

```json
{ "session": "debug-1", "signal": "Lander::Abort", "args": { "reason": "\"fuel\"", "level": "1 + 2" } }
```

Posts a signal to the behavior, as `%send` does. `signal` is a name, qualified
or not, resolved from the target's own scope the way an `accept` written in its
body resolves it — so a `Go` the target's package declares is meant over a `Go`
declared earlier elsewhere; a name that resolves to nothing is delivered by name
alone and may carry no arguments. Each argument is a SysML expression evaluated
in the same scope, bound to the signal feature it is keyed by. A signal the behavior
accepts nowhere it now stands is refused with `InvalidParams` rather than queued
to be lost; an accepted one is queued, and the next `step` or `continue`
delivers it.

### `opensysml/debug/advance`

```json
{ "session": "debug-1", "time": 5 }
```

Moves the runtime's clock forward by `time`, a finite duration of at least 0 in
the clock's units, dispatching what falls due on the way: timed transitions
fire, `accept after` waits end and the tokens move on. A breakpoint reached on
the way stops the advance short, the clock held at the instant it was reached,
and the rest of the duration is for the next `advance`. A `time` that is
omitted, `null`, negative, infinite or not a number is refused with
`InvalidParams`; an explicit `0` is a valid advance that leaves the clock where
it stands.

### `opensysml/debug/breakpoints`

```json
{ "session": "debug-1", "nodeIds": ["n4", "n7"] }
```

Replaces the session's breakpoints with the nodes named, by the `id` of the
render result the snapshot's `version` refers to. A node the rendering does not
draw, or that draws nothing that runs — the root, a title — is refused with
`InvalidParams`, and the breakpoints stand as they were. A run (`step`,
`continue`, `advance`) stops when a token arrives at a breakpoint node, a
breakpoint state becomes active, or a transition routes through a breakpoint
pseudostate — as the dispatch completes, so a state left again at the same
instant is paused on too; the snapshot then reports `suspended` with `pausedAt`
naming the node, and the next run resumes past it — also when the breakpoints
are set again meanwhile (an action breakpoint removed and then set again does
stop the token held there once more). Breakpoints are kept on the runtime node — the one
drawing of it named, where nested flows draw a declaration more than once — so
they follow a node whose `id` changes when the rendering is redrawn.

### The snapshot

```json
{
  "protocol": 1,
  "session": "debug-1",
  "kind": "state",
  "view": "LanderViews::descentStates",
  "target": "Lander::Descent",
  "object": "Lander::lander",
  "root": "n0",
  "version": 3,
  "revision": 7,
  "state": "suspended",
  "reason": "paused at breakpoint braking",
  "time": 5,
  "tokens": [],
  "activeStates": ["n2", "n4", "n9"],
  "taken": [ { "index": 3, "from": "n3", "to": "n4" } ],
  "queue": [ { "event": "Touchdown", "at": 12.5 } ],
  "breakpoints": ["n4"],
  "pausedAt": "n4",
  "notes": []
}
```

| Field | Meaning |
|---|---|
| `protocol` | The version of this shape, `1`. It moves when a field a client relies on changes meaning. |
| `session` | The session's ID, to name in later requests. |
| `kind` | `state` or `action`. |
| `view`, `target`, `object` | What was started, `target` and `object` as qualified names. `object` is absent when none performs the behavior. |
| `root` | The `id` of the node drawing the behavior itself. |
| `version` | The document version whose `opensysml/render` result the IDs below belong to, as that result's `version` reports it. |
| `revision` | The snapshot's number in the session, from 1 up: every answer and every `debugChanged` notification takes the next. A client keeps the highest it has seen and drops any lower one that arrives after it — a notification captured as an edit moved the session can reach the client after the answer to a request that ran the session on. |
| `state` | `ready` for a behavior not yet initialized, `running` while there is work at the current instant, `waiting` for a behavior parked on the clock or a signal, `suspended` for one stopped at a breakpoint or a quiescent machine, `completed` for a behavior that reached its end, `terminated` for one a `terminate` ended before it (a state machine whose transition reached a terminate action has no active state), `failed`, or `ended` for a session that is over. |
| `reason` | Why, for `waiting`, `suspended`, `failed` and `ended`: what is waited for, the breakpoint, the runtime's error, or why the session ended. |
| `time` | The runtime clock's current instant. |
| `tokens` | Of an action: each control token, with `id`, the `node` it is at, `placed` (false when it runs somewhere the rendering does not draw — a statement inside a node, a flow deeper than the rendering lowers — and `node` is the innermost drawn node around it), `via` (the edge it arrived by), `awaiting` (the join edges it still waits for), `waiting` (the signal or instant an `accept` parks it on) and `due` (the instant a timed wait ends). Empty for a machine. |
| `activeStates` | Of a machine: the `id` of every active state — each state a token sits in with the composite states and regions enclosing it, outermost first, region by region — so a client fills them all without walking the rendering's nesting. Empty for an action. |
| `taken` | The edges traversed since the previous snapshot, in order: the transitions a machine fired, or the successions tokens moved along. Each is its `index` among the render result's edges, with `from` and `to` for a client keyed by endpoints. |
| `queue` | Events the behavior has yet to take: a machine's queued events with the instant each is due `at`, and messages `pending` on the runtime's bus. |
| `breakpoints` | The breakpoint nodes, by `id`, sorted. |
| `pausedAt` | The breakpoint node the last run stopped at; absent when it stopped for another reason. |
| `notes` | What the runtime noted about the last request's run without changing it — a choice it made among enabled alternatives, a guard it could not evaluate — one trace line each, as the REPL prints them. |
| `results` | Of a completed action: the values its features hold at the end, by name, each formatted as the REPL prints a value. Absent otherwise. |

`tokens`, `activeStates`, `taken`, `queue`, `breakpoints` and `notes` are always
present, empty when there is nothing to report, so a client need not test for
absence.

### `opensysml/debugChanged` (notification, server → client)

Carries a snapshot, sent when a document change moved a session or a `start`
ended one to stay within the server's limit. An edit that
leaves as they were the declarations the run reads — the target's, the
performer's when there is one, and every declaration those name and the named
name in turn: the definitions a machine, its states or its performer specialize
or are typed by, the actions an action invokes, the signal definitions its
triggers accept, the types of the performer's features, the attributes a guard
or an effect names in other packages, and the definition and values a `send`
named — keeps the session running; a redraw of the view gives the nodes new IDs,
so the notification carries the snapshot in the fresh IDs at the new `version`,
a pause reached at a breakpoint still standing and its `pausedAt` moved too. The
notification is captured as the edit is applied but may be delivered after the
answer to a request the client sent meanwhile, so it can be the older of the
two: compare `revision`, not arrival order.
An edit that rewrites or removes any of those declarations, that makes the run
read a declaration it did not (a definition declared nearer now shadows the one
a specialization resolved to), that rewrites or removes the declared view — even
one that still draws the target — that makes the view render another kind or
stop drawing the target, or closing the document — the view's, the target's or
the object's, when another declares them — ends the session: the snapshot
reports `ended` with the `reason`, and the session's runtime is released. A
library's declarations are not watched, as no edit reaches them. A `send` whose
signal or arguments name a declaration the run had not read checks it the same
way, and answers the `ended` snapshot instead of posting when it was edited
since the session began. A pseudo-view has no declaration to rewrite, so a
session on one ends only for the other reasons. Shutting the server down ends
every session the same way.

The notification is sent after the workspace has taken the change, and is not
debounced: a client keeps the last snapshot it received for each session. Like
`opensysml/renderChanged`, it is best-effort — a client that missed one learns
the current IDs from its next request's answer.

## Trying it by hand

The protocol is JSON-RPC over stdio, so the methods can be driven without an
editor: send `initialize`, then `textDocument/didOpen`, then:

```
→ opensysml/render  { "textDocument": { "uri": "file:///tmp/kit.sysml" }, "view": "#tree" }
← { "view": "", "kind": "tree",
    "stated": "no view declared; rendering /tmp/kit.sysml directly",
    "form": "mermaid",
    "artifact": "%%  — tree rendering (no view declared; …)\nflowchart TD\n  n0[\"«part def»<br>Widget\"]\n…",
    "nodes": [ … ], "edges": [ … ], "notices": [], "version": 1 }
```

The VS Code extension's diagram panel is the reference client; see
[the editors guide](../guide/08-editors.md#the-diagram-panel). The Emacs package's
view buffer is a second one, drawing the `nodes`, `edges` and `rows` as text rather
than the artifact — see [the editors guide](../guide/08-editors.md#emacs).
