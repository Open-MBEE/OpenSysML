package repl

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/doc/docir"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docset"
	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl/replext"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// renderDocumentUsage is what %render-document accepts: a document's name,
// then optionally the form its graph-shaped diagrams are written in and the
// drawing style the DOT or Mermaid form draws them in.
const renderDocumentUsage = "usage: %render-document <name> [mermaid|dot|plantuml|d2] [blueprint|editorial|pilot|cameo] [show=<elements>]"

// RenderDocumentMarkdown compiles the named document definition, evaluates its
// queries against the session's model, and renders the result as Markdown. A
// document binds its queries' parameters in the model, so the invocation is
// the document's name alone. Its cross-document links point at the files a
// set of the model's documents writes.
func (s *Session) RenderDocumentMarkdown(invocation string, opts docrender.MarkdownOptions) (string, error) {
	return s.RenderDocumentMarkdownContext(context.Background(), invocation, opts)
}

// RenderDocumentMarkdownContext renders Markdown with cancellation for diagram layout and drawing.
func (s *Session) RenderDocumentMarkdownContext(ctx context.Context, invocation string, opts docrender.MarkdownOptions) (string, error) {
	defer s.enter()()
	return s.renderDocumentMarkdown(ctx, invocation, opts)
}

// RenderDocumentHTML compiles the named document definition, evaluates its
// queries against the session's model, and renders the result as HTML, its
// cross-document links pointing at the files a set of the model's documents writes.
func (s *Session) RenderDocumentHTML(invocation string, opts docrender.HTMLOptions) (string, error) {
	return s.RenderDocumentHTMLContext(context.Background(), invocation, opts)
}

// RenderDocumentHTMLContext renders HTML with cancellation for diagram layout and drawing.
func (s *Session) RenderDocumentHTMLContext(ctx context.Context, invocation string, opts docrender.HTMLOptions) (string, error) {
	defer s.enter()()
	document, files, err := s.evaluateDocument(invocation, ".html")
	if err != nil {
		return "", err
	}
	opts.Files = files
	return docrender.HTMLContext(ctx, document, opts)
}

// RenderDocumentAsciiDoc compiles the named document definition, evaluates its
// queries against the session's model, and renders the result as AsciiDoc, its
// cross-document references pointing at the files a set of the model's documents writes.
func (s *Session) RenderDocumentAsciiDoc(invocation string, opts docrender.AsciiDocOptions) (string, error) {
	return s.RenderDocumentAsciiDocContext(context.Background(), invocation, opts)
}

// RenderDocumentAsciiDocContext renders AsciiDoc with cancellation for diagram layout and drawing.
func (s *Session) RenderDocumentAsciiDocContext(ctx context.Context, invocation string, opts docrender.AsciiDocOptions) (string, error) {
	defer s.enter()()
	document, files, err := s.evaluateDocument(invocation, ".adoc")
	if err != nil {
		return "", err
	}
	opts.Files = files
	return docrender.AsciiDocContext(ctx, document, opts)
}

// EvaluateDocument compiles the named document definition and evaluates its
// queries against the session's model, for a backend rendering the result.
func (s *Session) EvaluateDocument(invocation string) (*docir.Document, error) {
	defer s.enter()()
	document, _, err := s.evaluateDocument(invocation, "")
	return document, err
}

func (s *Session) renderDocumentMarkdown(ctx context.Context, invocation string, opts docrender.MarkdownOptions) (string, error) {
	document, files, err := s.evaluateDocument(invocation, ".md")
	if err != nil {
		return "", err
	}
	opts.Files = files
	return docrender.MarkdownContext(ctx, document, opts)
}

