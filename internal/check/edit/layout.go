package edit

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// layoutFeatures are the features each DiagramLayout metadata definition
// declares, in the order the writer binds them.
var layoutFeatures = map[string][]string{
	semantics.LayoutFQN:  {"x", "y", "width", "height", "collapsed"},
	semantics.RouteFQN:   {"points"},
	semantics.CanvasFQN:  {"unit", "width", "height"},
	semantics.StyleFQN:   {"fill", "line", "text", "lineWidth", "font", "fontSize", "bold", "italic"},
	semantics.NoteFQN:    {"text", "x", "y", "width", "height"},
	semantics.PictureFQN: {"location", "x", "y", "width", "height", "alt", "above"},
}

// writtenLayoutFQNs are the DiagramLayout annotations a set-layout operation writes,
// in library order: an Arrangement or a Rank is written as notation, not by one.
func writtenLayoutFQNs() []string {
	var out []string
	for _, fqn := range semantics.LayoutFQNs {
		if _, written := layoutFeatures[fqn]; written {
			out = append(out, fqn)
		}
	}
	return out
}

// layoutSplices turns a set-layout operation into the bytes it rewrites: the
// values of an annotation already there, a new annotation where the notation
// puts one, or the removal of the one being cleared, in the annotation's document.
func (m Model) layoutSplices(i int, op Operation) ([]splice, error) {
	features, known := layoutFeatures[op.Annotation]
	if !known {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("%q is no DiagramLayout annotation this edit writes; the annotations are %s",
				op.Annotation, strings.Join(writtenLayoutFQNs(), ", "))}
	}
	bindings, err := m.layoutBindings(i, op)
	if err != nil {
		return nil, err
	}
	if bindings == nil && op.repeats {
		return nil, nil
	}
	r, sem := m.resolver()
	op = m.inStatingView(i, op, sem)
	target, err := m.layoutTargets(i, op, sem)
	if err != nil {
		return nil, err
	}
	renderer := view.NewRenderer(sem, r, nil)
	if read := op.readIn(); m.statedInRendering(i, op, read, sem, renderer, target) {
		op.View = read
		if target, err = m.layoutTargets(i, op, sem); err != nil {
			return nil, err
		}
	}
	in, err := m.layoutDocument(i, op, sem, target)
	if err != nil {
		return nil, err
	}
	e := &layoutEdit{m: m, i: i, op: op, r: r, sem: sem, renderer: renderer, in: in, target: target, site: target.site, bindings: bindings, features: features}
	if err := e.place(); err != nil {
		return nil, err
	}
	if err := e.statedWhole(); err != nil {
		return nil, err
	}
	e.drawnNode()
	if err := e.checkCleared(); err != nil {
		return nil, err
	}
	e.besideLone()
	splices, err := e.statementSplices()
	if err != nil {
		return nil, err
	}
	return e.followingSplices(splices)
}

// layoutEdit is one set-layout operation being turned into splices: what it edits, and what is found of it so far.
type layoutEdit struct {
	m        Model
	i        int
	op       Operation
	r        *resolve.Resolver
	sem      *semantics.Model
	renderer *view.Renderer
	in       Model // the document the annotation edited is in
	target   layoutTarget
	site     *semantics.LayoutSite // the annotation edited, nil where one is written
	bindings []MetadataValue       // nil where the operation clears
	features []string
	// byPath are the statements about the element's usages by path a clearing as declared removes.
	byPath []*semantics.LayoutSite
	// drawnBy are the names a statement gives the element where they are edited without the others.
	drawnBy []*ast.QualifiedName
	// lone is the annotation drawing the one node a view draws of the element, beside the ones written with it.
	lone           *semantics.LayoutSite
	beside         []*semantics.LayoutSite
	besideFeatures []string
}

// overlapping is the refusal of an edit another statement or reading stands in the way of.
func (e *layoutEdit) overlapping(format string, args ...any) error {
	return &Error{Failure: FailureOverlappingEdits, OperationIndex: e.i, Message: fmt.Sprintf(format, args...)}
}

// place checks the edit against the drawing and finds the annotation it edits where the target names none.
func (e *layoutEdit) place() error {
	if err := e.m.checkLane(e.i, e.op, e.renderer, e.target); err != nil {
		return err
	}
	if e.bindings != nil {
		if err := e.m.checkSteered(e.i, e.op, e.renderer, e.target); err != nil {
			return err
		}
	}
	if e.site == nil {
		if err := e.m.checkPlaceable(e.i, e.op, e.renderer, e.sem, e.target); err != nil {
			return err
		}
		e.site = e.in.layoutSite(e.sem, e.target, e.op.Annotation, e.m.edgePerOwner(e.renderer, e.target))
	}
	if e.site == nil && !e.target.throughDefinition() {
		// What the view states about the member as declared is edited as the declared member's.
		if e.site = e.in.statedForAll(e.i, e.op, e.sem, e.target); e.site != nil {
			e.target.owner, e.target.owners = nil, nil
		}
	}
	return nil
}

// statedWhole settles what an edit naming no view rewrites: it has no view to split a statement for,
// so the statement is edited whole.
func (e *layoutEdit) statedWhole() error {
	op := e.op
	if e.target.site != nil || e.target.view != nil || op.ImportedFrom != "" || op.Drawn || op.Annotation != semantics.LayoutFQN && op.Annotation != semantics.StyleFQN {
		return nil
	}
	if e.site == nil && e.target.owner == nil && e.bindings == nil {
		// Cleared as declared, the element loses what is stated of its usages by path.
		e.byPath = e.in.statedByUsagePath(e.r, e.sem, e.target.sym, op.Annotation)
		if e.site = first(e.byPath); e.site != nil {
			in, err := e.m.editable(e.i, op, symbols.DocNameOf(e.site.Scope))
			if err != nil {
				return err
			}
			e.in = in
		}
	}
	if e.site == nil || !e.site.About {
		return nil
	}
	return e.statedAbout()
}

// statedAbout settles how much of an `about` statement an edit naming no view rewrites, or refuses the edit.
func (e *layoutEdit) statedAbout() error {
	m, op, in, site := e.m, e.op, e.in, e.site
	refs := symbols.MetadataAboutRefs(site.Node)
	lone, each, winner := m.readBy(e.renderer, e.sem, site, e.target)
	read := lone != nil || each != nil
	owned := e.target.owner != nil
	switch all := in.namesOf(e.r, site, e.target.sym); {
	case !read && winner != nil:
		return e.overlapping("no view draws %s by this %s: the one about %s draws it; edit that one, or %s in a view",
			m.label(op), layoutTypeName(op.Annotation), aboutText(winner), m.label(op))
	case e.target.throughDefinition():
		// A definition's member is drawn as its own in the drawing of no view too: its name is split out
		// of a statement about others, and one naming it alone, however often, is rewritten in place.
		if _, shared := in.sharedAboutRefs(e.r, e.sem, site, e.target); !shared {
			e.target.site = site
		}
	case owned && len(refs) > 1 && !read:
		return e.overlapping("one %s is about %s and %d more, and no view draws %s by it; edit %s in a view, or the statement by the declared name of what it is about",
			layoutTypeName(op.Annotation), m.label(op), len(refs)-1, m.label(op), m.label(op))
	case owned && len(all) > 1 && lone != nil && each != nil:
		return e.overlapping("the %s about %s is read by view %s, drawing one node of %s, and by view %s, drawing one for each usage; edit %s in a view",
			layoutTypeName(op.Annotation), aboutText(site), notationName(lone), e.target.sym.Name, notationName(each), m.label(op))
	case owned && len(refs) > 1 && lone != nil && len(all) < len(refs):
		// A view draws the element as one node by the statement: each name it gives it is edited.
		e.drawnBy = all
	case owned && len(refs) > 1 && lone == nil && e.bindings == nil && e.fallsBackTo(site):
		return e.overlapping("the %s about %s is about %s as declared too, and would still draw %s; clear it by the declared name, or %s in a view",
			layoutTypeName(op.Annotation), aboutText(site), e.target.sym.Name, m.label(op), m.label(op))
	case owned && len(refs) > 1 && lone == nil:
		// Only views drawing a node for each usage read it: the usage named is split out.
	case !owned && in.namesInheriting(e.r, e.sem, site, e.target.sym):
		// One naming the member as an inheriting definition's too draws that definition's node: the declared one's is split out.
	default:
		e.target.site = site
	}
	return nil
}

// fallsBackTo reports whether the statement of site is itself one the target is drawn by once site no longer draws it.
func (e *layoutEdit) fallsBackTo(site *semantics.LayoutSite) bool {
	return slices.ContainsFunc(e.in.fallbackSites(e.sem, e.target, site), func(other *semantics.LayoutSite) bool {
		return other.Node == site.Node
	})
}

// drawnNode settles which names of the annotation the edit rewrites where a view draws one node of the element.
func (e *layoutEdit) drawnNode() {
	in, r := e.in, e.r
	e.lone = in.loneNodeSite(e.i, e.op, e.renderer, e.sem, e.target)
	if e.lone != nil {
		// The one node a view draws of the element as no owner's is drawn by the first annotation
		// naming the element, whatever the path: that one is edited, for every name it gives it.
		e.site, e.target.owner, e.target.owners = e.lone, nil, nil
		if all := in.namesOf(r, e.site, e.target.sym); len(all) == len(symbols.MetadataAboutRefs(e.site.Node)) {
			e.target.site = e.site
		} else {
			e.drawnBy = all
		}
		return
	}
	named, others := in.sharedAboutRefs(r, e.sem, e.site, e.target)
	if !others {
		return
	}
	if e.site.View != nil && len(in.namesOf(r, e.site, e.target.sym)) == len(symbols.MetadataAboutRefs(e.site.Node)) && e.renderer.NodesOf(e.site.View, e.target.sym) == 1 {
		// Every name of the statement is the one node's the view draws of the element: it is edited whole.
		e.target.site = e.site
		return
	}
	if len(named) != 0 {
		return
	}
	if all := in.namesOf(r, e.site, e.target.sym); e.target.owner == nil && e.site.View != nil {
		// What a view states of a usage it exposes by path is about the member as it draws it.
		e.drawnBy = all
	} else if len(all) < len(symbols.MetadataAboutRefs(e.site.Node)) {
		// A statement about another element too, none of its names the element's as edited, is not its own.
		e.site = nil
	}
}

// checkCleared refuses a node cleared in a drawing that another annotation would draw next.
func (e *layoutEdit) checkCleared() error {
	m, op := e.m, e.op
	if e.bindings != nil || !op.Drawn || e.site == nil || e.target.owner == nil || e.target.throughDefinition() || takesDeclared(e.sem, e.target, op) {
		return nil
	}
	// A node cleared in a drawing is drawn by no annotation after: the one about its usage alone
	// goes with any about every usage's, which its other usages' nodes must then lose too.
	// A definition's own is emptied instead, its general's left to the other specializations.
	e.target.sole = len(op.Copies) == 0
	others := e.in.fallbackSites(e.sem, e.target, e.site)
	outside := func(other *semantics.LayoutSite) bool { return other.View == nil && e.site.View != nil }
	if op.ImportedFrom == "" && slices.ContainsFunc(others, outside) {
		// A view-body import writes the view alone, and what is stated outside it draws the node next.
		return e.overlapping("%s is drawn next by a %s stated outside %s; clear it with an inline import",
			m.label(op), layoutTypeName(op.Annotation), op.View)
	}
	if !e.target.sole && !op.clearedBeside && len(others) > 0 {
		return e.overlapping(msgEditAlike, layoutTypeName(op.Annotation), inView(op.View), strings.Join(copyNames(op), " and "))
	}
	return nil
}

// besideLone finds the annotations written with the one drawing a lone node, and the features each then writes.
func (e *layoutEdit) besideLone() {
	e.besideFeatures = e.features
	if e.bindings == nil || e.lone == nil {
		return
	}
	// A Layout set unfolded writes no `collapsed`, so the `false` its statements write stands.
	placed := e.op.Annotation == semantics.LayoutFQN
	if e.beside = e.m.besideSites(e.renderer, e.sem, e.lone, e.target); len(e.beside) > 0 && e.op.Drawn {
		// A drawing states the node whole: what the annotation drawing it binds goes from the others too.
		e.besideFeatures = setFeatures(e.features, e.lone, nil, e.bindings)
		e.features = e.in.lessWrittenFalse(e.features, e.lone, e.beside, e.bindings, placed)
	} else if len(e.beside) > 0 {
		e.besideFeatures = setFeatures(e.features, e.lone, e.beside, e.bindings)
		e.features = e.in.lessWrittenFalse(e.besideFeatures, e.lone, nil, e.bindings, placed)
	}
}

