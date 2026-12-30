package repl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// doView reports what a view exposes, the way every other name-taking command
// reports: a name the session cannot find, or an element that is no view, is a
// line rather than a failure of the command.
func (s *Session) doView(name string) ([]string, bool, error) {
	lines, err := s.view(name)
	if err != nil {
		if errors.Is(err, errRuntimeInit) {
			return nil, false, err
		}
		return []string{"error: " + err.Error()}, false, nil
	}
	return lines, false, nil
}

// View reports what a view exposes, the views nested in it, and whether it
// conforms to the viewpoints it satisfies. A view exposing nothing says so; an
// element that is no view is semantics.ErrNotAView.
func (s *Session) View(name string) ([]string, error) {
	defer s.enter()()
	return s.view(name)
}

func (s *Session) view(name string) ([]string, error) {
	sym, fqn, err := s.lookupSymbol(name)
	if err != nil {
		return nil, err
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRuntimeInit, err)
	}
	model := ctx.Semantics()
	exposed, err := model.ExposedElements(sym)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", notationName(fqn), err)
	}
	out := []string{fmt.Sprintf("view %s", notationName(fqn))}
	if len(exposed) == 0 {
		out = append(out, "  exposes nothing")
	} else {
		out = append(out, "  exposes")
		for _, elem := range exposed {
			out = append(out, "    "+s.viewElementLine(elem))
		}
	}
	nested, err := model.NestedViews(sym)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", notationName(fqn), err)
	}
	if len(nested) > 0 {
		out = append(out, "  nested views")
		for _, view := range nested {
			out = append(out, "    "+s.viewElementLine(view))
		}
	}
	evaluator := concernEvaluator{session: s, ctx: ctx, reported: newReportRuntime(s)}
	report, err := model.ViewConformance(sym, evaluator)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", notationName(fqn), err)
	}
	return append(out, s.conformanceLines(report)...), nil
}

// doRender renders a view, reporting a name the session cannot find, an element
// that is no view, a rendering kind not produced, or a form the kind is not
// written in, as a line.
func (s *Session) doRender(name string, form view.Form, opts view.Options, overlay view.Overlay, depth int) ([]string, bool, error) {
	lines, err := s.renderLines(name, form, opts, overlay, depth)
	if err != nil {
		return []string{"error: " + err.Error()}, false, nil
	}
	return lines, false, nil
}

// Rendered is what %render wrote: the lines of the artifact, and the form they
// are in.
type Rendered struct {
	Form  view.Form
	Lines []string
}

// UsageError is a %render or %render-document invocation the prompt would
// answer with its usage rather than run: the lines it prints, for a front end
// to show as the command's failure.
type UsageError struct{ Lines []string }

func (e *UsageError) Error() string {
	if len(e.Lines) == 0 {
		return "usage"
	}
	return strings.TrimPrefix(e.Lines[0], errPrefix)
}

// Render runs %render with its arguments and answers what it wrote, with the
// form the lines are in. A usage problem is a *UsageError holding what the
// prompt prints; a view that could not be rendered is an error.
func (s *Session) Render(args []string) (Rendered, error) {
	defer s.enter()()
	name, form, opts, overlay, depth, usage := parseRenderArgs(args)
	if usage != nil {
		return Rendered{}, &UsageError{Lines: usage}
	}
	lines, err := s.renderLines(name, form, opts, overlay, depth)
	if err != nil {
		return Rendered{}, err
	}
	return Rendered{Form: form, Lines: lines}, nil
}

// renderForms are the forms %render writes, as its second argument spells them.
func renderForms() []string {
	out := make([]string, 0, len(view.ViewForms()))
	for _, form := range view.ViewForms() {
		out = append(out, string(form))
	}
	return out
}

