# Documentation-subsystem reproducers

Run from the repository root:

```bash
go run ./review/repros/doc
```

`main.go` runs every check below in order, prints `CONFIRMED` for each defect
it reproduces, and exits 1 while the defects are still present (all nine
currently print `CONFIRMED` and the command exits 1). Each check is
self-contained and uses public package APIs; the diagram check reads
`internal/doc/docrender/testdata/placed_report.sysml`.

Checks (the check number is the order the corresponding report finding cites):

1. **Markdown tilde fence** — a paragraph whose text begins `~~~` is written
   unescaped, so CommonMark parses it as a fenced code block that swallows the
   following paragraphs (shown by rendering the Markdown with goldmark).
2. **Diagram notices dropped** — `docrender.HTML` writes a view's
   `Rendering.Notices` only when the diagram source is shown; supplying
   `DiagramSVG`/`DiagramImages` (as the CLI's Graphviz drawer and PDF backend
   do) drops the notice. The same structure is in Markdown/AsciiDoc.
3. **Rational equality** — `queryexec.valuesEqual` compares distinct exact
   Rationals in `float64`, so `(1 / 3) ==
   (1000000000000000001 / 3000000000000000000)` returns `true` in a computed
   column even though the exact comparator says they differ.
4. **FaultOf classifies authoring errors as internal** —
   `docset.FaultOf(&docir.Error{Kind: docir.ErrorBlankMath})` returns
   `FaultInternal`; transports turn that into `Internal` (500) rather than a
   model fault.
5. **OSLC parameter detection** — plain OSLC where text containing a quoted
   value with `&oslc.` (for example `sysml:name="a&oslc.b"`) is mistaken for
   URL query-parameter text.
6. **OSLC numeric equality validation** — `Translate` accepts `= "many"` on
   the numeric property `multiplicityUpper` instead of refusing with
   `ErrUnparsableValue`; rejection is deferred to row evaluation, so an empty
   source succeeds.
7. **External tool stderr is unbounded** — a fake WeasyPrint printing a single
   ~2 MB line of stderr makes `docpdf.Render` return an error whose `Detail` is
   the whole 2,096,128-byte line, showing the stderr buffer is unbounded.
8. **Link-scheme parity** — HTML writes a `javascript:` link target as
   `data-href`, while Markdown writes `[click](<javascript:alert(1)>)` (and
   AsciiDoc writes `link:javascript:alert(1)[click]`).
9. **Converter cancellation / WaitDelay** — reflection shows
   `docpdf.Render` takes no `context.Context`; a short-timeout
   `exec.CommandContext` invocation using the same process/stderr-pipe pattern
   as `toolRun.run` (a grandchild holding stderr open, no `WaitDelay` or
   process-group kill) takes ~1s to return after a 100 ms timeout instead of
   returning at the deadline.
