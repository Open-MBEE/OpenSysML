//go:build review_repro

// Command docrepro reproduces confirmed documentation-subsystem defects.
// Run from the repository root:
//
//	go run ./review/repros/doc
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/yuin/goldmark"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docir"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docpdf"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docset"
	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/doc/querytranslate"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan"
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

type model struct {
	index    *symbols.Index
	model    *semantics.Model
	resolver *resolve.Resolver
	file     *source.SourceFile
}

func load(name, content string) *model {
	index := libs.NewModelIndex()
	sf := source.New(name, []byte(content))
	p := parser.New(sf)
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		panic(fmt.Sprintf("parse: %v", p.Diagnostics))
	}
	index.AddDocument(name, root)
	index.ExpandWildcardImports()
	resolver := resolve.New(index)
	m := passes.NewTypedModel(resolver)
	m.SetSourceText(func(doc string, span source.Span) string {
		if doc != name {
			return ""
		}
		return sf.Text(span)
	})
	m.SetSourceFile(func(doc string, _ source.Span) string {
		if doc != name {
			return ""
		}
		return name
	})
	return &model{index: index, model: m, resolver: resolver, file: sf}
}

func (m *model) symbol(name string) *symbols.Symbol {
	matches := symbols.PreferDeclared(m.index.LookupQualified(name))
	if len(matches) != 1 {
		panic(fmt.Sprintf("lookup %s: %d symbols", name, len(matches)))
	}
	return matches[0]
}

func (m *model) document(name string) *docir.Document {
	plan, err := docplan.Compile(m.index, m.model, m.resolver, m.symbol(name))
	if err != nil {
		panic(fmt.Sprintf("compile %s: %v", name, err))
	}
	doc, err := docir.Evaluate(plan, queryexec.Context{Index: m.index, Resolver: m.resolver, Model: m.model}, queryexec.Options{}, nil)
	if err != nil {
		panic(fmt.Sprintf("evaluate %s: %v", name, err))
	}
	return doc
}