// renderPalettes are the palette, style, port display, edge routing and
// overlay values %render accepts after a form.
func renderPalettes() []string {
	out := make([]string, 0, 1+len(view.Palettes())+len(view.DrawingStyles())+len(view.PortsChoices())+len(view.LinesChoices())+len(view.Overlays()))
	for _, palette := range view.Palettes() {
		out = append(out, string(palette))
	}
	out = append(out, string(view.PaletteNone))
	for _, style := range view.DrawingStyles() {
		out = append(out, string(style))
	}
	for _, ports := range view.PortsChoices() {
		out = append(out, string(ports))
	}
	for _, lines := range view.LinesChoices() {
		out = append(out, string(lines))
	}
	for _, overlay := range view.Overlays() {
		out = append(out, string(overlay))
	}
	return out
}

// renderLines renders a view in the kind its `render` member states and the form
// asked for, filled from the palette, drawn in the style and overlaid when they
// are named, one line per line of the artifact.
func (s *Session) renderLines(name string, form view.Form, opts view.Options, overlay view.Overlay, depth int) ([]string, error) {
	rendering, err := s.viewRendering(name, overlay, depth)
	if err != nil {
		return nil, err
	}
	return s.artifact(rendering, form, opts)
}

// artifact writes a rendering in form at the session's width, linking elements
// to their source when a link template is set or the form records each one's site.
func (s *Session) artifact(rendering *view.Rendering, form view.Form, opts view.Options) ([]string, error) {
	opts.Width = s.renderWidth
	if opts.NeedsSites(form) {
		renderer, err := s.viewRenderer()
		if err != nil {
			return nil, err
		}
		// %import-diagram reads a draw.io file against this export, so both place what was typed too.
		opts.Links.Sites = renderer.Sites(s.sessionLocator(form == view.FormDrawio))
	}
	return artifactLines(s.command.context(), rendering, form, opts)
}

// ViewSites answers source locations in the current session for a rendering.
func (s *Session) ViewSites() (view.Sites, error) {
	defer s.enter()()
	renderer, err := s.viewRenderer()
	if err != nil {
		return nil, err
	}
	return renderer.Sites(s.sessionLocator(false)), nil
}

// sessionLocator places an origin in the file it was loaded from; with typed, what was
// typed at the prompt is placed in the session itself, which no file names.
func (s *Session) sessionLocator(typed bool) view.Locator {
	indexes := map[int]*source.LineIndex{}
	var session *source.LineIndex
	return func(origin view.Origin) (string, source.Pos, bool) {
		if !origin.Located() {
			return "", source.Pos{}, false
		}
		file := s.sessionSourceFile(origin.Doc, origin.Span)
		if file == "" && typed && origin.Doc == docName {
			// What was typed is one document of every submission, so its line counts from the first.
			if session == nil {
				session = source.NewLineIndex([]byte(s.joined()))
			}
			return docName, session.PosAt(origin.Span.Offset), true
		}
		if file == "" {
			return "", source.Pos{}, false
		}
		if origin.Doc == docName {
			sn, start := s.snippetAt(origin.Span.Offset)
			if sn.origin == "" {
				return "", source.Pos{}, false
			}
			lines := indexes[start]
			if lines == nil {
				lines = source.NewLineIndex([]byte(sn.src))
				indexes[start] = lines
			}
			return file, lines.PosAt(origin.Span.Offset - start), true
		}
		for _, doc := range s.sessionDocs() {
			if doc.Name == origin.Doc {
				return file, doc.Lines().PosAt(origin.Span.Offset), true
			}
		}
		return "", source.Pos{}, false
	}
}

// artifactLines writes a rendering in form, one line per line, and under a
// delimited form its notices after the records, which carry none.
func artifactLines(ctx context.Context, rendering *view.Rendering, form view.Form, opts view.Options) ([]string, error) {
	artifact, err := rendering.WriteWithContext(ctx, form, opts)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(artifact, "\n"), "\n")
	if (form == view.FormCSV || form == view.FormTSV) && len(rendering.Notices) > 0 {
		lines = append(lines, "", "not represented:")
		for _, notice := range rendering.Notices {
			lines = append(lines, "  - "+notice)
		}
	}
	return lines, nil
}

// SetRenderWidth sets the width a text rendering's table is written to fit. The
// frontend sets it from the terminal; view.WidthUnbounded, the default, writes
// every column as wide as its widest cell.
func (s *Session) SetRenderWidth(width int) {
	defer s.enter()()
	s.renderWidth = width
}