// notAnnotated is the refusal of a clearing that finds nothing stated to clear.
func (e *layoutEdit) notAnnotated(format string, args ...any) error {
	return &Error{Failure: FailureNotAnnotated, OperationIndex: e.i, Message: fmt.Sprintf(format, args...)}
}

// statementSplices are the splices rewriting, writing or removing the annotation edited.
func (e *layoutEdit) statementSplices() ([]splice, error) {
	m, op, in, site, bindings := e.m, e.op, e.in, e.site, e.bindings
	shared, _ := in.sharedAboutRefs(e.r, e.sem, site, e.target)
	if e.drawnBy != nil && len(e.drawnBy) < len(symbols.MetadataAboutRefs(site.Node)) {
		shared = e.drawnBy
	}
	var splices []splice
	switch {
	case bindings == nil && (op.generalStated || takesGenerals(e.sem, e.target, op.Annotation) || takesDeclared(e.sem, e.target, op)):
		// The general's Route or Style, or the declared member's, is the other owners' too, so the owner's own states nothing.
		return e.emptiedSplices(shared)
	case shared != nil:
		splices = in.dropAboutRefs(site, shared)
		if bindings != nil {
			splices = append(splices, in.splitAnnotation(site, shared, bindings, e.features))
		}
	case bindings == nil:
		if site == nil {
			return nil, e.notAnnotated("%s carries no %s%s to clear", m.label(op), layoutTypeName(op.Annotation), inView(op.View))
		}
		removed, err := m.clearUnreferenced(e.i, op, e.sem, in, site, e.target.sym)
		if err != nil {
			return nil, err
		}
		splices = []splice{removed}
	case site == nil:
		splices = []splice{in.insertAnnotation(op.Annotation, bindings, e.target)}
	default:
		splices = in.updateAnnotation(site, bindings, e.features)
	}
	return splices, nil
}

// emptiedSplices clear the owner's own annotation by leaving it one that states nothing, shared being
// the names it leaves in a statement about others too.
func (e *layoutEdit) emptiedSplices(shared []*ast.QualifiedName) ([]splice, error) {
	in, op, site := e.in, e.op, e.site
	switch {
	case site == nil:
		return []splice{in.insertAnnotation(op.Annotation, nil, e.target)}, nil
	case shared != nil:
		// The statement stays the general's it also names: the owner's name leaves it for an empty one of its own.
		return append(in.dropAboutRefs(site, shared), in.insertAnnotation(op.Annotation, nil, e.target)), nil
	case statesAny(site):
		return in.updateAnnotation(site, nil, e.features), nil
	}
	return nil, e.notAnnotated("the %s of %s%s states nothing to clear", layoutTypeName(op.Annotation), e.m.label(op), inView(op.View))
}

// followingSplices adds to the annotation's own splices those of the other statements the edit rewrites with it.
func (e *layoutEdit) followingSplices(splices []splice) ([]splice, error) {
	m, i, op, in := e.m, e.i, e.op, e.in
	splices = m.addressed(splices, i, op, in)
	splices, err := e.clearedByPath(splices)
	if err != nil {
		return nil, err
	}
	if e.bindings == nil && e.target.sole {
		if splices, err = e.clearedFallbacks(splices); err != nil {
			return nil, err
		}
	}
	if e.lone == nil {
		return splices, nil
	}
	var more []splice
	if e.bindings != nil {
		more, err = e.setBeside()
	} else {
		more, err = m.clearedNext(i, op, e.r, e.sem, e.lone, e.target)
	}
	if err != nil {
		return nil, err
	}
	return append(splices, more...), nil
}

// clearedByPath adds the splices clearing the other annotations stating the same of the target by its path.
func (e *layoutEdit) clearedByPath(splices []splice) ([]splice, error) {
	m, i, op := e.m, e.i, e.op
	for _, other := range e.byPath {
		if other == e.site {
			continue
		}
		stated, err := m.editable(i, op, symbols.DocNameOf(other.Scope))
		if err != nil {
			return nil, err
		}
		removed, err := m.clearUnreferenced(i, op, e.sem, stated, other, e.target.sym)
		if err != nil {
			return nil, err
		}
		splices = append(splices, m.addressed([]splice{removed}, i, op, stated)...)
	}
	return splices, nil
}

// clearedFallbacks adds the splices clearing the annotations the target falls back to once its own is cleared.
func (e *layoutEdit) clearedFallbacks(splices []splice) ([]splice, error) {
	cleared := []ast.Node{e.site.Node}
	for _, other := range e.in.fallbackSites(e.sem, e.target, e.site) {
		if slices.Contains(cleared, other.Node) {
			continue
		}
		cleared = append(cleared, other.Node)
		more, err := e.m.clearedFor(e.i, e.op, e.r, e.sem, other, e.target)
		if err != nil {
			return nil, err
		}
		splices = append(splices, more...)
	}
	return splices, nil
}

// loneNodeSite is the annotation drawing the node of target in the view the operation edits the
// drawing of, when that view draws one node of the element as no owner's and the edit may rewrite it.
func (m Model) loneNodeSite(i int, op Operation, renderer *view.Renderer, sem *semantics.Model, target layoutTarget) *semantics.LayoutSite {
	if target.site != nil || op.Annotation != semantics.LayoutFQN && op.Annotation != semantics.StyleFQN {
		return nil
	}
	viewSym := target.view
	if viewSym == nil && op.ImportedFrom != "" {
		viewSym, _ = m.viewNamed(i, op.ImportedFrom, "", "")
	}
	if viewSym == nil {
		return nil
	}
	site, ok := sem.LayoutOf(viewSym, target.sym)
	if op.Annotation == semantics.StyleFQN {
		site, ok = sem.StyleOf(viewSym, target.sym)
	}
	if !ok || site.General != nil || (site.View == nil) != (target.view == nil) || symbols.DocNameOf(site.Scope) != m.Source.Name() ||
		!renderer.LoneNodeOf(viewSym, target.sym) {
		return nil
	}
	return site
}

// readBy is the first workspace view drawing one node of target by site, the first drawing a node
// for each usage by it, and, where none reads it, the annotation of its type a view reads instead.
func (m Model) readBy(renderer *view.Renderer, sem *semantics.Model, site *semantics.LayoutSite, target layoutTarget) (lone, each *symbols.Symbol, winner *semantics.LayoutSite) {
	if target.owner == nil {
		return nil, nil, nil
	}
	return m.readers(renderer, sem, site, target)
}

// readers is readBy for target whatever name the operation gives it.
func (m Model) readers(renderer *view.Renderer, sem *semantics.Model, site *semantics.LayoutSite, target layoutTarget) (lone, each *symbols.Symbol, winner *semantics.LayoutSite) {
	var views []*symbols.Symbol
	m.Index.Registered(func(_ string, syms []*symbols.Symbol) {
		for _, sym := range syms {
			if _, usage := sym.Decl.(*ast.Usage); usage && semantics.IsView(sym) && !m.Index.IsLibraryDocument(sym.DocName) && !slices.Contains(views, sym) {
				views = append(views, sym)
			}
		}
	})
	slices.SortFunc(views, func(a, b *symbols.Symbol) int {
		return cmp.Or(strings.Compare(a.DocName, b.DocName), cmp.Compare(a.DeclSpan.Offset, b.DeclSpan.Offset))
	})
	for _, viewSym := range views {
		// The whole rendering, not what it draws alone: only that reads every Style.
		rendering, err := renderer.Render(viewSym)
		if err != nil {
			continue
		}
		drawn := rendering.Drawn()
		if slices.ContainsFunc(sem.LayoutSitesOf(target.sym), func(of *semantics.LayoutSite) bool { return of.Node == site.Node && drawn.Applied(of) }) {
			switch one := renderer.LoneNodeOf(viewSym, target.sym); {
			case one && lone == nil:
				lone = viewSym
			case !one && each == nil:
				each = viewSym
			}
		}
		for _, other := range sem.LayoutSitesOf(target.sym) {
			if winner == nil && other.TypeFQN == site.TypeFQN && other.Node != site.Node && drawn.Applied(other) {
				winner = other
			}
		}
	}
	if lone != nil || each != nil {
		winner = nil
	}
	return lone, each, winner
}

// aboutText names an annotation by what it is about, as written.
func aboutText(site *semantics.LayoutSite) string {
	var names []string
	for _, qn := range symbols.MetadataAboutRefs(site.Node) {
		names = append(names, qn.Text())
	}
	if len(names) == 0 {
		return "the element it is stated in"
	}
	return strings.Join(names, ", ")
}

// editable is the model of the document named, which a statement the edit rewrites is in; one
// without writable source refuses the edit.
func (m Model) editable(i int, op Operation, docName string) (Model, error) {
	in, ok := m.inDocument(docName)
	if !ok {
		return Model{}, &Error{Failure: FailureReferencedElsewhere, OperationIndex: i,
			Message: fmt.Sprintf("a %s of %s is stated in %s; this edit cannot rewrite that document",
				layoutTypeName(op.Annotation), m.label(op), docLabel(docName))}
	}
	return in, nil
}

// statedByUsagePath are the annotations of type typeFQN the workspace states outside a view about
// sym by the path of a usage inheriting it, one for each statement, the document's own first.
func (m Model) statedByUsagePath(r *resolve.Resolver, sem *semantics.Model, sym *symbols.Symbol, typeFQN string) []*semantics.LayoutSite {
	var out []*semantics.LayoutSite
	for _, site := range sem.LayoutSitesOf(sym) {
		if site.TypeFQN != typeFQN || !site.About || site.View != nil || site.General != nil {
			continue
		}
		if sem.AboutUsage(site, sym) && len(m.namesOf(r, site, sym)) > 0 &&
			!slices.ContainsFunc(out, func(seen *semantics.LayoutSite) bool { return seen.Node == site.Node }) {
			out = append(out, site)
		}
	}
	slices.SortStableFunc(out, func(a, b *semantics.LayoutSite) int {
		return cmp.Compare(boolInt(symbols.DocNameOf(a.Scope) != m.Source.Name()), boolInt(symbols.DocNameOf(b.Scope) != m.Source.Name()))
	})
	return out
}

// besideSites are the other annotations stated where site is about the one node of target, one
// for each statement, less those outside a view that another view draws a node of each usage by.
func (m Model) besideSites(renderer *view.Renderer, sem *semantics.Model, site *semantics.LayoutSite, target layoutTarget) []*semantics.LayoutSite {
	var out []*semantics.LayoutSite
	seen := []ast.Node{site.Node}
	for _, other := range sem.LayoutSitesOf(target.sym) {
		if slices.Contains(seen, other.Node) || other.TypeFQN != site.TypeFQN || other.General != nil ||
			(other.View == nil) != (site.View == nil) || other.View != nil && other.View.Decl != site.View.Decl {
			continue
		}
		seen = append(seen, other.Node)
		if _, each, _ := m.readers(renderer, sem, other, target); other.View == nil && each != nil {
			// One a view draws a node of each usage by places those nodes, not this one alone.
			continue
		}
		out = append(out, other)
	}
	return out
}

// setFeatures are those of known a set of the one node rewrites in site and each of beside: the
// ones the edit binds and the ones every one of them binds, leaving what only some state.
func setFeatures(known []string, site *semantics.LayoutSite, beside []*semantics.LayoutSite, bindings []MetadataValue) []string {
	binds := func(of *semantics.LayoutSite, feature string) bool {
		return slices.ContainsFunc(of.Bindings, func(b semantics.MetadataBinding) bool { return b.Feature == feature })
	}
	var features []string
	for _, feature := range known {
		stated := slices.ContainsFunc(bindings, func(b MetadataValue) bool { return b.Feature == feature })
		if stated || binds(site, feature) && !slices.ContainsFunc(beside, func(other *semantics.LayoutSite) bool { return !binds(other, feature) }) {
			features = append(features, feature)
		}
	}
	return features
}

// lessWrittenFalse is known less the features site binds `false` that the edit states none of,
// where every or one of beside, the other statements, binds none: no drawing shows such a switch.
func (m Model) lessWrittenFalse(known []string, site *semantics.LayoutSite, beside []*semantics.LayoutSite, bindings []MetadataValue, every bool) []string {
	content := m.Source.Bytes()
	return slices.DeleteFunc(slices.Clone(known), func(feature string) bool {
		if slices.ContainsFunc(bindings, func(b MetadataValue) bool { return b.Feature == feature }) {
			return false
		}
		at := slices.IndexFunc(site.Bindings, func(b semantics.MetadataBinding) bool { return b.Feature == feature && b.Value != nil })
		if at < 0 || symbols.DocNameOf(site.Scope) != m.Source.Name() {
			return false
		}
		span := m.tokenSpan(site.Bindings[at].Value.Span())
		return string(content[span.Offset:span.End()]) == "false" && (every || slices.ContainsFunc(beside, func(other *semantics.LayoutSite) bool {
			return !slices.ContainsFunc(other.Bindings, func(b semantics.MetadataBinding) bool { return b.Feature == feature })
		}))
	})
}

