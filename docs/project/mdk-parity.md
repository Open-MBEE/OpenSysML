# Magic MDK against OpenMBEE MDK: the capability matrix

Magic MDK (`editors/mdk/`) is positioned as the successor to OpenMBEE's Model Development
Kit ([Open-MBEE/mdk](https://github.com/Open-MBEE/mdk)) for Cameo Systems Modeler users moving to
SysML v2. This record lists what MDK does, what OpenSysML has today for each capability — in the
plugin, in the engine, or nowhere yet — and the order in which the gaps are being closed. It is
the backlog for the parity work and is updated as each row moves; nothing here claims parity
that the code does not have.

MDK's feature set is read from its `develop` source and user documentation. Its two centres of
gravity are **model synchronisation with MMS/Flexo** (commit, update, branches, the
sync-status and validation windows) and **DocGen** (view/viewpoint documents from the model to
DocBook, PDF and View Editor). Around them sit a validation suite with fix actions, element
operations (JSON export/import, reference tree), and a headless command line.

## Status vocabulary

| Status | Meaning |
| --- | --- |
| **Implemented** | the plugin offers it to a Cameo user today |
| **Bridged** | available through MDK's own extension point, so only where MDK is still installed |
| **Partial** | the engine or client has the substance; the plugin surface, or a piece of the semantics, is missing |
| **Not yet** | nothing in OpenSysML serves this |

## The matrix

| MDK capability | What MDK does | OpenSysML today | Status | Order |
| --- | --- | --- | --- | --- |
| Execution and verification | — (MDK executes nothing; the Cameo Simulation Toolkit does) | Instantiate, Execute action, Execute state, Verify, Evaluate calc, Run analysis from the browser and diagram context menus; results window; validation annotations on the elements | **Implemented** | — |
| DocGen «JavaExtension» queries | user-written `Query` classes loaded from `extensions/` into a document | one query per OpenSysML operation, rendered as DocBook summary, outcome and diagnostic tables and schedules; stereotypes created on demand | **Bridged** | — |
| DocGen documents from views and viewpoints | SysML v1 views/viewpoints with the DocGen expression library (sections, paragraphs, tables, images, filters) → DocBook → PDF, and View Editor | SysML v2 views, viewpoints and renderings → Markdown, HTML and PDF in the engine (`internal/doc`, `sysml -render-document`); the queries behind them run from Cameo — *Run query* on a `DocumentQueries::Query` definition of a v2 project, or on the DocGen table, list or «Document» of a v1 project the migration wrote over one, with the bindings asked for and the rows shown as a table, selectable and annotated, and a query's path or model error shown per failure and annotated on the element the path stopped at — and the `RunQuery` DocGen extension renders those rows as a DocBook table, and those failures in its outcome table, inside an MDK document; *Render document…* on a v2 `DocumentQueries::Document`, or on a v1 DocGen «Document» through the definition the migration wrote for it, writes Markdown and HTML and opens the folder; PDF and View Editor are not reachable from Cameo | **Partial** (queries and Markdown/HTML documents **Implemented**, the `RunQuery` extension **Bridged**, PDF not reachable) | 1 |
| Query answers as model elements | — (a DocGen query's result exists only in the generated document) | every *Run query* answer written as a `QVTSView::QueryResult` view in a `.result.sysml` file beside the project or its export — selected elements exposed, query, source, outcome and provenance as attributes, path and model errors included; *Render document…* renders such a view; the `RunQuery` extension's `view` tag adds it to an MDK document as text or as rendered tables | **Implemented** (the extension **Bridged**) | — |
| Publish the model to MMS/Flexo | *Commit* of the project's elements as MMS JSON, per project and per branch | *Publish to SysML v2 API…* on the context menu: the project (a v1 project migrated first) is converted to the API's JSON and committed to a project branch of a SysML v2 API server such as Flexo MMS — one commit of what the branch lacks or holds differently, deletions on request, a moved branch refused (`editors/mdk/README.md` § Publish to a SysML v2 API server). Tested against an in-process API server and run by hand against a local Flexo MMS stack; not yet run in a licensed Cameo | **Partial** | 2 |
| Pull the model from MMS/Flexo | *Update from MMS* of the project's elements | *Pull from SysML v2 API…* on the context menu: the elements a project branch of any SysML v2 API server holds are read, converted from the API's JSON to the textual notation, and imported into a v2 project through Cameo's textual import or saved as a `.sysml` file (`editors/mdk/README.md` § Pull from a SysML v2 API server). The whole branch, with no comparison against the project. Tested against an in-process API server; not yet run in a licensed Cameo | **Partial** | 4 |
| Validate the model against MMS and fix | element-by-element diff between Cameo and MMS, listed in a validation window with *Commit*/*Update* fixes | nothing: no element-level diff, no update from Flexo into Cameo | **Not yet** | 4 |
| Branches, tags and project mounts in MMS | create/switch MMS branches and tags, keep mounted modules in sync | nothing | **Not yet** | 4 |
| Sync-status indicators | stereotype-driven markers for elements pending sync | nothing | **Not yet** | 4 |
| Validation suite with fix actions | `ValidationSuite`/`ValidationRule` windows, each violation with fix actions | tiered validation in the engine (`internal/check`) with workspace edits for fixes; the plugin shows run diagnostics in its results window and as annotations, but exposes neither a standalone *Validate* nor fixes | **Partial** | 3 |
| Export the project as SysML v2 text, diagrams included | — (MDK exports MMS JSON, not SysML v2; on 2026x the vendor's *File ▸ Export To ▸ SysML v2 Textual Notation* writes a v2 project's text, without diagram geometry, and its v1→v2 transformation does not migrate diagrams) | *Export as SysML v2…* on the context menu: a v1 project is migrated with every diagram laid out as a view — `DiagramLayout` metadata from the project's own diagram symbols, or from an MTIP export when one is chosen — and the migration report written beside the file; a v2 project's text is written as the tool exports it, so far without geometry (`docs/internals/design/mdk-mtip.md` §6) | **Implemented** (v1); **Partial** (v2 geometry) | 6 |
| MTIP: HUDS XML export and import | — (OpenMBEE's separate MTIP plugin, [Open-MBEE/mtip-cameo](https://github.com/Open-MBEE/mtip-cameo), exports and imports whole or partial models as HUDS XML, between Cameo and other tools) | the migrator reads the diagram layer of a HUDS export as a layout augment (`-layout`, `MigrationOptions.withLayoutFile`, the export action's MTIP prompt); nothing writes HUDS and nothing imports it into Cameo — port, bridge or own writer is the open decision in `docs/internals/design/mdk-mtip.md` | **Partial** | 6 |
| Element JSON export and import | *Export to MMS JSON* / *Import from JSON* on a selection | `Convert` between notation, XMI, RDF and the SysML v2 API JSON in the service; reachable from Cameo for a whole model only, through *Publish to* and *Pull from SysML v2 API…* | **Partial** | 5 |
| Reference tree | a browser of outgoing references from an element | nothing in the plugin; the engine's query layer resolves references | **Partial** | 5 |
| Headless command line | `AutomatedViewGeneration`, `AutomatedCommitter` (Cameo command-line plugin classes) | the service and `sysml` CLI run headless, outside Cameo; no `ProjectCommandLine` entry point in the plugin | **Partial** | 5 |
| Options pane | *Options ▸ Environment ▸ MDK* (MMS URL, credentials, logging) | none; the plugin finds its binary beside itself and needs no configuration | **Not yet** | 3 |
| User scripts | Jython/Groovy «UserScript» queries | none planned; the bridge's Java queries and the engine's analysis framework cover the scripted-report use | **Not yet** | — |

## The order, and why

1. **SysML v2 documents in Cameo.** *Render document…* renders a v2 document, a migrated v1
   DocGen «Document» or a `QVTSView::QueryResult` view as Markdown and HTML and opens the folder,
   and *Run query* writes each answer as such a view. What is left is PDF, whose converters the
   plugin does not ship, and rendering a v2 view or viewpoint that is not a
   `DocumentQueries::Document`. This is DocGen's purpose for v2 models and needs nothing from MMS.
2. **Publish to Flexo.** Built as *Publish to SysML v2 API…*: the plugin converts the model
   to the API's JSON and commits it to a project branch through the standard SysML v2 API,
   which Flexo MMS serves. What remains is a run of the action in a licensed Cameo, and the options pane the next row also needs (the server is asked for in the
   action's dialog until then).
3. **Validation suite and options.** A *Validate with OpenSysML* action that runs the engine's
   validation tiers over the exported model and lands each diagnostic in Cameo's validation
   window, with the engine's workspace edits offered as fix actions where the edit maps back to a
   Cameo element; and the *Options ▸ Environment* pane for the Flexo endpoint. One to two
   sessions; the mapping of a textual edit onto a v1 element is the hard part and v2 projects
   come first.
4. **Two-way synchronisation.** *Pull from SysML v2 API…* brings a whole branch into a v2
   project or a file. What remains is the element-level diff between the Cameo project and
   Flexo, with update of the elements that differ, branches and tags, mounts, and sync-status
   markers. This is MDK's largest
   subsystem and depends on the SysML v2 API's element model in Flexo; it is not a single
   session and should be designed in its own note before it is built.
5. **Element operations and the command line.** JSON export/import of a selection through
   `Convert`, a reference tree over the engine's query layer, and `ProjectCommandLine` entry
   points for unattended document generation and publishing. Each is small once rows 1–3 exist.
6. **Diagram geometry for v2 projects, and MTIP.** The export action gives a v1 project its
   views' geometry for free, from the `.mdzip`'s own symbol streams; a v2 project's textual
   export carries none, and whether the OpenAPI exposes a v2 diagram's symbols is unverified.
   MTIP's HUDS export and import are a transfer format of their own, with a reader for the
   diagram layer already in the migrator. Both are designed in
   [mdk-mtip.md](../internals/design/mdk-mtip.md), which leaves open whether the plugin ports
   MTIP, bridges to an installed copy, or writes HUDS itself; the identity each needs (the
   `xmi:id` the migration report keeps against the v2 name) is the one row 4 needs as well.

## What will not be ported

- **MDK's SysML v1 DocGen expression library.** OpenSysML renders documents from SysML v2 views;
  a v1 project is migrated first (`docs/reference/sysml-v1-migration.md`). Where MDK is
  installed its DocGen keeps working and the bridge adds OpenSysML to it.
- **Jython and Groovy user scripts.** The analysis framework and Java extension queries cover
  the use, without a second interpreter in the plugin.

## Verification status

The plugin and the bridge compile against stubs and pass their unit tests in CI; nothing in
`editors/mdk/` has yet run inside a licensed Cameo or beside an installed MDK, which the design
note records in detail (`docs/internals/design/mdk-plugin.md`). Each row above moves to
**Implemented** only when the feature has been exercised in Cameo.