// evaluateDocument compiles the named document and evaluates it against the
// session's model, linked with its siblings so cross-document references
// resolve, and plans the files a set of the model's documents in the form of
// extension writes, none when extension is empty.
func (s *Session) evaluateDocument(invocation, extension string) (*docir.Document, map[string]string, error) {
	fields := splitQueryArgs(strings.TrimSpace(invocation))
	if len(fields) == 0 {
		return nil, nil, fmt.Errorf("a document to render must be named")
	}
	if len(fields) > 1 {
		return nil, nil, fmt.Errorf("a document binds its queries' parameters in the model; unexpected argument %q", fields[1])
	}
	sym, fqn, err := s.lookupSymbol(fields[0])
	if err != nil {
		return nil, nil, err
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, nil, fmt.Errorf("runtime init: %w", err)
	}
	idx := s.browseIndex()
	sem, resolver := ctx.Semantics(), ctx.Resolver()
	if result, ok, err := s.queryResultDocument(sym); ok || err != nil {
		return result, nil, err
	}
	if !docplan.IsDocumentDefinition(idx, sem, sym) {
		return nil, nil, fmt.Errorf("%s is not a document: one is a part def specializing DocumentQueries::Document", notationName(fqn))
	}
	plan, err := docplan.Compile(idx, sem, resolver, sym)
	if err != nil {
		return nil, nil, err
	}
	var files map[string]string
	if extension != "" {
		var names []string
		for _, sibling := range s.documentSymbols(idx, sem) {
			names = append(names, symbols.FQNOf(sibling))
		}
		if files, err = docset.Files(names, extension); err != nil {
			return nil, nil, err
		}
	}
	document, err := docir.EvaluateLinked(plan,
		docset.SiblingPlans(idx, sem, resolver, sym),
		s.queryContext(ctx),
		queryexec.Options{},
		s.sessionSourceText())
	return document, files, err
}

// RenderedDocument is one document of a rendered multi-document set, rendered
// in one backend's form. Err is the error that kept the document from
// rendering, whose Content then is a page stating it; nil for a rendered document.
type RenderedDocument struct {
	Name     string
	FileName string
	Content  string
	Err      error
}

// RenderDocumentSetMarkdown compiles every document definition the session's
// model declares, evaluates them together, and renders each as Markdown with
// its deterministic file name, so cross-document references link on disk. A
// document that cannot be rendered is a page stating why, under Err, so the
// links into it land on the reason; the others are rendered whole.
func (s *Session) RenderDocumentSetMarkdown(opts docrender.MarkdownOptions) ([]RenderedDocument, error) {
	return s.RenderDocumentSetMarkdownContext(context.Background(), opts)
}

// RenderDocumentSetMarkdownContext renders the document set with cancellation for diagram layout and drawing.
func (s *Session) RenderDocumentSetMarkdownContext(ctx context.Context, opts docrender.MarkdownOptions) ([]RenderedDocument, error) {
	return s.renderDocumentSet(".md", func(document *docir.Document, files map[string]string) (string, error) {
		opts.Files = files
		return docrender.MarkdownContext(ctx, document, opts)
	})
}

// RenderDocumentSetHTML renders the same set as linked HTML files, each
// referring to the others by their .html file names.
func (s *Session) RenderDocumentSetHTML(opts docrender.HTMLOptions) ([]RenderedDocument, error) {
	return s.RenderDocumentSetHTMLContext(context.Background(), opts)
}

// RenderDocumentSetHTMLContext renders the document set with cancellation for diagram layout and drawing.
func (s *Session) RenderDocumentSetHTMLContext(ctx context.Context, opts docrender.HTMLOptions) ([]RenderedDocument, error) {
	return s.renderDocumentSet(".html", func(document *docir.Document, files map[string]string) (string, error) {
		opts.Files = files
		return docrender.HTMLContext(ctx, document, opts)
	})
}

// RenderDocumentSetAsciiDoc renders the same set as linked AsciiDoc files,
// each referring to the others by their .adoc file names.
func (s *Session) RenderDocumentSetAsciiDoc(opts docrender.AsciiDocOptions) ([]RenderedDocument, error) {
	return s.RenderDocumentSetAsciiDocContext(context.Background(), opts)
}

// RenderDocumentSetAsciiDocContext renders the document set with cancellation for diagram layout and drawing.
func (s *Session) RenderDocumentSetAsciiDocContext(ctx context.Context, opts docrender.AsciiDocOptions) ([]RenderedDocument, error) {
	return s.renderDocumentSet(".adoc", func(document *docir.Document, files map[string]string) (string, error) {
		opts.Files = files
		return docrender.AsciiDocContext(ctx, document, opts)
	})
}