// setBeside gives each of the annotations beside the one drawing the one node of the target what the
// edit states: the features it rewrites in them all, leaving the ones only some of them state.
func (e *layoutEdit) setBeside() ([]splice, error) {
	m, i, op, r, site, beside, target, bindings, all := e.m, e.i, e.op, e.r, e.lone, e.beside, e.target, e.bindings, e.besideFeatures
	var splices []splice
	for k, other := range beside {
		in, err := m.editable(i, op, symbols.DocNameOf(other.Scope))
		if err != nil {
			return nil, err
		}
		features := all
		if placed := op.Annotation == semantics.LayoutFQN; op.Drawn || placed {
			features = in.lessWrittenFalse(all, other, append(slices.Concat(beside[:k], beside[k+1:]), site), bindings, placed)
		}
		if all := in.namesOf(r, other, target.sym); len(all) < len(symbols.MetadataAboutRefs(other.Node)) {
			// One about another element too keeps that element's, and what it alone states of the node.
			split := in.dropAboutRefs(other, all)
			if slices.ContainsFunc(other.Bindings, func(b semantics.MetadataBinding) bool { return !slices.Contains(features, b.Feature) }) {
				split = append(split, in.splitAnnotation(other, all, bindings, features))
			}
			splices = append(splices, m.addressed(split, i, op, in)...)
		} else {
			splices = append(splices, m.addressed(in.updateAnnotation(other, bindings, features), i, op, in)...)
		}
	}
	return splices, nil
}

// clearedNext clears the element of target from each annotation that would draw its one node
// once site, cleared, is gone: those stated where site is that the renderer reads after it.
func (m Model) clearedNext(i int, op Operation, r *resolve.Resolver, sem *semantics.Model, site *semantics.LayoutSite, target layoutTarget) ([]splice, error) {
	var splices []splice
	for _, other := range sem.LayoutSitesOf(target.sym) {
		if other == site || other.Node == site.Node || other.TypeFQN != site.TypeFQN || other.General != nil {
			continue
		}
		// A property removed in a drawing leaves the Styles stating others; a Style cleared by name leaves none.
		if op.Drawn && site.Style != nil && site.TypeFQN == semantics.StyleFQN && !restates(other.Style, site.Style) {
			continue
		}
		if other.View != nil && (site.View == nil || other.View.Decl != site.View.Decl) {
			continue
		}
		if other.View == nil && site.View != nil {
			if op.Drawn && op.ImportedFrom == "" {
				return nil, &Error{Failure: FailureOverlappingEdits, OperationIndex: i,
					Message: fmt.Sprintf("%s is drawn next by a %s stated outside %s; clear it with an inline import",
						m.label(op), layoutTypeName(op.Annotation), op.View)}
			}
			continue
		}
		in, err := m.editable(i, op, symbols.DocNameOf(other.Scope))
		if err != nil {
			return nil, err
		}
		if all := in.namesOf(r, other, target.sym); len(all) < len(symbols.MetadataAboutRefs(other.Node)) {
			splices = append(splices, m.addressed(in.dropAboutRefs(other, all), i, op, in)...)
		} else {
			removed, err := m.clearUnreferenced(i, op, sem, in, other, target.sym)
			if err != nil {
				return nil, err
			}
			splices = append(splices, m.addressed([]splice{removed}, i, op, in)...)
		}
	}
	return splices, nil
}

// clearedFor removes what site, about every usage of target's member, states of it: the names it
// gives the member, or the annotation when it names nothing else.
func (m Model) clearedFor(i int, op Operation, r *resolve.Resolver, sem *semantics.Model, site *semantics.LayoutSite, target layoutTarget) ([]splice, error) {
	docName := symbols.DocNameOf(site.Scope)
	in, ok := m.inDocument(docName)
	if !ok {
		return nil, &Error{Failure: FailureReferencedElsewhere, OperationIndex: i,
			Message: fmt.Sprintf("a %s of %s is stated in %s; this edit cannot rewrite that document",
				layoutTypeName(op.Annotation), m.label(op), docLabel(docName))}
	}
	target.owner, target.owners, target.sole = nil, nil, false
	if named, others := in.sharedAboutRefs(r, sem, site, target); others {
		return m.addressed(in.dropAboutRefs(site, named), i, op, in), nil
	}
	removed, err := m.clearUnreferenced(i, op, sem, in, site, target.sym)
	if err != nil {
		return nil, err
	}
	return m.addressed([]splice{removed}, i, op, in), nil
}

// inStatingView turns an inline operation read from a view's drawing into one on that view
// when its body states the annotation about the element: the view draws its own, not the inline one.
func (m Model) inStatingView(i int, op Operation, sem *semantics.Model) Operation {
	if op.View != "" || op.ImportedFrom == "" || annotationDeclared(op) {
		return op
	}
	target, err := m.layoutElement(i, op, sem)
	viewSym, viewErr := m.viewNamed(i, op.ImportedFrom, "", "")
	if err != nil || viewErr != nil {
		return op.declared()
	}
	for _, site := range sem.LayoutSitesOf(target.sym) {
		if site.TypeFQN != op.Annotation || site.General != nil || site.View == nil || site.View.Decl != viewSym.Decl {
			continue
		}
		if target.owner != nil {
			// One stated through the declaring owner places every inheritor's: the view is given this owner's own.
			if sem.MemberLayoutOwner(site, target.sym) == nil || !target.through(sem, site) && !sem.AboutDeclared(site, target.sym) {
				continue
			}
		} else if via, declaring := sem.MemberLayoutOwner(site, target.sym), target.sym.Owner(); via != nil && declaring != nil &&
			via.Decl != declaring.Decl && via.Kind.IsDefinition() && sem.Conforms(via, declaring) {
			// One naming the member as an inheriting definition's is that definition's node's.
			continue
		}
		op.View = op.ImportedFrom
		return op
	}
	if m.inlineSiteThrough(sem, target, op.Annotation) != nil {
		return op
	}
	if bindings, err := m.layoutBindings(i, op); err == nil && bindings == nil && takesDeclared(sem, target, op) {
		// Cleared in the drawing of one usage, what is stated of the member as declared stays every other usage's.
		return op
	}
	// The member as declared is every usage's: it is written only where an annotation is already about it so,
	// and no Layout a request states apart from this node's.
	if declared, err := m.layoutElement(i, op.declared(), sem); op.apart && op.Annotation == semantics.LayoutFQN || err != nil || !placedAsDeclared(sem, declared.sym, op.Annotation) {
		return op
	}
	return op.declared()
}

// placedAsDeclared reports whether a Layout, or an annotation of typeFQN, outside every view is about
// sym as declared: one in its body, or one naming it through no owner that inherits it.
func placedAsDeclared(sem *semantics.Model, sym *symbols.Symbol, typeFQN string) bool {
	declaring := sym.Owner()
	return slices.ContainsFunc(sem.LayoutSitesOf(sym), func(site *semantics.LayoutSite) bool {
		if site.TypeFQN != semantics.LayoutFQN && site.TypeFQN != typeFQN || site.View != nil {
			return false
		}
		via := sem.MemberLayoutOwner(site, sym)
		return (via == nil || declaring == nil || via.Decl == declaring.Decl || !sem.Conforms(via, declaring)) && sem.AboutDeclared(site, sym)
	})
}

// statedForAll is the annotation the view states about the member as declared, every node's drawn of
// it, which a drawing's operation clears when the view states none about the node alone.
func (m Model) statedForAll(i int, op Operation, sem *semantics.Model, target layoutTarget) *semantics.LayoutSite {
	if bindings, err := m.layoutBindings(i, op); !op.Drawn || target.view == nil || err != nil || bindings != nil {
		return nil
	}
	for _, site := range sem.LayoutSitesOf(target.sym) {
		if site.TypeFQN == op.Annotation && site.General == nil && site.View != nil && site.View.Decl == target.view.Decl &&
			symbols.DocNameOf(site.Scope) == m.Source.Name() && sem.AboutDeclared(site, target.sym) {
			return site
		}
	}
	return nil
}

// fallbackSites are the annotations, stated where site is, that still apply to the inherited member
// target once site no longer names it: one about more usages than target's, or about it as declared.
func (m Model) fallbackSites(sem *semantics.Model, target layoutTarget, site *semantics.LayoutSite) []*semantics.LayoutSite {
	var out []*semantics.LayoutSite
	every := target
	every.alike = true
	for _, other := range sem.LayoutSitesOf(target.sym) {
		if other == site || other.TypeFQN != site.TypeFQN || other.General != nil ||
			other.View != nil && (site.View == nil || other.View.Decl != site.View.Decl) {
			continue
		}
		if site.TypeFQN == semantics.StyleFQN && !restates(other.Style, site.Style) {
			continue
		}
		if every.through(sem, other) && every.nearness(sem, other) < every.nearness(sem, site) || !every.through(sem, other) && sem.AboutDeclared(other, target.sym) {
			out = append(out, other)
		}
	}
	return out
}

func first(sites []*semantics.LayoutSite) *semantics.LayoutSite {
	if len(sites) == 0 {
		return nil
	}
	return sites[0]
}

// restates reports whether the Style other states a property removed does too, which a node
// drawn by other once removed is gone would show again.
func restates(other, removed *semantics.Style) bool {
	if other == nil || removed == nil {
		return false
	}
	return other.Fill != "" && removed.Fill != "" || other.Line != "" && removed.Line != "" || other.Text != "" && removed.Text != "" ||
		other.LineWidth != 0 && removed.LineWidth != 0 ||
		other.Font != "" && removed.Font != "" || other.FontSize != 0 && removed.FontSize != 0 ||
		other.Bold && removed.Bold || other.Italic && removed.Italic
}

// inlineSiteThrough reports whether an annotation outside every view is stated about the
// inherited member target through the owner inheriting it, which an inline operation rewrites.
func (m Model) inlineSiteThrough(sem *semantics.Model, target layoutTarget, typeFQN string) *semantics.LayoutSite {
	if target.owner == nil {
		return nil
	}
	var found *semantics.LayoutSite
	most := -1
	for _, site := range sem.LayoutSitesOf(target.sym) {
		if site.TypeFQN != typeFQN || site.General != nil || site.View != nil || !target.through(sem, site) {
			continue
		}
		if n := target.nearness(sem, site); n > most {
			found, most = site, n
		}
	}
	return found
}

// nearness ranks the sites naming target through its owners: one through its owner before one through
// a definition typing that owner, then the one naming the most owners, as the renderer picks.
func (target layoutTarget) nearness(sem *semantics.Model, site *semantics.LayoutSite) int {
	n, _ := sem.NamedThrough(site, target.owners)
	if via := sem.MemberLayoutOwner(site, target.sym); via != nil && via.Decl == target.owner.Decl {
		n += len(target.owners) + 1
	}
	return n
}

// throughDefinition reports whether target names a member through a definition inheriting it,
// whose statement about the member its specializations follow and no usage of another shares.
func (target layoutTarget) throughDefinition() bool {
	return target.owner != nil && len(target.owners) == 1 && target.owner.Kind.IsDefinition()
}

// inheriting is the innermost owner target is drawn under that inherits what is drawn in it.
func (target layoutTarget) inheriting() *symbols.Symbol {
	inner := target.sym
	for _, owner := range slices.Backward(target.owners) {
		if declaring := inner.Owner(); declaring == nil || declaring.Decl != owner.Decl {
			return owner
		}
		inner = owner
	}
	return target.owner
}

// through reports whether site names the inherited member target through the owners it is drawn
// under, or through a definition inheriting it that types the owner.
func (target layoutTarget) through(sem *semantics.Model, site *semantics.LayoutSite) bool {
	via := sem.MemberLayoutOwner(site, target.sym)
	if via == nil {
		return false
	}
	if via.Decl != target.owner.Decl {
		declaring := target.sym.Owner()
		return target.alike && !via.IsFeature() && declaring != nil && via.Decl != declaring.Decl && sem.Conforms(via, declaring) && sem.Conforms(target.owner, via)
	}
	if !target.alike {
		// Stated apart, one naming a usage above the target's owners is a deeper usage's.
		if above := len(site.Through) - len(target.owners) - 1; target.apart && above >= 0 && site.Through[above].IsFeature() {
			return false
		}
		return sem.NamesUsage(site, target.owners)
	}
	_, ok := sem.NamedThrough(site, target.owners)
	return ok
}

