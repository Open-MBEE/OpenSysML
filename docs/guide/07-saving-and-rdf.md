# 7. Saving, and converting to RDF

A model can be written in two forms, SysML v2 notation (`.sysml`, `.kerml`) and RDF in
Turtle (`.ttl`), and converted between them from the REPL, the command line or over gRPC. JSON
is not involved anywhere in this path, not even as an intermediate form.

The vocabulary each triple uses, and the constructs the mapping does not cover, are documented
in [reference/rdf-mapping.md](../reference/rdf-mapping.md).

> **RDF conversion is experimental.** It covers model structure and the behavior written in model
> bodies, refuses any construct it cannot write back, and does not yet read
> every graph another tool writes. Every run that converts RDF prints a note saying so. Saving to `.sysml` or
> `.kerml` is stable and exact. See
> [reference/rdf-mapping.md § Status](../reference/rdf-mapping.md#status-experimental).

## Saving a session

`%save` writes the session out, choosing the format from the file extension: `.sysml` for
notation and `.ttl` for RDF Turtle.

```bash
sysml> package Demo { private import ScalarValues::*; part def Vehicle { attribute mass : Real = 1500.0; } }
✓ package Demo

sysml> %save my_model.sysml
saved 102 bytes of sysml to my_model.sysml

sysml> %save my_model.ttl
note: RDF conversion — Turtle and the API's JSON element form alike — is experimental: the mapping covers model structure and the behavior its bodies state, refuses what it cannot write back, and does not yet read every graph another tool writes; see docs/reference/rdf-mapping.md § Status
saved 6971 bytes of ttl to my_model.ttl
```

A leading `~` is expanded. An existing file is replaced (and the replacement is reported), and the
write is atomic, so an interrupted save leaves the previous file intact. An existing file keeps
its permissions, and a symlink is written through rather than replaced.

A session that does not fully parse is still saved as notation. The file contains the text you
typed, re-indented, so the syntax errors are reported as warnings and no work is left stranded in
the REPL.

```bash
sysml> package Demo {
  ...>   part def Vehicle;
  ...>   ???
  ...> }
3:3: error[syntax]: expected a namespace member
  ???
  ^~
sysml> %save my_model.sysml
warning: <session>: 1 syntax error(s):
  3:3: expected a namespace member
warning: the file is saved as typed; fix these and save again
saved 47 bytes of sysml to my_model.sysml
```

Saving to `.ttl` still refuses such a session, because a graph built from a tree the parser
only partly recovered would silently drop declarations. `sysml -convert` behaves the same way,
since in that case the source already exists on disk.

The same conversion is available without starting the REPL:

```bash
$ sysml my_model.sysml -convert ttl -o my_model.ttl   # notation to RDF
$ sysml my_model.ttl -convert sysml -o back.sysml      # RDF to notation
$ sysml my_model.sysml -convert ttl                    # to stdout
```

The model is given the same way as in every other use of the command, and `-convert` names the
target format.

## Converting from the command line

```bash
sysml model.sysml -convert ttl -o model.ttl     # notation to RDF
sysml model.ttl -convert sysml -o model.sysml   # RDF to notation
sysml model.sysml -convert ttl                  # to stdout
```

The model is a positional argument, as in every other mode of the command, and `-convert` names
the target format. Flags can go before or after the model.

The input format is inferred from the file extension. If the extension is missing or
unrecognized, say what it is with `-from`:

```bash
sysml input.txt -convert ttl -from sysml
```

`-convert` and `-from` accept `sysml`, `kerml`, `text`, `ttl`, `turtle` and `rdf`; `-from` also
accepts `xmi` (or `uml`, `mdzip`) for a SysML v1 model exported as OMG XMI, an Eclipse `.uml`
file or a zip archive holding the XMI (a MagicDraw/Cameo `.mdzip` project). Such a model is
not converted but *migrated*: `-convert` refuses it and names the `-migrate` command to run
instead, which reports every element it maps, approximates or leaves behind — an experimental
path, and every run that takes it says so on stderr; [chapter 11](11-migrating-from-sysml-v1.md)
walks one through, and [SysML v1 migration](../reference/sysml-v1-migration.md) states the
mapping. The output path
plays no part in choosing the format, so a destination without an extension, such as `-o /dev/null`
or a FIFO, needs no extra flags.

Converting to the same format rewrites the input: notation is reformatted, and
Turtle is normalized (prefixes sorted, predicates grouped by subject). Reformatting notation
lays the statements out: in a body that holds statements, each statement and the closing `}`
start a new line, and each level is indented, so a model generated on one line comes back one
statement per line. No line break is added:

- before what goes on after a `}` or `;`, as in `} else {`, `} until done;`, `} then action c;`
  and `entry; then Off;`;
- before a `//` or `//* */` note that follows a `{`, `}` or `;`, as in `} // end`;
- in a body that is empty, holds only comments (`action a { /* later */ }`) or holds only an
  expression (`assert constraint { x > 0 }`);
- in the body of an expression (`->forAll { in x; ... }`).

Reformatting changes only white space and line endings: every name, keyword, symbol, literal,
comment and note stays, in the same order and with the same text, apart from the line endings and
indentation inside a multi-line comment or note. Between tokens, a line break written as LF or CRLF
is kept, while a carriage return alone counts as a space. Consecutive blank lines are reduced to
one; a single blank line right after a `//` note is removed, and so are blank lines at the start
and end of the file. The output ends with one newline, or is empty when the input is empty or
holds only white space.

#### Canonical spacing

Between two tokens on a line the formatter writes one canonical spacing, whatever the author
wrote, so every surface that formats — `-convert sysml`, Format Document, the syntax service —
gives the same text:

| Rule | Example |
|---|---|
| One space before `{`, and inside a one-line body; an empty body is `{}` | `part def A {}`, `enum def C { red; green; }` |
| One space around `:`, `:>`, `:>>`, `::>`, `=`, `:=` and `=>` | `part x : A :> y = z;` |
| One space around a binary operator, except a power | `a + b * c`, `x == y`, `r^2`, `r**2` |
| No space after a prefix operator | `-1`, `~Port`, `@Meta`, `#tag`, `not x` keeps its space |
| No space before `;` or `,`, one after `,` | `(a, b);` |
| No space inside `( )` or `[ ]`, nor around `.`, `::`, `..` and `->` | `f(x)`, `a.b::c`, `[0..*]`, `xs->size()` |
| A multiplicity, an index or an invocation's `(` joins the name before it | `wheels[4]`, `xs#(1)`, `f(x)` |
| A unit stands one space after its number, and is written closed up | `9.81 [m/s^2]` |
| A short name is closed up and set off by spaces | `part def <v> Vehicle;` |
| One space before a note that ends a line | `part x; // why` |

The style is fixed: there is no setting for it. Line length is not: the formatter wraps no line
and joins none, so where a statement breaks across lines is the author's. In a file with a
syntax error, a `+`, `-`, `<`, `>` or `[` the parser could not place keeps the spacing it was
written with, and so do two words written as one (`3x`).

#### `.editorconfig`

The layout around that spacing is the project's to set, in an
[`.editorconfig`](https://editorconfig.org) file. The command line and the language server read
the file beside the model and the ones in the directories above it, up to the one stating
`root = true`; a nearer file wins.

```ini
root = true

[*.{sysml,kerml}]
indent_style = space
indent_size = 2
end_of_line = lf
```

| Property | Effect | Without it |
|---|---|---|
| `indent_style` | `space` or `tab` | spaces (the editor's setting, in an editor) |
| `indent_size` | Columns per level; `tab` takes `tab_width` | 4 (the editor's tab size, in an editor) |
| `tab_width` | Columns per level when indenting with tabs; defaults to `indent_size` | |
| `end_of_line` | `lf`, `crlf` or `cr` | the ending most of the file's lines have |
| `insert_final_newline` | `false` ends the file at its last token | one final newline |
| `sysml_keep_line_breaks` | `true` keeps the author's line breaks, as `-keep-line-breaks` does | statements laid out one per line |

Any other property is ignored, `max_line_length` among them, and trailing white space is always
removed. On the command line `-keep-line-breaks` outranks `sysml_keep_line_breaks`; in an editor
the file outranks the editor's own tab settings and its `keepLineBreaks` setting, so everyone
working on the project gets the project's layout. Text read from standard input is laid out as a
file in the working directory would be. A surface with no file system — the syntax service,
WebAssembly, the gRPC and MCP `Convert` — reads no `.editorconfig`: the syntax service's `Format`
takes the layout its caller resolved, and the others write the defaults.

#### Checking without writing

`sysml -convert sysml -check a.sysml b.sysml` writes nothing. It prints the name of each file
whose text is not what the conversion would write, one per line, and exits `1` if it printed
any, `0` otherwise, so a CI job or a pre-commit hook can hold a project to the canonical form:

```bash
git ls-files '*.sysml' '*.kerml' | xargs sysml -convert sysml -check
```

It honours `.editorconfig` and `-keep-line-breaks` as the conversion does, and a file with a
syntax error stops the run with status `2`.

The later lines of a multi-line comment or note move with its first: a line opening with `*` goes
one column in from the first line's indentation (two in a `//*` note), any other keeps its column
relative to the opening `/*` or `//*`, stopping at the left margin. A comment's body leaves that
white space out.

`sysml model.sysml -convert sysml -o model.sysml` is therefore the way to tidy a file from the
command line, and the editor's Format Document lays a file out the same way; a save (below)
writes the text as it stands. To skip inserting statement breaks while still normalizing
whitespace, pass `-keep-line-breaks` when converting notation to notation, or turn on the editor's
`keepLineBreaks` setting ([Editors](08-editors.md#keeping-the-authors-line-breaks)).

### The standard library as a model

The standard library the command bundles converts too, as one model, with `-stdlib` in place
of a model file:

```bash
sysml -stdlib -convert api-json -o stdlib.json        # every library file, one element set
sysml -stdlib -convert ttl -o stdlib.ttl               # ...one graph
```

Its elements carry the ids the OMG pilot implementation gives them — `ScalarValues::Real` is
`14c0aa22-5489-59b5-b438-ded26e83ba31` wherever the library is published — so a model stored
elsewhere can type its parts by those ids and still mean the library. Published to a Flexo MMS
branch (`-o flexo://StandardLibrary/main`, with the project created first and `FLEXO_TIMEOUT`
raised to the minutes the write takes), the library is a project other
projects reference; [the CLI reference](../reference/cli.md#publishing-the-standard-library)
has the full procedure.

### Exit status

The command exits non-zero and writes nothing for any input it cannot convert
faithfully, whether that is a syntax error in the notation, malformed Turtle, or an RDF construct
outside the mapping. It never writes a partial model.

## Converting over gRPC and from Python

The same conversion is available as the service method `Convert`, which `GetServerInfo` reports as
the `convert` capability. It accepts either a `file_path` that the service opens or `content`
passed inline, takes the same format names as `-from` and `-convert`, and returns the written text
with its formats, or an `error` together with the diagnostics that explain it.
`tolerate_syntax_errors` writes notation despite syntax errors; it is rejected for any direction
that builds a graph, where an unparsed declaration would be silently dropped.
`id_form` spells derived element ids when notation is written as a graph, as `-id` does:
`qualified` (the default) or `uuid`. It is rejected for any other direction, and for any other
value.
`documents`, for a `model_hash` that `ParseSources` parsed from several documents, writes only
the elements the named documents declare; references into the others stay links to the ids
their own conversion writes. A client that edits one document of a large model converts that
document again instead of the whole model. The service reports it as `convert_documents`.
`compact`, for `api-json` from notation, writes one small document in place of the element array:
a table of the element ids, each written once, and the elements with every reference spelled as an
index into it; `omit_derived` leaves out the metamodel's derived properties, except those
`keep_derived` names. The service reports it as `convert_compact`; the shape is in the
[Compact API JSON](../reference/api-json-compact.md).
`include_check_diagnostics`, for a notation source, adds the semantic check's diagnostics to the
response alongside the output, each with its own severity and code as `ParseFile` reports them,
so a service that accepts notation can show its warnings — an unresolved type, a duplicate
name, nonstandard notation — with what it wrote. Off, only syntax errors are reported, as before.
The service reports it as `convert_check_diagnostics`.
Which documents an edit reached is what `ParseSources` answers as `affected` when it is sent the
previous model's hash (`parse_sources_affected`).

A response whose conversion used the RDF mapping sets `experimental` and `experimental_notice`,
whether it succeeded or refused, so a client can learn the status from the response rather than
from this page. The `opensysml` client raises this as an `ExperimentalFeatureWarning`, which
`warnings.simplefilter` can suppress:

```python
import warnings
from opensysml import ExperimentalFeatureWarning

warnings.simplefilter("ignore", ExperimentalFeatureWarning)
```

From Python:

```python
model = opensysml.load("model.sysml")
model.save("model.ttl")                          # SysML notation to RDF
opensysml.convert("sysml", file_path="model.ttl")  # and back
```

The client API is documented in [reference/python-api.md](../reference/python-api.md), and
[the Python client guide](../clients/python/editing-and-saving.md) shows how to use it.

## Round-tripping

`notation → RDF → notation` gives back an equivalent model, and
`notation → RDF → notation → RDF` gives back the *same graph*. This is the property the test
suite checks over the fixtures in `tests/export/testdata/convert/`.

The notation that comes out of a round trip is the source itself when the graph still carries it:
every element written to `.ttl` carries its lines as `sysx:sourceText`, comments and blank lines
included, exactly as the file spells them — tabs, odd indentation, CRLF and all — and converting
back returns them, so the file comes back byte for byte. The graph stays authoritative: an
element whose triples were edited after the export — a flag set, a value changed, a member
removed — is written back from its structure in canonical notation, and only that element's
lines change. A graph without source text, from another tool or with the text stripped, is
written entirely from its structure: a reference may then be written relative to a different
scope, and a clause written `:>` comes back as `specializes`. Both forms parse to the same model,
which the second conversion to RDF confirms. The rules are in
[reference/rdf-mapping.md](../reference/rdf-mapping.md#source-text).

**Saving to `.sysml` writes the source directly.** It writes the session's own source through
the formatter rather than re-printing the graph, so comments, notes, spacing and line breaks are
preserved whether or not the model was edited; only `-convert sysml` lays statements out anew. Only the `.ttl` direction uses the mapping. Syntax is
checked in every direction, and notation the parser cannot read is rejected, so a save never
silently reformats a model that does not parse.

## A worked example

[`examples/rdf-interop-demo.sysml`](../../examples/rdf-interop-demo.sysml) is the reference model
for this chapter: a rover and its ground link, declared with packages, definitions, usages, ports,
a connection, multiplicity, values and documentation. The mapping covers all of these, so the
model converts in both directions:

```bash
$ sysml examples/rdf-interop-demo.sysml -convert ttl -o /tmp/rover.ttl
note: RDF conversion — Turtle and the API's JSON element form alike — is experimental: the mapping covers model structure and the behavior its bodies state, refuses what it cannot write back, and does not yet read every graph another tool writes; see docs/reference/rdf-mapping.md § Status
wrote /tmp/rover.ttl (ttl, 91906 bytes)
$ sysml /tmp/rover.ttl -convert sysml -o /tmp/rover-back.sysml
note: RDF conversion — Turtle and the API's JSON element form alike — is experimental: the mapping covers model structure and the behavior its bodies state, refuses what it cannot write back, and does not yet read every graph another tool writes; see docs/reference/rdf-mapping.md § Status
wrote /tmp/rover-back.sysml (sysml, 1014 bytes)
```

Converting the returned notation again produces a byte-identical graph, which is the round-trip
property described above. The `//` header comment comes back with the source text the graph
carries and is lost once that text is stripped, as explained in
[reference/rdf-mapping.md](../reference/rdf-mapping.md); the package's `doc` and `comment` are
declarations and survive either way.

[`examples/semantic-layer/demo.sysml`](../../examples/semantic-layer/demo.sysml)
and [`examples/repl-behavioral-demo.sysml`](../../examples/repl-behavioral-demo.sysml)
also convert, as do all of the `parser_features_demo_*.kerml` files. The
behavior written in a body converts too: states, regions, substates, action nodes, assignments,
transitions and the result expression a calculation ends in all have a mapping. Conversion is
refused for constructs the notation could not be rebuilt from. A refusal names the construct where
conversion stopped and says why the graph could not carry it:

```bash
$ sysml examples/parser_features_demo_action_semantics.sysml -convert ttl -o /tmp/action-semantics.ttl; echo $?
note: RDF conversion — Turtle and the API's JSON element form alike — is experimental: the mapping covers model structure and the behavior its bodies state, refuses what it cannot write back, and does not yet read every graph another tool writes; see docs/reference/rdf-mapping.md § Status
wrote /tmp/action-semantics.ttl (ttl, 312205 bytes)
0
```

Two members of one namespace sharing a name export as separate elements: the first keeps the
qualified name and each later one is identified by its position among the owner's members, the same
name an element declared unnamed takes — unless its naming feature names it, as `part :>> engine;` or
a view's `render tree;` is `engine` or `tree` (exported as `name`, with no `declaredName`). The
duplicate is still reported as a warning when the model
is analyzed — SysML has no reopening of a declaration within a namespace, so merge the declarations
into one (or rename) rather than relying on the position. A member named `'@2'` is spelled
`Demo::'@2'`, distinct from the positional identity `Demo::@2`.

---

Next: [8. Editors](08-editors.md).