// ViewRendering renders a view of the session's model. It reads the session's
// symbols and creates nothing in it: no object, no runtime, no change to a
// debugging session in progress.
func (s *Session) ViewRendering(name string) (*view.Rendering, error) {
	defer s.enter()()
	return s.viewRendering(name, "", 0)
}

// OverlaidViewRendering is ViewRendering with an overlay drawn over the view's
// structure. The verdict overlay runs the verification cases verifying each
// requirement drawn in a runtime of its own, so the session's runtime, its
// objects and any debugging session in progress stay untouched.
func (s *Session) OverlaidViewRendering(name string, overlay view.Overlay, depth int) (*view.Rendering, error) {
	defer s.enter()()
	return s.viewRendering(name, overlay, depth)
}

// viewRendering renders a view with the session already held; a depth above 0
// overrides the depth the view states.
func (s *Session) viewRendering(name string, overlay view.Overlay, depth int) (*view.Rendering, error) {
	if strings.HasPrefix(name, view.PseudoViewPrefix) {
		return s.renderPseudoView(name, overlay, depth)
	}
	sym, fqn, err := s.lookupSymbol(name)
	if err != nil {
		return nil, err
	}
	renderer, err := s.overlaidRenderer(overlay, depth)
	if err != nil {
		return nil, err
	}
	rendering, err := renderer.Render(sym)
	if err != nil {
		if errors.Is(err, semantics.ErrNotAView) {
			return nil, fmt.Errorf("%s: %w", notationName(fqn), err)
		}
		return nil, err
	}
	return overlaid(rendering, overlay)
}

// overlaid is rendering, or why its kind does not draw overlay.
func overlaid(rendering *view.Rendering, overlay view.Overlay) (*view.Rendering, error) {
	if !rendering.Kind.SupportsOverlay(overlay) {
		return nil, fmt.Errorf("%s: a %s rendering draws no %s overlay; %s is drawn on a requirement rendering", rendering.View, rendering.Kind, overlay, overlay)
	}
	return rendering, nil
}

// overlaidRenderer is viewRenderer drawing overlay, the verdicts answered by a
// fresh runtime over the session's declarations, and bounded by depth when set.
func (s *Session) overlaidRenderer(overlay view.Overlay, depth int) (*view.Renderer, error) {
	renderer, err := s.viewRenderer()
	if err != nil {
		return nil, err
	}
	renderer.SetDepth(depth)
	if overlay != view.OverlayVerdicts {
		return renderer, nil
	}
	ctx, err := s.newRuntime()
	if err != nil {
		return nil, err
	}
	renderer.SetVerdicts(runtime.RequirementVerdicts(ctx, s.docScopes()))
	return renderer, nil
}

func (s *Session) renderPseudoView(spec string, overlay view.Overlay, depth int) (*view.Rendering, error) {
	kind, target, ok := view.ParsePseudoView(spec)
	if !ok {
		return nil, fmt.Errorf("%s is no pseudo-view: write %s", spec, strings.Join(view.PseudoViewSpecs(), ", "))
	}
	var targets []string
	if target != "" {
		targets = []string{target}
	}
	return s.renderExposed(kind, targets, overlay, depth)
}

// renderExposed renders the named elements directly, with no view declared, in
// kind — or, when kind is empty, in the kind the elements call for (see
// view.Renderer.DefaultKind). No name renders the loaded documents.
func (s *Session) renderExposed(kind view.Kind, targets []string, overlay view.Overlay, depth int) (*view.Rendering, error) {
	renderer, err := s.overlaidRenderer(overlay, depth)
	if err != nil {
		return nil, err
	}
	var exposed []*symbols.Symbol
	stated := "no view declared; rendering the loaded documents directly"
	if len(targets) > 0 {
		names := make([]string, 0, len(targets))
		for _, target := range targets {
			sym, fqn, err := s.lookupSymbol(target)
			if err != nil {
				return nil, err
			}
			exposed = append(exposed, sym)
			names = append(names, notationName(fqn))
		}
		stated = fmt.Sprintf("no view declared; rendering %s directly", strings.Join(names, ", "))
	} else {
		exposed = s.symbolsInLoadOrder(view.TopLevelDeclarations)
	}
	if kind == "" {
		kind = renderer.DefaultKind(exposed)
		stated += fmt.Sprintf(", as the %s rendering the elements call for", kind)
	}
	rendering, err := renderer.RenderExposed(exposed, kind, stated)
	if err != nil {
		return nil, err
	}
	return overlaid(rendering, overlay)
}