// checkCopies refuses operations read from a drawing that edit apart the nodes drawn of one element
// that one annotation is about, or only some of those the annotation in the element's body is about.
func (m Model) checkCopies(ops []Operation) error {
	c := &copiesCheck{m: m, ops: ops, beside: map[int]*semantics.LayoutSite{},
		edits: map[writtenAnnotation][]int{}, copies: map[writtenAnnotation][]string{}, unalike: map[writtenAnnotation]bool{}}
	besides := map[int]*semantics.LayoutSite{}
	for i, op := range ops {
		if len(op.Copies) == 0 || op.Target == "" || op.Annotation == "" {
			continue
		}
		delete(c.beside, i)
		key := c.written(i, op)
		besides[i] = c.beside[i]
		if c.edits[key] = append(c.edits[key], i); len(c.edits[key]) > 1 {
			ops[i].repeats = key.site != nil
			continue
		}
		c.keys = append(c.keys, key)
		c.copied(i, op, key)
	}
	for i, own := range besides {
		ops[i].clearedBeside = own != nil && slices.ContainsFunc(c.keys, func(k writtenAnnotation) bool { return k.site == own })
	}
	for _, key := range c.keys {
		if err := c.refusal(key); err != nil {
			return err
		}
	}
	for i, op := range ops {
		ops[i].apart = statedApart(ops, op)
	}
	return nil
}

// writtenAnnotation is the annotation an operation writes: one already stated is the one written,
// whichever of the nodes it is about is named.
type writtenAnnotation struct {
	typeFQN, view, target string
	site                  *semantics.LayoutSite
}

// copiesCheck is checkCopies over one request: the annotations its operations write and the nodes each is about.
type copiesCheck struct {
	m        Model
	ops      []Operation
	sem      *semantics.Model
	renderer *view.Renderer
	// beside is the annotation still about a node once the one written no longer names it.
	beside map[int]*semantics.LayoutSite
	keys   []writtenAnnotation
	edits  map[writtenAnnotation][]int
	copies map[writtenAnnotation][]string
	// unalike marks an annotation a specialization's node follows, which is edited alike or not at all.
	unalike map[writtenAnnotation]bool
}

// written is the annotation operation i, as op, writes.
func (c *copiesCheck) written(i int, op Operation) writtenAnnotation {
	m := c.m
	if c.sem == nil {
		var r *resolve.Resolver
		r, c.sem = m.resolver()
		c.renderer = view.NewRenderer(c.sem, r, nil)
	}
	sem := c.sem
	op = m.inStatingView(i, op, sem)
	named := writtenAnnotation{typeFQN: op.Annotation, view: op.View, target: op.Target}
	target, err := m.layoutTargets(i, op, sem)
	if err != nil || target.site != nil {
		return named
	}
	// A Layout a part inheriting the member states is not the member's own, stated beside it.
	target.apart = target.apart || target.owner == nil && op.Annotation == semantics.LayoutFQN && statedApart(c.ops, op)
	in, err := m.layoutDocument(i, op, sem, target)
	if err != nil {
		return named
	}
	site := in.layoutSite(sem, target, op.Annotation, m.edgePerOwner(c.renderer, target))
	if site != nil && target.owner != nil {
		c.beside[i] = first(in.fallbackSites(sem, target, site))
	}
	if site == nil {
		site = in.statedForAll(i, op, sem, target)
	}
	if site == nil {
		return named
	}
	return writtenAnnotation{typeFQN: op.Annotation, view: op.View, site: site}
}

// copied records, for operation i writing key, which of the other nodes drawn of its element key is about too.
func (c *copiesCheck) copied(i int, op Operation, key writtenAnnotation) {
	ops := c.ops
	for _, cp := range op.Copies {
		copied := op.as(cp)
		at := slices.IndexFunc(ops, func(other Operation) bool {
			return other.Annotation == op.Annotation && other.Target == copied.Target && other.View == copied.View &&
				other.ImportedFrom == copied.ImportedFrom && !sameAnnotationValue(other, op)
		})
		own := c.written(i, copied)
		switch follows := c.m.followsDefinition(i, op, copied, c.sem); {
		case follows && at >= 0 && (own.site == nil && own.view == key.view && ops[at].Layout == nil || own.site != nil && own.site == key.site):
			// A specialization's node follows the statement unless the request states a Layout of its own.
			// One another view draws follows no statement of this view.
			c.copies[key], c.unalike[key] = append(c.copies[key], cp.FQN), true
		case !follows && own == key:
			c.copies[key] = append(c.copies[key], cp.FQN)
		case at >= 0 && own.site != nil && (key.view == "" || key.view == own.view):
			// One stated in another view draws nothing of this one.
			ops[at].generalStated = op.Route != nil || op.Style != nil
		}
	}
	sort.Strings(c.copies[key])
}

// refusal is the error of the operations writing key that edit apart the nodes key is about, if any do.
func (c *copiesCheck) refusal(key writtenAnnotation) error {
	ops, names, at := c.ops, c.copies[key], c.edits[key]
	overlapping := func(i int, format string, args ...any) error {
		return &Error{Failure: FailureOverlappingEdits, OperationIndex: i, Message: fmt.Sprintf(format, args...)}
	}
	apart := slices.IndexFunc(at, func(i int) bool { return !sameAnnotationValue(ops[at[0]], ops[i]) })
	op, what := ops[at[max(apart, 0)]], layoutTypeName(key.typeFQN)
	// The annotation in a member's body is about every node of it; so is one naming no usage of them.
	inBody := key.view == "" && key.target == op.Declared && key.site == nil || key.site != nil && !key.site.About
	told := names[0] != names[len(names)-1]
	if c.unalike[key] {
		return overlapping(at[0], msgEditAlike, what, inView(key.view), strings.Join(slices.Compact(names), " and "))
	}
	if len(names) < 2 || apart < 0 && (!inBody && !told || len(at) >= len(names)) {
		return nil
	}
	if !told {
		return overlapping(at[max(apart, 0)], "%d nodes drawn are each %s, and one %s%s is about them all; edit them alike", len(names), names[0], what, inView(key.view))
	}
	both := strings.Join(slices.Compact(names), " and ")
	// Edits apart read the same in either order; one edit of some nodes is told where to state the rest.
	if inBody && apart < 0 {
		return overlapping(at[0], "%s are the one member %s, and only the %s in its body is about them both; state a %s about each in the body of a view",
			both, cmp.Or(op.Declared, op.Target), what, what)
	}
	return overlapping(at[max(apart, 0)], msgEditAlike, what, inView(key.view), both)
}

// statedApart reports whether ops state for another node drawn of op's element what differs from op's.
func statedApart(ops []Operation, op Operation) bool {
	return len(op.Copies) > 0 && slices.ContainsFunc(ops, func(other Operation) bool {
		return other.Annotation == op.Annotation && other.View == op.View && other.ImportedFrom == op.ImportedFrom &&
			other.Target != op.Target && !sameAnnotationValue(other, op) &&
			slices.ContainsFunc(op.Copies, func(c view.DrawioCopy) bool { return c.FQN == other.Target })
	})
}

// followsDefinition reports whether copied is op's member drawn for a specialization of the
// definition op names it through: that node follows what its general states, so it is no copy to edit alike.
func (m Model) followsDefinition(i int, op, copied Operation, sem *semantics.Model) bool {
	target, err := m.layoutElement(i, op, sem)
	if err != nil || target.sym == nil {
		return false
	}
	general := target.sym.Owner()
	if target.owner != nil {
		if general = target.owner; !target.throughDefinition() {
			return false
		}
	}
	other, err := m.layoutElement(i, copied, sem)
	return err == nil && general != nil && general.Kind.IsDefinition() && other.throughDefinition() &&
		other.sym.Decl == target.sym.Decl && other.owner.Decl != general.Decl && sem.Conforms(other.owner, general)
}

// checkDragged refuses first the inline operation of a node the file moved that no body takes, so
// the refusal names the node dragged rather than one pinned with it.
func (m Model) checkDragged(ops []Operation) error {
	var sem *semantics.Model
	for i, op := range ops {
		if !op.Dragged || op.ImportedFrom == "" {
			continue
		}
		if sem == nil {
			_, sem = m.resolver()
		}
		var refusal *Error
		if _, err := m.layoutTargets(i, m.inStatingView(i, op, sem), sem); errors.As(err, &refusal) && refusal.Failure == FailureReferencedElsewhere {
			return err
		}
	}
	return nil
}

// as is op about another node drawn of its element, in the body of the view that drew that node.
func (op Operation) as(c view.DrawioCopy) Operation {
	op.Target, op.Declared = c.FQN, c.Declared
	if op.ImportedFrom != "" {
		op.ImportedFrom = c.View
	} else if op.View != "" {
		op.View = c.View
	}
	return op
}

// copyNames names, each once and in order, the nodes drawn of op's element.
func copyNames(op Operation) []string {
	var names []string
	for _, c := range op.Copies {
		names = append(names, c.FQN)
	}
	sort.Strings(names)
	return slices.Compact(names)
}

// sameAnnotationValue reports whether two operations write the same geometry.
func sameAnnotationValue(a, b Operation) bool {
	return reflect.DeepEqual(a.Layout, b.Layout) && reflect.DeepEqual(a.Route, b.Route) && reflect.DeepEqual(a.Style, b.Style)
}

// takesGenerals reports whether target's owner follows, stating none of its own for the
// member, a Route or Style a general states: what an emptied one of its own stands in for.
func takesGenerals(sem *semantics.Model, target layoutTarget, typeFQN string) bool {
	if !target.throughDefinition() {
		return false
	}
	var site *semantics.LayoutSite
	ok := false
	switch typeFQN {
	case semantics.RouteFQN:
		site, ok = sem.GeneralsMemberRouteOf(target.view, target.owner, target.sym.Name)
	case semantics.StyleFQN:
		site, ok = sem.GeneralsMemberStyleOf(target.view, target.owner, target.sym.Name)
	}
	return ok && statesAny(site)
}

// takesDeclared reports whether target is a member one usage inherits, cleared alone in a drawing with no view
// to state it, that a Route or Style outside every view still draws as declared: the usage's body is
// the usage's alone, so its own statement is emptied there and the declared member's is left.
func takesDeclared(sem *semantics.Model, target layoutTarget, op Operation) bool {
	if !op.Drawn || op.View != "" || target.owner == nil || len(target.owners) != 1 || target.owner.Kind.IsDefinition() || len(copyNames(op)) > 1 ||
		op.Annotation != semantics.RouteFQN && op.Annotation != semantics.StyleFQN {
		return false
	}
	return slices.ContainsFunc(sem.LayoutSitesOf(target.sym), func(site *semantics.LayoutSite) bool {
		return site.TypeFQN == op.Annotation && site.General == nil && site.View == nil &&
			sem.MemberLayoutOwner(site, target.sym) == nil && sem.AboutDeclared(site, target.sym) && statesAny(site)
	})
}

// statesAny reports whether a Route states a waypoint or a Style a colour or font.
func statesAny(site *semantics.LayoutSite) bool {
	return site.Route != nil && len(site.Route.Points) > 0 || site.Style != nil && !site.Style.Empty()
}

// readIn is the view whose body an inline operation's element was drawn by: the nested one a
// drawing was imported from, else the rendering the operation names.
func (op Operation) readIn() string {
	if op.ImportedFrom != "" {
		return op.ImportedFrom
	}
	return op.Rendering
}

// statedInRendering reports whether the view an inline operation was read from states in its
// own body the annotation it draws the target by: one written beside the element would change nothing there.
func (m Model) statedInRendering(i int, op Operation, read string, sem *semantics.Model, renderer *view.Renderer, target layoutTarget) bool {
	if op.View != "" || read == "" || strings.HasPrefix(read, "#") || op.Target == "" || target.sym == nil {
		return false
	}
	viewSym, err := m.viewNamed(i, read, "", "")
	if err != nil || viewSym == nil {
		return false
	}
	if target.owner == nil {
		// The statement an edit in the view would rewrite: none naming the target as another owner's.
		target.view = viewSym
		site := m.layoutSite(sem, target, op.Annotation, func() bool {
			drawn, err := renderer.DrawnIn(viewSym)
			return err == nil && drawn.EdgePerOwner(target.sym)
		})
		// One about a usage of the member by its path is that usage's node's, not the declared one's.
		return site != nil && sem.AboutDeclared(site, target.sym)
	}
	if !target.throughDefinition() {
		// A usage's is found by its path, where the view it was imported from states it.
		return false
	}
	var site *semantics.LayoutSite
	var ok bool
	switch op.Annotation {
	case semantics.LayoutFQN:
		site, ok = sem.MemberLayoutOf(viewSym, target.owner, target.sym.Name)
	case semantics.RouteFQN:
		site, ok = sem.MemberRouteOf(viewSym, target.owner, target.sym.Name)
	case semantics.StyleFQN:
		site, ok = sem.MemberStyleOf(viewSym, target.owner, target.sym.Name)
	}
	return ok && site.View != nil && site.View.Decl == viewSym.Decl
}