// renderDocumentSet evaluates every declared document together and renders
// each with one backend into the file planned for it under extension. A
// document that fails to compile, evaluate or render is rendered as the page
// stating its error, which is the document's Err.
func (s *Session) renderDocumentSet(
	extension string,
	render func(*docir.Document, map[string]string) (string, error),
) ([]RenderedDocument, error) {
	defer s.enter()()
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, fmt.Errorf("runtime init: %w", err)
	}
	idx := s.browseIndex()
	sem, resolver := ctx.Semantics(), ctx.Resolver()
	syms := s.documentSymbols(idx, sem)
	names := make([]string, 0, len(syms))
	for _, sym := range syms {
		names = append(names, symbols.FQNOf(sym))
	}
	files, err := docset.Files(names, extension)
	if err != nil {
		return nil, err
	}
	failed := map[string]error{}
	titles := map[string]string{}
	plans := make([]*docplan.Plan, 0, len(syms))
	for _, sym := range syms {
		plan, err := docplan.Compile(idx, sem, resolver, sym)
		if err != nil {
			failed[symbols.FQNOf(sym)] = err
			continue
		}
		titles[plan.Name()] = plan.Title()
		plans = append(plans, plan)
	}
	outcomes, err := docir.EvaluateSet(plans,
		s.queryContext(ctx),
		queryexec.Options{},
		s.sessionSourceText())
	if err != nil {
		return nil, err
	}
	documents := map[string]*docir.Document{}
	for _, outcome := range outcomes {
		if outcome.Err != nil {
			failed[outcome.Name] = outcome.Err
			continue
		}
		documents[outcome.Name] = outcome.Document
	}
	out := make([]RenderedDocument, 0, len(names))
	for _, name := range names {
		rendered := RenderedDocument{Name: name, FileName: files[name]}
		if document, ok := documents[name]; ok {
			rendered.Content, rendered.Err = render(document, files)
		} else {
			rendered.Err = failed[name]
		}
		if rendered.Err != nil {
			rendered.Content, err = render(docir.Unrendered(name, titles[name], rendered.Err, plans), files)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, rendered)
	}
	return out, nil
}

// documentSymbols is every document definition the session's model declares,
// in fully-qualified-name order.
func (s *Session) documentSymbols(idx *symbols.Index, sem *semantics.Model) []*symbols.Symbol {
	syms := s.symbolsInLoadOrder(func(scope *symbols.Scope) []*symbols.Symbol {
		return docset.Definitions(idx, sem, scope)
	})
	sort.SliceStable(syms, func(i, j int) bool {
		return symbols.FQNOf(syms[i]) < symbols.FQNOf(syms[j])
	})
	return syms
}

// doRenderDocument carries out %render-document, printing the rendered
// Markdown or reporting a document that could not be rendered. A second
// word names the form its graph-shaped diagrams are written in, a third the
// drawing style.
func (s *Session) doRenderDocument(invocation string) ([]string, bool, error) {
	name, opts, usage := s.parseRenderDocumentArgs(invocation)
	if usage != nil {
		return usage, false, nil
	}
	markdown, err := s.renderDocumentMarkdown(s.command.context(), name, opts)
	if err != nil {
		return []string{errPrefix + err.Error()}, false, nil
	}
	return strings.Split(strings.TrimRight(markdown, "\n"), "\n"), false, nil
}

// parseRenderDocumentArgs reads %render-document's arguments: the document, the
// diagram form and the drawing style; usage is what to print instead when they
// do not read.
func (s *Session) parseRenderDocumentArgs(invocation string) (name string, opts docrender.MarkdownOptions, usage []string) {
	fields := splitQueryArgs(strings.TrimSpace(invocation))
	if len(fields) == 0 || len(fields) > 4 {
		return "", opts, s.usage(renderDocumentUsage)
	}
	opts = docrender.MarkdownOptions{Drawer: replext.Drawer(), WithoutGraphviz: replext.Drawer() == nil}
	options := min(len(fields), 2)
	if len(fields) >= 2 {
		switch {
		case slices.Contains(view.DiagramForms(), view.Form(fields[1])):
			opts.DiagramForm = view.Form(fields[1])
		case renderOptionWord(fields[1]):
			options = 1
		default:
			return "", opts, []string{errPrefix + fmt.Sprintf("%q is not a diagram form (%s); a document binds its queries' parameters in the model",
				fields[1], view.FormNames(view.DiagramForms()))}
		}
	}
	for _, word := range fields[options:] {
		if strings.HasPrefix(word, "show=") {
			shown, err := view.ParseShown(strings.TrimPrefix(word, "show="))
			if err != nil || shown == nil || opts.Show != nil {
				return "", opts, []string{errPrefix + "show= names the optional notation elements to draw, " + view.ElementNames() + "; " + renderDocumentUsage}
			}
			opts.Show = shown
			continue
		}
		style, ok := view.ParseDrawingStyle(word)
		if !ok || opts.Style != "" {
			return "", opts, []string{errPrefix + (&view.UnknownDrawingStyleError{Name: word}).Error() + "; " + renderDocumentUsage}
		}
		opts.Style = style
	}
	return fields[0], opts, nil
}