// Views lists every view the session declares, in document then declaration
// order.
func (s *Session) Views() ([]model.ViewInfo, error) {
	defer s.enter()()
	renderer, err := s.viewRenderer()
	if err != nil {
		return nil, err
	}
	var out []model.ViewInfo
	for _, sym := range s.symbolsInLoadOrder(model.DeclaredViews) {
		info := model.ViewInfo{Name: s.viewElementFQN(sym), Supported: true, Origin: sym.Origin()}
		kind, _, err := renderer.KindOf(sym)
		switch {
		case err == nil:
			info.Kind = kind
		default:
			info.Supported = false
			info.Reason = err.Error()
			var unsupported *view.UnsupportedKindError
			if errors.As(err, &unsupported) {
				info.Kind = unsupported.Kind
			}
		}
		out = append(out, info)
	}
	return out, nil
}

func (s *Session) symbolsInLoadOrder(in func(*symbols.Scope) []*symbols.Symbol) []*symbols.Symbol {
	idx := s.browseIndex()
	var out []*symbols.Symbol
	// Each document's symbols are placed where its text sits in the buffer, so
	// sorting restores submission order across the documents.
	at := make(map[*symbols.Symbol]int)
	for _, l := range s.locatedDocs() {
		for _, sym := range in(idx.DocumentRoot(l.doc.Name)) {
			at[sym] = l.base + sym.DeclSpan.Offset
			out = append(out, sym)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return at[out[i]] < at[out[j]] })
	return out
}

// viewRenderer returns a renderer over the session's symbols, in a semantic
// model of its own so that rendering leaves the session's runtime untouched.
func (s *Session) viewRenderer() (*view.Renderer, error) {
	idx := s.browseIndex()
	if idx == nil {
		return nil, fmt.Errorf("no declarations loaded")
	}
	resolver := resolve.New(idx)
	model := semantics.NewModel(resolver)
	model.SetSourceText(s.sessionSourceText())
	model.SetSourceFile(s.sessionSourceFile)
	resolver.SetModel(model)
	renderer := view.NewRenderer(model, resolver, s.sessionSourceText())
	renderer.SetElementIDs(s.renderedElementIDs(idx))
	return renderer, nil
}

// renderedElementIDs opens the table a rendering of the session's documents reads element ids
// from, through the registered converter; nil when the binary links none.
func (s *Session) renderedElementIDs(idx *symbols.Index) view.ElementIDs {
	docs := s.sessionDocs()
	roots := make([]*ast.RootNamespace, len(docs))
	documents := make([]view.ElementIDDocument, len(docs))
	for i, doc := range docs {
		roots[i] = doc.AST
		documents[i] = view.ElementIDDocument{File: doc.SourceFile(), Root: doc.AST}
		if syntax := parser.SyntaxErrorOf(documents[i].File.Name(), documents[i].File, doc.ParseDiagnostics); syntax != nil {
			documents[i].Unreadable = syntax
		}
	}
	if opened := s.renderedIDs; opened.index != idx || !slices.Equal(opened.docs, docs) || !slices.Equal(opened.roots, roots) {
		s.renderedIDs = sessionRenderedIDs{index: idx, docs: docs, roots: roots, ids: view.OpenElementIDs(idx, documents, s.sessionSourceText())}
	}
	return s.renderedIDs.ids
}

// sessionSourceFile locates the file a span of a session document was loaded from:
// a loaded file is a document named for its path; the transcript's spans are typed.
func (s *Session) sessionSourceFile(doc string, span source.Span) string {
	if doc != docName {
		return source.FileNamed(doc, span)
	}
	sn, _ := s.snippetAt(span.Offset)
	return source.FileNamed(sn.origin, span)
}