// layoutTarget is what a layout operation annotates: the element, the view whose
// body states the annotation (nil inline), and, for a member reached through an
// owner inheriting it (`Machines::VehicleStates::start`), that owner and the
// name the `about` clause states: as the operation wrote it in a view's body,
// the member's own in the owner's body, where an annotation in no view goes.
type layoutTarget struct {
	sym, view, owner *symbols.Symbol
	// owners are the elements a member reached through owner is drawn under, outermost first, owner last.
	owners []*symbols.Symbol
	// alike marks an operation read from a drawing, which edits every node drawn of the member:
	// an annotation about every usage's may be the one it rewrites.
	alike bool
	// apart marks an operation whose request states the member's nodes apart: an annotation in the
	// view about the member in a part inheriting it is that part's node's, not the one it writes.
	apart bool
	// sole marks the only node drawn of the member, cleared in a drawing: every annotation about it goes.
	sole  bool
	about string
	// unknown is the refusal of about as naming no declaration, which stands for a Route
	// where the view draws no edge for owner's member.
	unknown error
	// site is the annotation itself when the operation declares it, as a
	// setNote or setPicture may: it is rewritten whatever else the element carries.
	site *semantics.LayoutSite
}

// addressed labels splices as operation i's, addressed to in's document.
func (m Model) addressed(splices []splice, i int, op Operation, in Model) []splice {
	label := m.label(op)
	var doc string
	if in.Source.Name() != m.Source.Name() {
		doc = in.Source.Name()
	}
	for j := range splices {
		splices[j].opIndex, splices[j].target, splices[j].doc = i, label, doc
	}
	return splices
}

// layoutDocument is the model of the document written: the view's when one is
// named, else the element's own. A document without writable source refuses.
func (m Model) layoutDocument(i int, op Operation, sem *semantics.Model, target layoutTarget) (Model, error) {
	owner, declares := target.sym, "it"
	switch {
	case target.view != nil:
		owner, declares = target.view, op.View
	case target.owner != nil:
		owner, declares = target.owner, notationName(target.owner)
	}
	docName := owner.DocName
	if target.site != nil {
		docName = symbols.DocNameOf(target.site.Scope)
	} else if through := m.inlineSiteThrough(sem, target, op.Annotation); target.view == nil && through != nil {
		// An inherited member has no inline annotation but the one stated through its owner, wherever that is.
		docName = symbols.DocNameOf(through.Scope)
	} else if stated := m.declaredSiteElsewhere(sem, target, op); stated != nil {
		docName = symbols.DocNameOf(stated.Scope)
	} else if site := ownersSite(sem, target, op.Annotation); site != nil {
		docName = symbols.DocNameOf(site.Scope)
	}
	in, ok := m.inDocument(docName)
	if !ok {
		where := docLabel(docName)
		if m.Index.IsLibraryDocument(docName) {
			where = "the bundled library file " + where
		}
		return Model{}, &Error{Failure: FailureReferencedElsewhere, OperationIndex: i,
			Message: fmt.Sprintf("a %s of %s is stated in %s, which declares %s; this edit cannot rewrite that document",
				layoutTypeName(op.Annotation), m.label(op), where, declares)}
	}
	return in, nil
}

// ownersSite is the annotation in no view naming target's member as its inheriting owner's
// that a rendering reads first, wherever it is stated: the one an edit rewrites.
func ownersSite(sem *semantics.Model, target layoutTarget, typeFQN string) *semantics.LayoutSite {
	if target.view != nil || target.owner == nil {
		return nil
	}
	for _, site := range sem.LayoutSitesOf(target.sym) {
		if site.TypeFQN != typeFQN || site.General != nil || site.View != nil {
			continue
		}
		if via := sem.MemberLayoutOwner(site, target.sym); via != nil && via.Decl == target.owner.Decl {
			return site
		}
	}
	return nil
}

// declaredSiteElsewhere is the annotation another document states, outside every view, about the
// element an inline operation names as declared, when the element's own document states none.
func (m Model) declaredSiteElsewhere(sem *semantics.Model, target layoutTarget, op Operation) *semantics.LayoutSite {
	if target.view != nil || target.owner != nil {
		return nil
	}
	var elsewhere *semantics.LayoutSite
	for _, site := range sem.LayoutSitesOf(target.sym) {
		if site.TypeFQN != op.Annotation || site.General != nil || site.View != nil || !sem.AboutDeclared(site, target.sym) {
			continue
		}
		if symbols.DocNameOf(site.Scope) == target.sym.DocName {
			return nil
		}
		if elsewhere == nil {
			elsewhere = site
		}
	}
	return elsewhere
}

// layoutBindings spells the geometry an operation writes, feature by feature,
// or nil when the operation clears the annotation.
func (m Model) layoutBindings(i int, op Operation) ([]MetadataValue, error) {
	switch op.Annotation {
	case semantics.LayoutFQN:
		return m.layoutValues(i, op)
	case semantics.RouteFQN:
		return m.routeValues(i, op)
	case semantics.CanvasFQN:
		return canvasValues(i, op)
	case semantics.StyleFQN:
		return m.styleValues(i, op)
	case semantics.NoteFQN:
		return m.noteValues(i, op)
	case semantics.PictureFQN:
		return pictureValues(i, op)
	}
	return nil, nil
}

func (m Model) noteValues(i int, op Operation) ([]MetadataValue, error) {
	n := op.NoteBox
	if n == nil {
		return nil, nil
	}
	if strings.TrimSpace(n.Text) == "" {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("a Note of %s shows no text; clear the Note to drop it", m.label(op))}
	}
	out := []MetadataValue{{"text", stringLiteral(n.Text)}, {"x", realLiteral(n.X)}, {"y", realLiteral(n.Y)}}
	if n.HasSize {
		out = append(out, MetadataValue{"width", realLiteral(n.Width)}, MetadataValue{"height", realLiteral(n.Height)})
	}
	return out, nil
}

func pictureValues(i int, op Operation) ([]MetadataValue, error) {
	p := op.Picture
	if p == nil {
		return nil, nil
	}
	if p.Location == "" {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("a Picture of %s names no file to show; clear the Picture to drop it", op.Target)}
	}
	if p.Width <= 0 || p.Height <= 0 {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("a Picture of %s needs a positive width and height", op.Target)}
	}
	out := []MetadataValue{{"location", stringLiteral(p.Location)}, {"x", realLiteral(p.X)}, {"y", realLiteral(p.Y)},
		{"width", realLiteral(p.Width)}, {"height", realLiteral(p.Height)}}
	if p.Alt != "" {
		out = append(out, MetadataValue{"alt", stringLiteral(p.Alt)})
	}
	if p.Above {
		out = append(out, MetadataValue{"above", "true"})
	}
	return out, nil
}

func (m Model) layoutValues(i int, op Operation) ([]MetadataValue, error) {
	l := op.Layout
	if l == nil {
		return nil, nil
	}
	if l.Unplaced {
		if l.HasSize {
			return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
				Message: fmt.Sprintf("a Layout of %s cannot size its node without placing it", m.label(op))}
		}
		if !l.Collapsed {
			return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
				Message: fmt.Sprintf("a Layout of %s places nothing and folds nothing; clear the Layout to drop it", m.label(op))}
		}
		return []MetadataValue{{"collapsed", "true"}}, nil
	}
	out := []MetadataValue{{"x", realLiteral(l.X)}, {"y", realLiteral(l.Y)}}
	if l.HasSize {
		out = append(out, MetadataValue{"width", realLiteral(l.Width)}, MetadataValue{"height", realLiteral(l.Height)})
	}
	if l.Collapsed {
		out = append(out, MetadataValue{"collapsed", "true"})
	}
	return out, nil
}

func (m Model) routeValues(i int, op Operation) ([]MetadataValue, error) {
	if op.Route == nil {
		return nil, nil
	}
	if len(op.Route.Points) == 0 {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("a Route of %s needs at least one waypoint; clear the Route to route it straight", m.label(op))}
	}
	values := make([]string, 0, 2*len(op.Route.Points))
	for _, p := range op.Route.Points {
		values = append(values, realLiteral(p.X), realLiteral(p.Y))
	}
	return []MetadataValue{{"points", "(" + strings.Join(values, ", ") + ")"}}, nil
}

func canvasValues(i int, op Operation) ([]MetadataValue, error) {
	if op.Canvas == nil {
		return nil, nil
	}
	var out []MetadataValue
	if op.Canvas.Unit != "" {
		out = append(out, MetadataValue{"unit", stringLiteral(op.Canvas.Unit)})
	}
	if op.Canvas.HasSize {
		out = append(out, MetadataValue{"width", realLiteral(op.Canvas.Width)}, MetadataValue{"height", realLiteral(op.Canvas.Height)})
	}
	if len(out) == 0 {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("a Canvas of %s binds neither a unit nor a size; clear the Canvas to drop it", op.Target)}
	}
	return out, nil
}

func (m Model) styleValues(i int, op Operation) ([]MetadataValue, error) {
	if op.Style == nil {
		return nil, nil
	}
	var out []MetadataValue
	for _, c := range []struct{ feature, color string }{{"fill", op.Style.Fill}, {"line", op.Style.Line}, {"text", op.Style.Text}} {
		if c.color == "" {
			continue
		}
		if !semantics.IsHexColor(c.color) {
			return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
				Message: fmt.Sprintf("the %s of a Style of %s is %q, not a colour written #RRGGBB", c.feature, m.label(op), c.color)}
		}
		out = append(out, MetadataValue{c.feature, stringLiteral(strings.ToUpper(c.color))})
	}
	if op.Style.LineWidth < 0 {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("the lineWidth of a Style of %s is negative", m.label(op))}
	}
	if math.IsInf(op.Style.LineWidth, 0) || math.IsNaN(op.Style.LineWidth) {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("the lineWidth of a Style of %s is not a finite number", m.label(op))}
	}
	if op.Style.LineWidth > 0 {
		out = append(out, MetadataValue{"lineWidth", realLiteral(op.Style.LineWidth)})
	}
	if op.Style.Font != "" {
		out = append(out, MetadataValue{"font", stringLiteral(op.Style.Font)})
	}
	if op.Style.FontSize < 0 {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("the fontSize of a Style of %s is negative", m.label(op))}
	}
	if op.Style.FontSize > 0 {
		out = append(out, MetadataValue{"fontSize", realLiteral(op.Style.FontSize)})
	}
	if op.Style.Bold {
		out = append(out, MetadataValue{"bold", "true"})
	}
	if op.Style.Italic {
		out = append(out, MetadataValue{"italic", "true"})
	}
	if len(out) == 0 {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("a Style of %s states nothing; clear the Style to drop it", m.label(op))}
	}
	return out, nil
}