// RenderDocument runs %render-document with its arguments for a front end
// showing rich output: the Markdown the prompt prints, as lines, or with html
// the same document as an HTML fragment for a host page. A usage problem is a
// *UsageError holding what the prompt prints; a document that could not be
// rendered is an error.
func (s *Session) RenderDocument(invocation string, html bool) (lines []string, rendered bool, err error) {
	form := "markdown"
	if html {
		form = "html"
	}
	return s.RenderDocumentForm(invocation, form)
}

// RenderDocumentForm runs %render-document in form ("markdown", "html", or
// "asciidoc"), returning *UsageError on bad usage or an error on render failure.
func (s *Session) RenderDocumentForm(invocation, form string) (lines []string, rendered bool, err error) {
	defer s.enter()()
	name, opts, usage := s.parseRenderDocumentArgs(invocation)
	if usage != nil {
		return nil, false, &UsageError{Lines: usage}
	}
	var text string
	switch form {
	case "", "markdown":
		text, err = s.renderDocumentMarkdown(s.command.context(), name, opts)
	case "html":
		text, err = s.renderDocumentHTMLFragment(name, opts)
	case "asciidoc":
		text, err = s.renderDocumentAsciiDoc(name, opts)
	default:
		return nil, false, fmt.Errorf("unknown document form %q", form)
	}
	if err != nil {
		return nil, false, err
	}
	return strings.Split(strings.TrimRight(text, "\n"), "\n"), true, nil
}

// renderDocumentAsciiDoc renders the named document as AsciiDoc, its diagrams
// written and drawn as the Markdown options say.
func (s *Session) renderDocumentAsciiDoc(name string, opts docrender.MarkdownOptions) (string, error) {
	document, files, err := s.evaluateDocument(name, ".adoc")
	if err != nil {
		return "", err
	}
	adocOpts := docrender.AsciiDocOptions(opts)
	adocOpts.Files = files
	return docrender.AsciiDocContext(s.command.context(), document, adocOpts)
}

// renderDocumentHTMLFragment renders the named document as an HTML fragment,
// its diagrams written and drawn as the Markdown options say.
func (s *Session) renderDocumentHTMLFragment(name string, opts docrender.MarkdownOptions) (string, error) {
	document, files, err := s.evaluateDocument(name, ".html")
	if err != nil {
		return "", err
	}
	return docrender.HTMLContext(s.command.context(), document, docrender.HTMLOptions{
		Fragment:        true,
		DiagramForm:     opts.DiagramForm,
		WithoutGraphviz: opts.WithoutGraphviz,
		Style:           opts.Style,
		Show:            opts.Show,
		Drawer:          opts.Drawer,
		Files:           files,
	})
}

// queryResultDocument is the document a view typed by QVTSView::QueryResult is
// written as; false for any other element.
func (s *Session) queryResultDocument(sym *symbols.Symbol) (*docir.Document, bool, error) {
	if !semantics.IsView(sym) {
		return nil, false, nil
	}
	renderer, err := s.overlaidRenderer("", 0)
	if err != nil {
		return nil, false, err
	}
	if !renderer.IsQueryResult(sym) {
		return nil, false, nil
	}
	rendering, err := renderer.Render(sym)
	if err != nil {
		return nil, true, err
	}
	document, err := docir.QueryResult(rendering)
	return document, true, err
}