// sessionSourceText reads notation from the session's loaded documents, and
// behind them from the library files its index holds; it is nil when the
// session holds neither.
func (s *Session) sessionSourceText() view.SourceText {
	docs := s.sessionDocs()
	if len(docs) == 0 && s.libSource == nil {
		return nil
	}
	files := make(map[string]*source.SourceFile, len(docs))
	for _, doc := range docs {
		files[doc.Name] = sourceForKind(doc.Name, doc.Content, doc.Kind())
	}
	return source.TextOf(files, libs.Text(s.libSource))
}

// conformanceLines renders a conformance report in declaration order: each
// satisfy, each concern the viewpoint frames, each element checked.
func (s *Session) conformanceLines(report *semantics.ViewConformance) []string {
	if report == nil || len(report.Viewpoints) == 0 {
		return nil
	}
	out := []string{"  viewpoint conformance"}
	for _, vp := range report.Viewpoints {
		satisfy := fmt.Sprintf("satisfy %s", quoted(vp.Ref))
		if vp.SatisfiedIn != nil && vp.SatisfiedIn != report.View {
			satisfy += fmt.Sprintf(" (from %s)", s.viewElementName(vp.SatisfiedIn))
		}
		out = append(out, "    "+withReason(fmt.Sprintf("%s: %v", satisfy, vp.Verdict), vp.Reason))
		for _, concern := range vp.Concerns {
			out = append(out, "      "+withReason(fmt.Sprintf("concern %s: %v", quoted(concern.Name), concern.Verdict), concernReason(concern)))
			for _, check := range concern.Checks {
				if check.Holds {
					continue
				}
				out = append(out, fmt.Sprintf("        %s: %s", s.viewElementName(check.Element), checkReason(check, concern)))
			}
		}
		for _, party := range vp.Parties {
			if party.Reason != "" {
				out = append(out, "      ? "+party.Reason)
			}
		}
	}
	return out
}

// checkReason is why a check did not hold: its own error, else the reason the
// concern's verdict carries, since a check can answer false without an error.
func checkReason(check semantics.ConcernCheck, concern semantics.ConcernConformance) string {
	if check.Err != nil {
		return check.Err.Error()
	}
	if concern.Reason != "" {
		return concern.Reason
	}
	return "a required condition does not hold"
}

// concernReason is the reason a concern's verdict carries, suppressed for one
// whose per-element lines already say it.
func concernReason(concern semantics.ConcernConformance) string {
	if len(concern.Checks) > 0 {
		return ""
	}
	return concern.Reason
}

// withReason appends a verdict's reason in parentheses.
func withReason(line, reason string) string {
	if reason == "" {
		return line
	}
	return line + " (" + reason + ")"
}

// quoted renders a name the notation reads, so a name needing quotes keeps them.
func quoted(name string) string {
	if name == "" {
		return noneLabel
	}
	return notationName(name)
}

// concernEvaluator answers whether a framed concern holds of one exposed element
// through the runtime's requirement engine, as `satisfy <concern> by <element>`.
type concernEvaluator struct {
	session  *Session
	ctx      *runtime.Context
	reported *reportRuntime
}

// EvaluateConcern evaluates concern's conditions against an object of element.
func (e concernEvaluator) EvaluateConcern(concern, element *symbols.Symbol) (bool, error) {
	ctx, inst, err := e.viewSubject(element)
	if err != nil {
		return false, err
	}
	assertion := &runtime.SatisfyAssertion{
		Symbol:     concern,
		Subject:    element,
		SubjectRef: e.session.viewElementFQN(element),
	}
	if requirement := e.ctx.Semantics().FramedConcernTarget(concern); requirement != nil {
		// Named only when it resolved, so a reference naming nothing is reported
		// as unresolved rather than as this concern's own conditions.
		assertion.Requirement = requirement
		assertion.RequirementRef = requirement.Name
	}
	result, err := ctx.CheckSatisfactionOn(assertion, inst)
	// A concern resolving to no requirement states no condition; one stating
	// none holds vacuously, as the runtime reports it.
	if errors.Is(err, runtime.ErrNoRequirement) {
		return false, errNoConcernCondition
	}
	return result.Holds, err
}