// realLiteral spells a coordinate as the notation's Real literal.
func realLiteral(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// stringLiteral spells s as the notation's String literal.
func stringLiteral(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\t", `\t`)
	return `"` + s + `"`
}

// layoutTargets resolves the element an operation lays out and the view whose
// body states the layout, wherever in the workspace each is declared. A view
// body states an annotation `about` a qualified name, so an element reached by
// none — its own or an owner's name missing — is placed inline or not at all.
func (m Model) layoutTargets(i int, op Operation, sem *semantics.Model) (layoutTarget, error) {
	var target layoutTarget
	var err error
	switch {
	case annotationDeclared(op):
		return m.declaredAnnotation(i, op, sem)
	case op.Annotation == semantics.CanvasFQN && (op.Target != "" || op.Declaration.Len == 0):
		target.sym, err = m.viewNamed(i, op.Target, op.DeclarationDoc,
			fmt.Sprintf("%s is no view; a Canvas sizes the drawing surface of a view", op.Target))
	case op.Annotation == semantics.PictureFQN:
		target.sym, err = m.viewNamed(i, op.Target, op.DeclarationDoc,
			fmt.Sprintf("%s is no view; a Picture is drawn on the canvas of a view", op.Target))
	default:
		target, err = m.layoutElement(i, op, sem)
	}
	if err != nil {
		return layoutTarget{}, err
	}
	if op.Annotation == semantics.PictureFQN {
		if op.View != "" {
			return layoutTarget{}, &Error{Failure: FailureInvalidValue, OperationIndex: i,
				Message: "a Picture is stated in the body of the view it is drawn on; name that view as the target and no other"}
		}
		if !semantics.IsView(target.sym) {
			return layoutTarget{}, &Error{Failure: FailureNotAView, OperationIndex: i,
				Message: fmt.Sprintf("%s is no view; a Picture is drawn on the canvas of a view", m.label(op))}
		}
		return target, nil
	}
	if op.Annotation != semantics.CanvasFQN && op.View != "" && target.owner == nil && !qualified(target.sym) {
		return layoutTarget{}, &Error{Failure: FailureNotNamed, OperationIndex: i,
			Message: fmt.Sprintf("%s has no qualified name for the body of %s to state a %s about; write it inline, without a view",
				m.label(op), op.View, layoutTypeName(op.Annotation))}
	}
	if op.Annotation == semantics.CanvasFQN {
		if op.View != "" {
			return layoutTarget{}, &Error{Failure: FailureInvalidValue, OperationIndex: i,
				Message: "a Canvas is stated in the body of the view it sizes; name that view as the target and no other"}
		}
		if !semantics.IsView(target.sym) {
			return layoutTarget{}, &Error{Failure: FailureNotAView, OperationIndex: i,
				Message: fmt.Sprintf("%s is no view; a Canvas sizes the drawing surface of a view", m.label(op))}
		}
		return target, nil
	}
	if op.View == "" {
		if target.owner != nil && m.inlineSiteThrough(sem, target, op.Annotation) == nil {
			// A definition's body is its own and its specializations'; a usage's is shared with the other nodes drawn of the member.
			if names := copyNames(op); len(names) > 1 && !target.throughDefinition() {
				return layoutTarget{}, &Error{Failure: FailureReferencedElsewhere, OperationIndex: i,
					Message: fmt.Sprintf("%s are a member their owners inherit, declared elsewhere; state a %s about each in the body of a view",
						strings.Join(names, " and "), layoutTypeName(op.Annotation))}
			}
			if len(target.owners) == 1 {
				// Stated in the body of the owner inheriting the member, which is that owner's alone, by the member's own name.
				target.about = source.QualifiedNameOf([]string{target.sym.Name})
				return target, nil
			}
			// A body an owner inherits in turn is every such owner's: nothing stated in it is this one's alone.
			return layoutTarget{}, &Error{Failure: FailureReferencedElsewhere, OperationIndex: i,
				Message: fmt.Sprintf("%s is a member %s inherits, declared elsewhere; state the %s about it in the body of a view",
					op.Target, notationName(target.inheriting()), layoutTypeName(op.Annotation))}
		}
		if !inlineAnnotationAdmitted(target.sym) {
			return layoutTarget{}, &Error{Failure: FailureNotNamed, OperationIndex: i,
				Message: fmt.Sprintf("%s ends in ';' where no body is written and has no qualified name; no %s can be stated about it",
					m.label(op), layoutTypeName(op.Annotation))}
		}
		return target, nil
	}
	target.view, err = m.viewNamed(i, op.View, "",
		fmt.Sprintf("%s is no view; a %s applies in the view whose body states it", op.View, layoutTypeName(op.Annotation)))
	if err != nil {
		return layoutTarget{}, err
	}
	return target, nil
}

// inlineAnnotationAdmitted reports whether sym's declaration may open a body for an inline annotation: every
// declaration but a `then` edge whose production ends in ';' or whose target is the member after the keyword.
func inlineAnnotationAdmitted(sym *symbols.Symbol) bool {
	edge, isEdge := sym.Decl.(*ast.SuccessionEdge)
	if !isEdge || sym.OwnerScope == nil || sym.OwnerScope.Node() == nil {
		return true
	}
	// `then done;` admits a body, but the editor has no place to open one: the `done` the keyword introduces
	// is declared between the keyword and the ';', so the body would land on the member before.
	if edge.TargetMember != nil {
		return false
	}
	return ast.SuccessionAdmitsBody(sym.OwnerScope.Node(), edge)
}

// annotationDeclared reports whether the operation reaches a Note or Picture
// annotation by its own declaration rather than by the element it annotates.
func annotationDeclared(op Operation) bool {
	return (op.Annotation == semantics.NoteFQN || op.Annotation == semantics.PictureFQN) && op.Target == "" && op.Declaration.Len > 0
}

// declaredAnnotation is the Note or Picture annotation declared at the
// operation's span, as the site of the element it annotates, in the view it
// is stated in.
func (m Model) declaredAnnotation(i int, op Operation, sem *semantics.Model) (layoutTarget, error) {
	if op.View != "" {
		return layoutTarget{}, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("a %s reached by its declaration is stated where it is; name no view", layoutTypeName(op.Annotation))}
	}
	root, err := m.declarationRoot(i, op)
	if err != nil {
		return layoutTarget{}, err
	}
	sym := root.DeclaredAt(op.Declaration)
	if sym == nil {
		return layoutTarget{}, &Error{Failure: FailureUnknownTarget, OperationIndex: i,
			Message: fmt.Sprintf("nothing is declared at %s of this model", m.at(op))}
	}
	site, elem := sem.LayoutSiteDeclaredBy(sym)
	if site == nil || site.TypeFQN != op.Annotation {
		return layoutTarget{}, &Error{Failure: FailureNotAnnotated, OperationIndex: i,
			Message: fmt.Sprintf("what is declared at %s is no %s annotation", m.at(op), layoutTypeName(op.Annotation))}
	}
	return layoutTarget{sym: elem, view: site.View, site: site}, nil
}

// layoutElement is the element a layout operation names or declares; a name no
// declaration answers to may still reach an inherited member through the owner
// a rendering draws it under, as `Machines::VehicleStates::start` does its start.
func (m Model) layoutElement(i int, op Operation, sem *semantics.Model) (layoutTarget, error) {
	sym, err := m.element(i, op)
	if err == nil {
		return layoutTarget{sym: sym, apart: op.apart}, nil
	}
	var refusal *Error
	if !errors.As(err, &refusal) || refusal.Failure != FailureUnknownTarget || op.Target == "" || !memberAnnotation(op.Annotation) {
		return layoutTarget{}, err
	}
	names, ok := source.QualifiedNameSegments(op.Target)
	if !ok || len(names) < 2 {
		return layoutTarget{}, err
	}
	// The owner may be inherited in turn: the longest name declared, then the members drawn under it.
	var owners []*symbols.Symbol
	for n := len(names) - 1; n > 0 && owners == nil; n-- {
		if declared, declaredErr := m.declaredOnceIn(i, source.QualifiedNameOf(names[:n]), op.DeclarationDoc); declaredErr == nil {
			owners = []*symbols.Symbol{declared}
		}
	}
	if owners == nil {
		return layoutTarget{}, err
	}
	for _, name := range names[len(symbols.NameChain(owners[0])):] {
		member, ok := sem.LookupMember(owners[len(owners)-1], name)
		if !ok {
			return layoutTarget{}, err
		}
		owners = append(owners, member)
	}
	n := len(owners) - 1
	return layoutTarget{sym: owners[n], owner: owners[n-1], owners: owners[:n], about: op.Target, unknown: err, alike: (op.ImportedFrom != "" || len(op.Copies) > 0) && !op.apart, apart: op.apart}, nil
}

// memberAnnotation reports whether an annotation of type fqn may be stated about a member
// through an owner inheriting it: those a node carries, and the Route of that owner's edge.
func memberAnnotation(fqn string) bool {
	return fqn == semantics.LayoutFQN || fqn == semantics.StyleFQN || fqn == semantics.NoteFQN || fqn == semantics.RouteFQN
}

// viewNamed is the view name names, among the views so named: the one of doc
// when a document is stated, else the edited document's own, since that is the
// view a rendering of it shows, else the one view of the workspace. A name
// naming declarations but no view is refused with noView.
func (m Model) viewNamed(i int, name, doc, noView string) (*symbols.Symbol, error) {
	declaring := m.declared(name)
	var views, own []*symbols.Symbol
	for _, sym := range declaring {
		if !semantics.IsView(sym) {
			continue
		}
		views = append(views, sym)
		if sym.DocName == m.Source.Name() {
			own = append(own, sym)
		}
	}
	if len(views) == 0 && len(declaring) > 0 {
		return nil, &Error{Failure: FailureNotAView, OperationIndex: i, Message: noView}
	}
	if doc == "" && len(own) == 1 {
		return own[0], nil
	}
	return oneOf(i, name, doc, views)
}

// checkPlaceable refuses a Layout, Route or Style of an element the rendering
// it applies in does not draw as a node or an edge: the view's rendering for a
// view-local one, any rendering for an inline one. A Style colours either.
func (m Model) checkPlaceable(i int, op Operation, renderer *view.Renderer, sem *semantics.Model, target layoutTarget) error {
	sym, viewSym := target.sym, target.view
	if op.Annotation == semantics.CanvasFQN || op.Annotation == semantics.PictureFQN ||
		op.Annotation == semantics.NoteFQN && viewSym == nil && semantics.IsView(sym) {
		return nil
	}
	if op.Annotation == semantics.RouteFQN && target.owner != nil && !m.steeredPerOwner(renderer, target) {
		return target.unknown
	}
	wantNode := op.Annotation != semantics.RouteFQN
	wantEdge := op.Annotation != semantics.LayoutFQN
	role := "an edge a Route steers"
	switch op.Annotation {
	case semantics.LayoutFQN:
		role = "a node a Layout positions"
	case semantics.StyleFQN:
		role = "a node or an edge a Style colours"
	case semantics.NoteFQN:
		role = "a node or an edge a Note annotates"
	}
	if viewSym == nil {
		node, edge := renderer.DrawsAnywhere(sym)
		if !(wantNode && node) && !(wantEdge && edge) {
			return &Error{Failure: FailureNotDrawn, OperationIndex: i,
				Message: fmt.Sprintf("no rendering draws %s as %s", m.label(op), role)}
		}
		return nil
	}
	drawn, err := renderer.DrawnIn(viewSym)
	if err != nil {
		return &Error{Failure: FailureNotDrawn, OperationIndex: i,
			Message: fmt.Sprintf("%s does not render: %v", op.View, err)}
	}
	var placed bool
	exposed := sym
	if target.owner != nil {
		exposed = target.owner
		placed = wantNode && drawn.MemberNode(target.owner, sym) || wantEdge && drawn.MemberEdge(target.owner, sym)
	} else {
		placed = wantNode && drawn.Node(sym) || wantEdge && drawn.Edge(sym)
	}
	if placed || m.placedNested(renderer, viewSym, target.owner, sym, wantNode, wantEdge) {
		return nil
	}
	// A view draws what it exposes and, under those nodes, their members: a
	// part of an exposed usage's type is drawn without being exposed itself.
	if !m.exposes(sem, viewSym, exposed) {
		return &Error{Failure: FailureNotExposed, OperationIndex: i,
			Message: fmt.Sprintf("%s does not expose %s, so a %s in its body would place nothing",
				op.View, m.label(op), layoutTypeName(op.Annotation))}
	}
	return &Error{Failure: FailureNotDrawn, OperationIndex: i,
		Message: fmt.Sprintf("the rendering of %s does not draw %s as %s", op.View, m.label(op), role)}
}

// edgePerOwner reports, when asked, whether target's view, or in no view some rendering, draws
// the edge of its element once for each owner having it.
func (m Model) edgePerOwner(renderer *view.Renderer, target layoutTarget) func() bool {
	return func() bool {
		if target.view == nil {
			return view.EdgePerOwner(target.sym)
		}
		drawn, err := renderer.DrawnIn(target.view)
		return err == nil && drawn.EdgePerOwner(target.sym)
	}
}

// steeredPerOwner reports whether target's view, or in no view some rendering, draws an edge for
// its member as its owner's, which alone a Route may name through an owner inheriting the member.
func (m Model) steeredPerOwner(renderer *view.Renderer, target layoutTarget) bool {
	if target.view == nil {
		return view.EdgePerOwner(target.sym)
	}
	drawn, err := renderer.DrawnIn(target.view)
	return err == nil && drawn.EdgePerOwner(target.sym) && drawn.MemberEdge(target.owner, target.sym)
}

// checkSteered refuses a Route stated in a view that draws its element as an n-ary dot with a
// segment to each end: no rendering follows such a Route, so writing one would move no line.
func (m Model) checkSteered(i int, op Operation, renderer *view.Renderer, target layoutTarget) error {
	if op.Annotation != semantics.RouteFQN || target.view == nil {
		return nil
	}
	for drawing := target.view; drawing != nil && semantics.IsView(drawing); drawing = drawing.Owner() {
		if drawn, err := renderer.DrawnIn(drawing); err == nil && drawn.Dot(target.view, target.sym) {
			return &Error{Failure: FailureNotDrawn, OperationIndex: i,
				Message: fmt.Sprintf("%s draws %s as a dot with a segment to each of its ends, which no Route steers",
					op.View, m.label(op))}
		}
	}
	return nil
}