func main() {
	failed := false
	check := func(reproduced bool, format string, args ...any) {
		status := "not reproduced"
		if reproduced {
			status = "CONFIRMED"
			failed = true
		}
		fmt.Printf("[%s] %s\n", status, fmt.Sprintf(format, args...))
	}

	// 1. Markdown: prose starting with ~~~ opens a tilde code fence.
	tildeModel := load("tilde.sysml", `package P {
	private import DocumentQueries::*;
	part def Report :> Document {
		attribute redefines title = "T";
		part p : Paragraph { part s : Span { attribute redefines text = "~~~"; } }
		part after : Paragraph { part s : Span { attribute redefines text = "After paragraph."; } }
	}
}`)
	md, err := docrender.Markdown(tildeModel.document("P::Report"), docrender.MarkdownOptions{})
	if err != nil {
		panic(err)
	}
	var htmlOut strings.Builder
	if err := goldmark.Convert([]byte(md), &htmlOut); err != nil {
		panic(err)
	}
	sawFence := strings.Contains(htmlOut.String(), "<pre><code>")
	fmt.Printf("  Markdown output: %q\n  CommonMark HTML: %s", md, htmlOut.String())
	check(sawFence && !strings.Contains(htmlOut.String(), "<p>After paragraph.</p>"),
		"Markdown.escaper leaves leading ~~~ unescaped; CommonMark reads it as a code fence that swallows the rest of the document")

	// 2. Diagram rendering notices disappear when a drawn SVG/image replaces the source.
	placedPath := filepath.Join("internal", "doc", "docrender", "testdata", "placed_report.sysml")
	placedText, err := os.ReadFile(placedPath)
	if err != nil {
		panic(err)
	}
	placed := load(placedPath, string(placedText)).document("Placed::PlacedReport")
	sourceHTML, err := docrender.HTML(placed, docrender.HTMLOptions{DiagramForm: "dot"})
	if err != nil {
		panic(err)
	}
	drawnHTML, err := docrender.HTML(placed, docrender.HTMLOptions{
		DiagramForm: "dot",
		DiagramSVG:  []string{`<svg xmlns="http://www.w3.org/2000/svg"></svg>`},
	})
	if err != nil {
		panic(err)
	}
	check(strings.Contains(sourceHTML, "not represented") && !strings.Contains(drawnHTML, "not represented"),
		"docrender.HTML (and Markdown/AsciiDoc) drops view.Rendering.Notices when DiagramSVG/DiagramImages is supplied")

	// 3. Rational equality is evaluated in float64.
	ratModel := load("rat.sysml", `package Observatory {
	private import DocumentQueries::*;
	private import KerML::Root::Element;
	private import ScalarValues::*;
	part root { part child; }
	calc def RationalEq :> Query {
		in root : Element;
		Project(source = OwnedElements(source = root),
			columns = (Column(name = "eq", expression = (1 / 3) == (1000000000000000001 / 3000000000000000000))))
	}
}`)
	program, err := queryplan.Compile(ratModel.index, ratModel.model, ratModel.resolver, ratModel.symbol("Observatory::RationalEq"))
	if err != nil {
		panic(err)
	}
	result, err := queryexec.Execute(program, queryexec.Context{Index: ratModel.index, Resolver: ratModel.resolver, Model: ratModel.model},
		queryexec.Bindings{"root": {queryexec.ElementValue(ratModel.symbol("Observatory::root"))}}, queryexec.Options{})
	if err != nil {
		panic(err)
	}
	gotEq, _ := result.Rows()[0].Cells()[0].Values()[0].Boolean()
	a, errA := semantics.ParseRationalText("1/3", semantics.DefaultMaxIntegerBits)
	b, errB := semantics.ParseRationalText("1000000000000000001/3000000000000000000", semantics.DefaultMaxIntegerBits)
	if errA != nil || errB != nil {
		panic(fmt.Sprintf("parse rationals: %v %v", errA, errB))
	}
	check(gotEq && semantics.CompareRat(a, b) != 0,
		"queryexec.valuesEqual compares distinct exact Rationals by float64: 1/3 == 1000000000000000001/3000000000000000000 returned %v (exact comparator says different)", gotEq)

	// 4. FaultOf charges document-authoring errors to the server as internal.
	fault := docset.FaultOf(&docir.Error{Kind: docir.ErrorBlankMath})
	check(fault == docset.FaultInternal,
		"docset.FaultOf(&docir.Error{Kind: ErrorBlankMath}) = FaultInternal (%d); an authoring fault is reported as a server-internal error", fault)

	// 5. OSLC parameter detection misreads a where literal containing &oslc.
	_, paramErr := querytranslate.ParseOSLC(`sysml:name="a&oslc.b"`, querytranslate.NewTable(nil, nil))
	check(paramErr != nil,
		"querytranslate.ParseOSLC misreads a where text whose quoted value contains \"&oslc.\" as parameter form: %v", paramErr)

	// 6. OSLC structured equality on a numeric property accepts a non-numeric operand.
	_, numErr := querytranslate.Translate(querytranslate.Query{
		Where: querytranslate.Comparison{Property: "multiplicityUpper", Operator: querytranslate.Equal, Values: []string{"many"}},
	}, querytranslate.Context{}, "Test")
	check(numErr == nil,
		"querytranslate.Translate accepts = \"many\" on numeric property multiplicityUpper (no ErrUnparsableValue); rejection is deferred to runtime where an empty row set even succeeds")

	// 7. External tool stderr is buffered without bound and copied into the error.
	plain := load("plain.sysml", `package Plain {
	private import DocumentQueries::*;
	part def Report :> Document {
		attribute redefines title = "Smoke Test";
		part intro : Paragraph { part lead : Span { attribute redefines text = "One paragraph."; } }
	}
}`)
	fakeDir, err := os.MkdirTemp("", "docrepro-tool-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(fakeDir)
	fakeTool := filepath.Join(fakeDir, "weasyprint")
	script := "#!/bin/sh\n" +
		"i=0\n" +
		"while [ $i -lt 1024 ]; do printf '%02047d' 0 >&2; i=$((i+1)); done\n" +
		"printf '\\n' >&2\n" +
		"exit 1\n"
	if err := os.WriteFile(fakeTool, []byte(script), 0o755); err != nil {
		panic(err)
	}
	prev, had := os.LookupEnv("OPENSYSML_WEASYPRINT")
	os.Setenv("OPENSYSML_WEASYPRINT", fakeTool)
	_, renderErr := docpdf.Render(context.Background(), plain.document("Plain::Report"), "weasyprint", docpdf.Options{})
	if had {
		os.Setenv("OPENSYSML_WEASYPRINT", prev)
	} else {
		os.Unsetenv("OPENSYSML_WEASYPRINT")
	}
	if renderErr == nil {
		panic("fake converter unexpectedly succeeded")
	}
	var pdfErr *docpdf.Error
	errors.As(renderErr, &pdfErr)
	check(pdfErr != nil && len(pdfErr.Detail) > 1<<20,
		"docpdf toolRun buffers unbounded stderr and keeps its single line in Error.Detail (%d bytes); same path lacks caller cancellation and cmd.WaitDelay", len(pdfErr.Detail))

	// 8. Markdown/AsciiDoc emit javascript: link targets that HTML neutralizes.
	linkModel := load("link.sysml", `package Link {
	private import DocumentQueries::*;
	part def Report :> Document {
		attribute redefines title = "Links";
		part p : Paragraph { rep language "markdown" /* [click](javascript:alert(1)) */ }
	}
}`)
	linkDoc := linkModel.document("Link::Report")
	linkMD, err := docrender.Markdown(linkDoc, docrender.MarkdownOptions{})
	if err != nil {
		panic(err)
	}
	linkHTML, err := docrender.HTML(linkDoc, docrender.HTMLOptions{Fragment: true})
	if err != nil {
		panic(err)
	}
	check(strings.Contains(linkMD, "javascript:alert(1)") && strings.Contains(linkHTML, "data-href="),
		"HTML keeps javascript: as data-href (%v), but Markdown emits it as a link destination: %q", strings.Contains(linkHTML, "data-href="), strings.TrimSpace(linkMD))

	// 9. External converter API cannot cancel; CommandContext pattern waits for
	// a grandchild holding the stderr pipe because WaitDelay is unset.
	renderType := reflect.TypeOf(docpdf.Render)
	ctxType := reflect.TypeOf((*context.Context)(nil)).Elem()
	hasContext := false
	for i := 0; i < renderType.NumIn(); i++ {
		if renderType.In(i) == ctxType {
			hasContext = true
		}
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 1 & wait")
	var out, errBuf strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	waitErr := cmd.Run()
	cancel()
	elapsed := time.Since(start)
	check(!hasContext && waitErr != nil && elapsed > 500*time.Millisecond,
		"docpdf.Render signature is %v (has context.Context param=%v), so callers cannot cancel; the toolRun CommandContext pattern with a grandchild holding stderr took %v to return after a 100ms timeout (WaitDelay/process-group kill absent)",
		renderType, hasContext, elapsed.Round(time.Millisecond))

	if failed {
		os.Exit(1)
	}
}