// viewSubject returns the object a concern is evaluated against, with its runtime:
// the object the session holds for that element, else one the report materializes
// in a runtime of its own, so a report leaves the session holding nothing new.
func (e concernEvaluator) viewSubject(element *symbols.Symbol) (*runtime.Context, *runtime.Instance, error) {
	name := heldName(element, e.session.viewElementFQN(element))
	if inst, ok := e.session.instances[name]; ok {
		return e.ctx, inst, nil
	}
	ctx, err := e.reported.runtime()
	if err != nil {
		return nil, nil, err
	}
	if inst, ok := e.reported.objects[name]; ok {
		return ctx, inst, nil
	}
	inst, err := ctx.SubjectObject(element)
	if err != nil {
		return nil, nil, err
	}
	e.reported.objects[name] = inst
	return ctx, inst, nil
}

// reportRuntime holds the objects one report materialized for itself, in a runtime
// the session does not keep, so they reach neither %instances nor a later check.
type reportRuntime struct {
	session *Session
	ctx     *runtime.Context
	objects map[string]*runtime.Instance
}

func newReportRuntime(s *Session) *reportRuntime {
	return &reportRuntime{session: s, objects: map[string]*runtime.Instance{}}
}

// runtime builds the report's own context over the session's symbols, once.
func (r *reportRuntime) runtime() (*runtime.Context, error) {
	if r.ctx != nil {
		return r.ctx, nil
	}
	idx := r.session.browseIndex()
	if idx == nil {
		return nil, fmt.Errorf("no document loaded")
	}
	resolver := resolve.New(idx)
	sem := passes.NewTypedModel(resolver)
	sem.SetSourceText(r.session.sessionSourceText())
	sem.SetSourceFile(r.session.sessionSourceFile)
	model := runtime.NewModel(sem, resolver)
	model.SetExpressionParser(lower.ExpressionReader(parser.ParseOneExpression, model.Resolver()))
	for _, doc := range r.session.sessionDocs() {
		model.RegisterSource(sourceForKind(doc.Name, doc.Content, doc.Kind()))
	}
	ctx := runtime.NewContext(model, r.session.budgets.MaxSteps)
	if err := ctx.SetBudgets(r.session.budgets); err != nil {
		return nil, err
	}
	if err := ctx.SetUnitSystem(r.session.unitSystem); err != nil {
		return nil, err
	}
	ctx.SetInterrupt(r.session.interrupt)
	// Recorded like the session's own evaluation, so a trace does not depend on
	// which objects the report had to materialize.
	ctx.SetTrace(r.session.trace)
	if err := ctx.SetSchedule(r.session.drivenSchedule()); err != nil {
		return nil, err
	}
	r.session.applyDraws(ctx)
	r.session.attachTools(ctx)
	r.ctx = ctx
	return ctx, nil
}

// errNoConcernCondition is a framed concern that states nothing to evaluate.
var errNoConcernCondition = errors.New("states no condition to evaluate")

// IsViolation reports whether an evaluation error is the model answering false,
// which the REPL already distinguishes from a check it could not make.
func (e concernEvaluator) IsViolation(err error) bool {
	return err != nil && !unevaluable(err)
}

// viewElementLine names an element by qualified name and kind, as %search does.
func (s *Session) viewElementLine(sym *symbols.Symbol) string {
	return fmt.Sprintf("%s (%s)", s.viewElementName(sym), sym.Notation())
}

// viewElementName names an element as the notation writes it, for reporting: a
// name holding `::` is quoted whole, so it does not read as the path it spells.
func (s *Session) viewElementName(sym *symbols.Symbol) string {
	return source.QualifiedNameOf(heldSegments(heldName(sym, s.viewElementFQN(sym))))
}

// viewElementFQN is an element's qualified name as the index spells it, which is
// what the session keys an object of it under.
func (s *Session) viewElementFQN(sym *symbols.Symbol) string {
	if idx := s.browseIndex(); idx != nil {
		if fqn := idx.GetFQN(sym); fqn != "" {
			return fqn
		}
	}
	return sym.Name
}