// placedNested reports whether a view enclosing viewSym draws sym, as a node or an edge, reading
// viewSym's body: a nested view is drawn in the kind of the view it is nested in.
func (m Model) placedNested(renderer *view.Renderer, viewSym, owner, sym *symbols.Symbol, wantNode, wantEdge bool) bool {
	for outer := viewSym.Owner(); outer != nil && semantics.IsView(outer); outer = outer.Owner() {
		drawn, err := renderer.DrawnIn(outer)
		if err != nil {
			continue
		}
		if owner != nil {
			if drawn.MemberNodeIn(viewSym, owner, sym) {
				return true
			}
		} else if wantNode && drawn.NodeIn(viewSym, sym) || wantEdge && drawn.EdgeIn(viewSym, sym) {
			return true
		}
	}
	return false
}

// checkLane refuses a Layout about a performer with several swimlanes in the rendering it
// was moved in unless the operation names, as Within, the nodes holding the lane that
// Layout places: the first of them, drawn or folded away. The other lanes are drawn around
// their nodes, so the Layout would move a lane the operation did not, and a client is not
// trusted to know which. An inline Layout names that rendering, or its performer has one lane.
func (m Model) checkLane(i int, op Operation, renderer *view.Renderer, target layoutTarget) error {
	if op.Annotation != semantics.LayoutFQN || op.Layout == nil || target.owner != nil || !renderer.Performer(target.sym) {
		return nil
	}
	in := op.View
	if target.view == nil {
		if in = op.Rendering; in == "" {
			if !renderer.PerformsInSeveral(target.sym) {
				return nil
			}
			return &Error{Failure: FailureNotDrawn, OperationIndex: i,
				Message: fmt.Sprintf("%s performs in several actions, so a rendering may draw it several swimlanes and its Layout places one, the outermost or the first; name the view or pseudo-view it was dragged in and, for a swimlane, the nodes it is drawn in",
					m.label(op))}
		}
	}
	drawn, err := m.drawnIn(i, in, renderer, target)
	if err != nil {
		return err
	}
	lanes := drawn.Lanes(target.sym)
	if len(lanes) < 2 || m.namesLane(op.Within, lanes) {
		return nil
	}
	return &Error{Failure: FailureNotDrawn, OperationIndex: i,
		Message: fmt.Sprintf("%s has several swimlanes in %s and its Layout places one, the outermost or the first, drawn or folded away; drag that swimlane instead, naming the nodes it is drawn in, outermost first, a node with no name by an empty name",
			m.label(op), in)}
}

// namesLane reports whether within names the nodes the first of lanes is drawn in and those
// of no other: a name stands for whichever of its declarations the rendering drew there,
// and an empty one for a node no qualified name reaches.
func (m Model) namesLane(within []string, lanes []view.DrawnLane) bool {
	names := func(lane view.DrawnLane) bool {
		if len(lane.Holders) != len(within) {
			return false
		}
		for at, holder := range lane.Holders {
			if within[at] == "" {
				if m.qualified(holder) {
					return false
				}
			} else if !slices.ContainsFunc(m.declared(within[at]), func(sym *symbols.Symbol) bool {
				at := sym.Origin()
				return at.Doc == holder.Doc && at.Span == holder.Span
			}) {
				return false
			}
		}
		return true
	}
	return names(lanes[0]) && !slices.ContainsFunc(lanes[1:], names)
}

// qualified reports whether a qualified name reaches the declaration at origin: it and
// each of its owners is named.
func (m Model) qualified(origin symbols.Origin) bool {
	root := m.Index.DocumentRoot(origin.Doc)
	if root == nil || !origin.Located() {
		return false
	}
	sym := root.DeclaredAt(origin.Span)
	if sym == nil || !sym.Named() {
		return false
	}
	for scope := sym.OwnerScope; scope != nil && scope.Owner() != nil; scope = scope.Owner().OwnerScope {
		if !scope.Owner().Named() {
			return false
		}
	}
	return true
}

// drawnIn is what the rendering a performer's Layout was moved in draws: the view the
// operation states it in, or for an inline one the view or pseudo-view named as rendering.
// The view a Layout is stated in may not render, which checkPlaceable reports: nil then.
func (m Model) drawnIn(i int, rendering string, renderer *view.Renderer, target layoutTarget) (*view.Drawn, error) {
	viewSym := target.view
	if viewSym == nil {
		if kind, exposing, ok := view.ParsePseudoView(rendering); ok {
			exposed := view.PseudoViewExposed(m.Index, m.Source.Name(), exposing)
			if exposed == nil {
				return nil, &Error{Failure: FailureUnknownTarget, OperationIndex: i,
					Message: fmt.Sprintf("%s names nothing in %s for the pseudo-view %s to render", exposing, docLabel(m.Source.Name()), rendering)}
			}
			drawn, err := renderer.DrawnExposed(exposed, kind)
			if err != nil {
				return nil, &Error{Failure: FailureNotDrawn, OperationIndex: i,
					Message: fmt.Sprintf("%s does not render: %v", rendering, err)}
			}
			return drawn, nil
		}
		var err error
		if viewSym, err = m.viewNamed(i, rendering, "",
			fmt.Sprintf("%s is no view or pseudo-view; name the rendering the swimlane was dragged in", rendering)); err != nil {
			return nil, err
		}
	}
	drawn, err := renderer.DrawnIn(viewSym)
	if err != nil && target.view == nil {
		return nil, &Error{Failure: FailureNotDrawn, OperationIndex: i,
			Message: fmt.Sprintf("%s does not render: %v", rendering, err)}
	}
	return drawn, nil
}

// exposes reports whether view exposes sym or an element sym is nested in.
func (m Model) exposes(sem *semantics.Model, viewSym, sym *symbols.Symbol) bool {
	exposed, err := sem.ExposedElements(viewSym)
	if err != nil {
		return false
	}
	for cur := sym; cur != nil; cur = cur.Owner() {
		for _, e := range exposed {
			if e == cur || (e.Decl != nil && e.Decl == cur.Decl) {
				return true
			}
		}
	}
	return false
}

// layoutSite is the annotation of type typeFQN the operation rewrites: the one
// stated in viewSym's body about sym, or, for an inline operation, the one
// applying in every view; nil when none is stated in m's document. A Route
// naming a general steers a specialization edge, which no operation edits.
func (m Model) layoutSite(sem *semantics.Model, target layoutTarget, typeFQN string, edgePerOwner func() bool) *semantics.LayoutSite {
	sym := target.sym
	var found *semantics.LayoutSite
	most := -1
	for _, site := range sem.LayoutSitesOf(sym) {
		if site.TypeFQN != typeFQN || site.General != nil || symbols.DocNameOf(site.Scope) != m.Source.Name() {
			continue
		}
		via := sem.MemberLayoutOwner(site, sym)
		if target.owner != nil {
			// Of those naming the member through its owners, the one naming the most of them is its own.
			if n := target.nearness(sem, site); n > most && reachedSite(sem, target, site, via) {
				found, most = site, n
			}
			continue
		}
		if !inheritingOwners(sem, target, site, via, edgePerOwner) && statedFor(site, target) {
			return site
		}
	}
	return found
}

// statedFor reports whether site is stated where target is edited: in its view's body, in no
// view's for an inline one, or as the note a view states of itself.
func statedFor(site *semantics.LayoutSite, target layoutTarget) bool {
	return statedIn(site, target.view) ||
		target.view == nil && site.TypeFQN == semantics.NoteFQN && site.View.Decl == target.sym.Decl
}

// statedIn reports whether site is stated in the body of viewSym, or in no view's where viewSym is nil.
func statedIn(site *semantics.LayoutSite, viewSym *symbols.Symbol) bool {
	if viewSym == nil || site.View == nil {
		return viewSym == nil && site.View == nil
	}
	return site.View.Decl == viewSym.Decl
}

// reachedSite reports whether site, whose `about` names the member through via, is the target's own as
// a member reached through its owners, stated where the target is edited.
func reachedSite(sem *semantics.Model, target layoutTarget, site *semantics.LayoutSite, via *symbols.Symbol) bool {
	if !target.through(sem, site) {
		return false
	}
	if target.throughDefinition() && (via == nil || via.Decl != target.owner.Decl) {
		// A general's statement is its other specializations' too: the definition is given its own.
		return false
	}
	return statedIn(site, target.view)
}

// inheritingOwners reports whether site, whose `about` names the declared member through via, is the
// annotation of an owner inheriting the member rather than the member's own.
func inheritingOwners(sem *semantics.Model, target layoutTarget, site *semantics.LayoutSite, via *symbols.Symbol, edgePerOwner func() bool) bool {
	sym, typeFQN := target.sym, site.TypeFQN
	declaring := sym.Owner()
	switch {
	case target.view == nil && site.View == nil && declaring != nil &&
		(via != nil && via.Decl != declaring.Decl && sem.Conforms(via, declaring) || !sem.AboutDeclared(site, sym)):
		// One stated about the member through an owner inheriting it places that owner's alone.
		return true
	case target.apart && site.View != nil && via != nil && via.IsFeature() && declaring != nil && via.Decl != declaring.Decl && sem.HasMember(via, sym):
		// So does one a view states through a part inheriting it, beside the member's own in one request.
		return true
	case memberAnnotation(typeFQN) && via != nil && declaring != nil && via.Decl != declaring.Decl &&
		via.Kind.IsDefinition() && sem.Conforms(via, declaring) && (typeFQN != semantics.RouteFQN || edgePerOwner()):
		// One naming sym as an inheriting definition's is that definition's node's, not this one's:
		// a Route only where the view draws sym's edge once per owner.
		return true
	}
	return false
}

// aboutStatement is the head of an annotation of type typeFQN stated about what about names.
func aboutStatement(typeFQN, about string) string {
	return "metadata " + typeFQN + " about " + about
}

// insertAnnotation is the insertion of a new annotation of type typeFQN: inline
// in the body of the element, or stated about it in the body of the view or, for
// a member reached through an owner inheriting it in no view, of that owner.
func (m Model) insertAnnotation(typeFQN string, bindings []MetadataValue, target layoutTarget) splice {
	owner := target.sym
	text := "@" + typeFQN
	switch {
	case target.view == nil && target.owner != nil:
		owner, text = target.owner, aboutStatement(typeFQN, target.about)
	case target.view != nil:
		owner = target.view
		about := target.about
		if about == "" {
			about = notationName(target.sym)
		}
		text = aboutStatement(typeFQN, about)
	}
	ins := m.memberInsertion(owner.Decl, text+" "+writeBindings(bindings))
	return splice{span: ins.span, text: ins.text}
}

// sharedAboutRefs are the names site's `about` clause gives target when it also names
// another element, which a rewrite in place would move too, and whether it names another.
func (m Model) sharedAboutRefs(r *resolve.Resolver, sem *semantics.Model, site *semantics.LayoutSite, target layoutTarget) ([]*ast.QualifiedName, bool) {
	if site == nil || !site.About || target.site != nil {
		return nil, false
	}
	var naming []*ast.QualifiedName
	others := false
	for _, qn := range symbols.MetadataAboutRefs(site.Node) {
		sym, ok := r.ResolveQualified(site.Scope, qn)
		switch {
		case !ok || sym == nil:
		case sym.Decl == target.sym.Decl && m.aboutOwnerIs(r, sem, site, qn, sym, target):
			naming = append(naming, qn)
		default:
			others = true
		}
	}
	if !others {
		return nil, false
	}
	return naming, true
}

// namesInheriting reports whether site's `about` clause names sym as the member of a definition
// inheriting it, whose node that name draws apart from the declaring owner's.
func (m Model) namesInheriting(r *resolve.Resolver, sem *semantics.Model, site *semantics.LayoutSite, sym *symbols.Symbol) bool {
	declaring := sym.Owner()
	if declaring == nil || !memberAnnotation(site.TypeFQN) {
		return false
	}
	for _, qn := range m.namesOf(r, site, sym) {
		if n := len(qn.Parts); n > 1 {
			if via, ok := r.PartSymbol(qn, n-2); ok && via != nil && via.Decl != declaring.Decl && via.Kind.IsDefinition() && sem.Conforms(via, declaring) {
				return true
			}
		}
	}
	return false
}

// namesOf are the names of site's `about` clause that resolve to sym.
func (m Model) namesOf(r *resolve.Resolver, site *semantics.LayoutSite, sym *symbols.Symbol) []*ast.QualifiedName {
	var out []*ast.QualifiedName
	for _, qn := range symbols.MetadataAboutRefs(site.Node) {
		if named, ok := r.ResolveQualified(site.Scope, qn); ok && named != nil && named.Decl == sym.Decl {
			out = append(out, qn)
		}
	}
	return out
}

// aboutOwnerIs reports whether the `about` name qn positions member as a member of owner, by
// the rule MemberLayoutOwner resolves by; with a nil owner, as no member another owner inherits.
func (m Model) aboutOwnerIs(r *resolve.Resolver, sem *semantics.Model, site *semantics.LayoutSite, qn *ast.QualifiedName, member *symbols.Symbol, target layoutTarget) bool {
	named := &semantics.LayoutSite{About: true, Scope: site.Scope}
	if n := len(qn.Parts); n > 1 {
		named.Via, _ = r.PartSymbol(qn, n-2)
		for i := 0; i < n-1 && named.Via != nil; i++ {
			if part, ok := r.PartSymbol(qn, i); ok && part != nil {
				named.Through = append(named.Through, part)
			}
		}
	}
	if target.owner != nil {
		// A name about fewer of the owners than the site rewritten is about other usages' too.
		if target.sole {
			return target.through(sem, named) || sem.AboutDeclared(named, member)
		}
		return target.through(sem, named) && target.nearness(sem, named) >= target.nearness(sem, site)
	}
	return sem.AboutDeclared(named, member)
}

// dropAboutRefs removes the names dropped from site's `about` clause, each with the comma
// separating it from the names kept; a comment between the names is left where it is.
func (m Model) dropAboutRefs(site *semantics.LayoutSite, dropped []*ast.QualifiedName) []splice {
	refs := symbols.MetadataAboutRefs(site.Node)
	content := m.Source.Bytes()
	blank := func(at int) bool { return at >= 0 && at < len(content) && (content[at] == ' ' || content[at] == '\t') }
	var out []splice
	keptBefore := false
	for j, qn := range refs {
		if !slices.Contains(dropped, qn) {
			keptBefore = true
			continue
		}
		start, end := qn.Span().Offset, m.tokenSpan(qn.Span()).End()
		if keptBefore {
			if comma, ok := m.commaBetween(m.tokenSpan(refs[j-1].Span()).End(), start); ok {
				out = append(out, splice{span: comma})
			}
			for blank(start - 1) {
				start--
			}
		} else if comma, ok := m.commaBetween(end, refs[j+1].Span().Offset); ok {
			after := comma.End()
			for blank(after) {
				after++
			}
			out = append(out, splice{span: source.Span{Offset: comma.Offset, Len: after - comma.Offset}})
		}
		out = append(out, splice{span: source.Span{Offset: start, Len: end - start}})
	}
	return out
}

// commaBetween is the span of the last comma token of [from, to).
func (m Model) commaBetween(from, to int) (source.Span, bool) {
	tokens := m.tokenData().tokens
	for k := sort.Search(len(tokens), func(k int) bool { return tokens[k].Span.Offset >= to }) - 1; k >= 0 && tokens[k].Span.Offset >= from; k-- {
		if tokens[k].Kind == lexer.Comma {
			return tokens[k].Span, true
		}
	}
	return source.Span{}, false
}

// splitAnnotation restates site, unnamed, about the element alone under each of its names, with
// bindings written into the copy's body, on the line after site, so it applies where site does.
func (m Model) splitAnnotation(site *semantics.LayoutSite, names []*ast.QualifiedName, bindings []MetadataValue, features []string) splice {
	content := m.Source.Bytes()
	body := writeBindings(bindings)
	if lbrace, rbrace := m.bodyBraces(site.Node.Span()); rbrace.Len > 0 {
		edits := m.updateAnnotation(site, bindings, features)
		slices.SortStableFunc(edits, func(a, b splice) int { return b.span.Offset - a.span.Offset })
		body = string(content[lbrace.Offset:rbrace.End()])
		for _, e := range edits {
			at := e.span.Offset - lbrace.Offset
			body = body[:at] + e.text + body[at+e.span.Len:]
		}
	}
	typed := site.TypeFQN
	if qn := annotationType(site.Node); qn != nil {
		span := m.tokenSpan(qn.Span())
		typed = string(content[span.Offset:span.End()])
		if qn.Global && !strings.HasPrefix(typed, "$") {
			typed = "$::" + typed
		}
	}
	about := make([]string, len(names))
	for k, name := range names {
		about[k] = string(content[name.Span().Offset:m.tokenSpan(name.Span()).End()])
	}
	ins := m.memberInsertionAfter(site.Node, aboutStatement(typed, strings.Join(about, ", "))+" "+body)
	return splice{span: ins.span, text: ins.text}
}

// annotationType is the type an annotation is written with, nil when it names none.
func annotationType(node ast.Node) *ast.QualifiedName {
	switch d := node.(type) {
	case *ast.PrefixMetadata:
		return d.Type
	case *ast.Usage:
		for _, rel := range d.Relationships {
			if rel != nil && rel.Kind == ast.RelTyping {
				qn, _ := rel.Target.(*ast.QualifiedName)
				return qn
			}
		}
	}
	return nil
}

// writeBindings spells an annotation body on one line.
func writeBindings(bindings []MetadataValue) string {
	parts := make([]string, len(bindings))
	for j, b := range bindings {
		parts[j] = b.Feature + " = " + b.Value + ";"
	}
	if len(parts) == 0 {
		return "{ }"
	}
	return "{ " + strings.Join(parts, " ") + " }"
}

// updateAnnotation rewrites an annotation in place: the value of each feature
// it already binds, a removal of each it binds and the operation drops, and an
// insertion of each the operation adds, after the last binding kept.
func (m Model) updateAnnotation(site *semantics.LayoutSite, bindings []MetadataValue, features []string) []splice {
	wanted := map[string]string{}
	for _, b := range bindings {
		wanted[b.Feature] = b.Value
	}
	known := map[string]bool{}
	for _, f := range features {
		known[f] = true
	}
	var out []splice
	bound := map[string]bool{}
	var lastKept *ast.Usage
	for _, b := range site.Bindings {
		if !known[b.Feature] || b.Node == nil {
			continue
		}
		literal, keep := wanted[b.Feature]
		if !keep {
			out = append(out, splice{span: m.bindingSpan(b.Node)})
			continue
		}
		bound[b.Feature] = true
		lastKept = b.Node
		if b.Value == nil {
			continue
		}
		out = append(out, splice{span: m.tokenSpan(b.Value.Span()), text: literal})
	}
	var missing []MetadataValue
	for _, b := range bindings {
		if !bound[b.Feature] {
			missing = append(missing, b)
		}
	}
	if len(missing) > 0 {
		out = append(out, m.bindingInsertion(site.Node, lastKept, missing))
	}
	return out
}

// bindingSpan is the bytes a binding member's removal takes: the member, its
// `;`, and the whitespace before it on its line.
func (m Model) bindingSpan(member *ast.Usage) source.Span {
	content := m.Source.Bytes()
	start := member.Span().Offset
	end := m.tokenSpan(member.Span()).End()
	if semi, ok := m.terminator(member); ok && semi.End() > end {
		end = semi.End()
	}
	for start > 0 && (content[start-1] == ' ' || content[start-1] == '\t') {
		start--
	}
	if start > 0 && content[start-1] == '\n' && onlyWhitespace(content[start:member.Span().Offset]) {
		start--
		if start > 0 && content[start-1] == '\r' {
			start--
		}
	}
	return source.Span{Offset: start, Len: end - start}
}

// bindingInsertion inserts bindings into an annotation body after the last
// binding kept, or at the body's opening brace when none is; each on the line
// of the last binding when the body is written on one line, else on its own.
func (m Model) bindingInsertion(node ast.Node, after *ast.Usage, bindings []MetadataValue) splice {
	content := m.Source.Bytes()
	lbrace, rbrace := m.bodyBraces(node.Span())
	if rbrace.Len == 0 {
		// `metadata Layout about a;` has no body to bind in: one takes the place of its ';'.
		tokens := m.tokenData().tokens
		for k := len(tokens) - 1; k >= 0; k-- {
			if tok := tokens[k]; tok.Kind == lexer.Semicolon && tok.Span.Offset >= node.Span().Offset && tok.Span.End() <= node.Span().End() {
				return splice{span: tok.Span, text: " " + writeBindings(bindings)}
			}
		}
	}
	at := lbrace.End()
	if after != nil {
		at = m.tokenSpan(after.Span()).End()
		if semi, ok := m.terminator(after); ok && semi.End() > at {
			at = semi.End()
		}
	}
	var sep string
	if strings.IndexByte(string(content[lbrace.Offset:rbrace.End()]), '\n') < 0 {
		sep = " "
	} else if after != nil {
		sep = "\n" + lineIndent(content, after.Span().Offset)
	} else {
		sep = "\n" + m.memberIndent(node.Span())
	}
	var text strings.Builder
	for _, b := range bindings {
		text.WriteString(sep + b.Feature + " = " + b.Value + ";")
	}
	return splice{span: source.Span{Offset: at}, text: text.String()}
}

// bodyBraces are the braces of the outermost body written within span: the last
// `}` and the `{` it closes.
func (m Model) bodyBraces(span source.Span) (lbrace, rbrace source.Span) {
	var opens []source.Span
	lx := lexer.New(m.Source)
	for tok := lx.Next(); tok.Kind != lexer.EOF && tok.Span.Offset < span.End(); tok = lx.Next() {
		if tok.Span.Offset < span.Offset {
			continue
		}
		switch tok.Kind {
		case lexer.LBrace:
			opens = append(opens, tok.Span)
		case lexer.RBrace:
			if len(opens) == 1 {
				lbrace, rbrace = opens[0], tok.Span
			}
			if len(opens) > 0 {
				opens = opens[:len(opens)-1]
			}
		}
	}
	return lbrace, rbrace
}

// clearAnnotation removes an annotation with its owned trivia. An inline
// annotation that was the whole body of sym's declaration takes the body with
// it, so the declaration reads `…;` as it did before it was placed.
func (m Model) clearAnnotation(site *semantics.LayoutSite, sym *symbols.Symbol) splice {
	removed := m.deleteSpan(deletion{node: site.Node, span: site.Node.Span()})
	if !site.About && sym.Decl != nil && sym.DocName == m.Source.Name() {
		if body, ok := m.emptiedBody(sym.Decl, removed); ok {
			return splice{span: body, text: ";"}
		}
	}
	return splice{span: removed}
}

// clearUnreferenced is clearAnnotation of site in in's document, refused where the annotation is
// declared with a name another declaration refers to, which removing it would leave dangling.
func (m Model) clearUnreferenced(i int, op Operation, sem *semantics.Model, in Model, site *semantics.LayoutSite, sym *symbols.Symbol) (splice, error) {
	if named, ok := sem.SymbolDeclaring(site.Scope, site.Node); ok {
		targets, elsewhere := in.cascadeTargets(named)
		for _, referrer := range targets[min(1, len(targets)):] {
			elsewhere = append(elsewhere, referrer.referrer())
		}
		if len(elsewhere) > 0 {
			sortReferrers(elsewhere)
			names := referring(m.Source.Name(), elsewhere)
			return splice{}, &Error{Failure: FailureReferencedElsewhere, OperationIndex: i, Referring: names, Referrers: elsewhere,
				Message: fmt.Sprintf("the %s of %s is declared as %s, which %s refers to; remove that reference first",
					layoutTypeName(op.Annotation), m.label(op), notationName(named), strings.Join(names, ", "))}
		}
	}
	return in.clearAnnotation(site, sym), nil
}

// emptiedBody is the span of decl's body, with the space before its `{`, when
// removing removed leaves nothing but whitespace in it.
func (m Model) emptiedBody(decl ast.Node, removed source.Span) (source.Span, bool) {
	body, hasBody := bodyInfo(decl)
	if !hasBody {
		return source.Span{}, false
	}
	lbrace, rbrace := m.bodyBraces(body)
	if rbrace.Len == 0 || !encloses(source.Span{Offset: lbrace.End(), Len: rbrace.Offset - lbrace.End()}, removed) {
		return source.Span{}, false
	}
	content := m.Source.Bytes()
	rest := string(content[lbrace.End():removed.Offset]) + string(content[removed.End():rbrace.Offset])
	if strings.TrimSpace(rest) != "" {
		return source.Span{}, false
	}
	start := lbrace.Offset
	for start > 0 && isSpace(content[start-1]) {
		start--
	}
	return source.Span{Offset: start, Len: rbrace.End() - start}, true
}

// layoutTypeName is the simple name of a DiagramLayout metadata definition.
func layoutTypeName(fqn string) string {
	return fqn[strings.LastIndex(fqn, "::")+2:]
}

// msgEditAlike refuses edits that differ over one annotation; its arguments are the
// annotation type, the view it is local to and the nodes it is about.
const msgEditAlike = "one %s%s is about %s; edit them alike"

// inView says where a view-local annotation applies, for a message.
func inView(viewName string) string {
	if viewName == "" {
		return ""
	}
	return " in " + viewName
}

// declared is op about the element as declared, which an inline annotation no view states is written about.
func (op Operation) declared() Operation {
	if op.Declared != "" {
		op.Target = op.Declared
	}
	return op
}
