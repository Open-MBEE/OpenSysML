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
	site := target.site
	if err := m.checkLane(i, op, renderer, target); err != nil {
		return nil, err
	}
	if bindings != nil {
		if err := m.checkSteered(i, op, renderer, target); err != nil {
			return nil, err
		}
	}
	if site == nil {
		if err := m.checkPlaceable(i, op, renderer, sem, target); err != nil {
			return nil, err
		}
		site = in.layoutSite(sem, target, op.Annotation, m.edgePerOwner(renderer, target))
	}
	if site == nil && !target.throughDefinition() {
		// What the view states about the member as declared is edited as the declared member's.
		if site = in.statedForAll(i, op, sem, target); site != nil {
			target.owner, target.owners = nil, nil
		}
	}
	var byPath []*semantics.LayoutSite
	var drawnBy []*ast.QualifiedName
	if target.site == nil && target.view == nil && op.ImportedFrom == "" && !op.Drawn && (op.Annotation == semantics.LayoutFQN || op.Annotation == semantics.StyleFQN) {
		// An edit naming no view has no view to split a statement for: the statement is edited whole.
		if site == nil && target.owner == nil && bindings == nil {
			// Cleared as declared, the element loses what is stated of its usages by path.
			byPath = in.statedByUsagePath(r, sem, target.sym, op.Annotation)
			if site = first(byPath); site != nil {
				if in, err = m.editable(i, op, symbols.DocNameOf(site.Scope)); err != nil {
					return nil, err
				}
			}
		}
		if site != nil && site.About {
			refs := symbols.MetadataAboutRefs(site.Node)
			lone, each, winner := m.readBy(renderer, sem, site, target)
			read := lone != nil || each != nil
			switch all := in.namesOf(r, site, target.sym); {
			case !read && winner != nil:
				return nil, &Error{Failure: FailureOverlappingEdits, OperationIndex: i,
					Message: fmt.Sprintf("no view draws %s by this %s: the one about %s draws it; edit that one, or %s in a view",
						m.label(op), layoutTypeName(op.Annotation), aboutText(winner), m.label(op))}
			case target.throughDefinition():
				// A definition's member is drawn as its own in the drawing of no view too: its name is split out
				// of a statement about others, and one naming it alone, however often, is rewritten in place.
				if _, shared := in.sharedAboutRefs(r, sem, site, target); !shared {
					target.site = site
				}
			case target.owner != nil && len(refs) > 1 && !read:
				return nil, &Error{Failure: FailureOverlappingEdits, OperationIndex: i,
					Message: fmt.Sprintf("one %s is about %s and %d more, and no view draws %s by it; edit %s in a view, or the statement by the declared name of what it is about",
						layoutTypeName(op.Annotation), m.label(op), len(refs)-1, m.label(op), m.label(op))}
			case target.owner != nil && len(all) > 1 && lone != nil && each != nil:
				return nil, &Error{Failure: FailureOverlappingEdits, OperationIndex: i,
					Message: fmt.Sprintf("the %s about %s is read by view %s, drawing one node of %s, and by view %s, drawing one for each usage; edit %s in a view",
						layoutTypeName(op.Annotation), aboutText(site), notationName(lone), target.sym.Name, notationName(each), m.label(op))}
			case target.owner != nil && len(refs) > 1 && lone != nil && len(all) < len(refs):
				// A view draws the element as one node by the statement: each name it gives it is edited.
				drawnBy = all
			case target.owner != nil && len(refs) > 1 && lone == nil && bindings == nil && slices.ContainsFunc(in.fallbackSites(sem, target, site), func(other *semantics.LayoutSite) bool {
				return other.Node == site.Node
			}):
				return nil, &Error{Failure: FailureOverlappingEdits, OperationIndex: i,
					Message: fmt.Sprintf("the %s about %s is about %s as declared too, and would still draw %s; clear it by the declared name, or %s in a view",
						layoutTypeName(op.Annotation), aboutText(site), target.sym.Name, m.label(op), m.label(op))}
			case target.owner != nil && len(refs) > 1 && lone == nil:
				// Only views drawing a node for each usage read it: the usage named is split out.
			case target.owner == nil && in.namesInheriting(r, sem, site, target.sym):
				// One naming the member as an inheriting definition's too draws that definition's node: the declared one's is split out.
			default:
				target.site = site
			}
		}
	}
	lone := in.loneNodeSite(i, op, renderer, sem, target)
	if lone != nil {
		// The one node a view draws of the element as no owner's is drawn by the first annotation
		// naming the element, whatever the path: that one is edited, for every name it gives it.
		site, target.owner, target.owners = lone, nil, nil
		if all := in.namesOf(r, site, target.sym); len(all) == len(symbols.MetadataAboutRefs(site.Node)) {
			target.site = site
		} else {
			drawnBy = all
		}
	} else if named, others := in.sharedAboutRefs(r, sem, site, target); others && site.View != nil &&
		len(in.namesOf(r, site, target.sym)) == len(symbols.MetadataAboutRefs(site.Node)) && renderer.NodesOf(site.View, target.sym) == 1 {
		// Every name of the statement is the one node's the view draws of the element: it is edited whole.
		target.site = site
	} else if others && len(named) == 0 {
		if all := in.namesOf(r, site, target.sym); target.owner == nil && site.View != nil {
			// What a view states of a usage it exposes by path is about the member as it draws it.
			drawnBy = all
		} else if len(all) < len(symbols.MetadataAboutRefs(site.Node)) {
			// A statement about another element too, none of its names the element's as edited, is not its own.
			site = nil
		}
	}
	if bindings == nil && op.Drawn && site != nil && target.owner != nil && !target.throughDefinition() && !takesDeclared(sem, target, op) {
		// A node cleared in a drawing is drawn by no annotation after: the one about its usage alone
		// goes with any about every usage's, which its other usages' nodes must then lose too.
		// A definition's own is emptied instead, its general's left to the other specializations.
		target.sole = len(op.Copies) == 0
		others := in.fallbackSites(sem, target, site)
		outside := func(other *semantics.LayoutSite) bool { return other.View == nil && site.View != nil }
		if op.ImportedFrom == "" && slices.ContainsFunc(others, outside) {
			// A view-body import writes the view alone, and what is stated outside it draws the node next.
			return nil, &Error{Failure: FailureOverlappingEdits, OperationIndex: i,
				Message: fmt.Sprintf("%s is drawn next by a %s stated outside %s; clear it with an inline import",
					m.label(op), layoutTypeName(op.Annotation), op.View)}
		}
		if !target.sole && !op.clearedBeside && len(others) > 0 {
			return nil, &Error{Failure: FailureOverlappingEdits, OperationIndex: i,
				Message: fmt.Sprintf("one %s%s is about %s; edit them alike", layoutTypeName(op.Annotation), inView(op.View), strings.Join(copyNames(op), " and "))}
		}
	}
	var beside []*semantics.LayoutSite
	besideFeatures := features
	// A Layout set unfolded writes no `collapsed`, so the `false` its statements write stands.
	placed := op.Annotation == semantics.LayoutFQN
	if bindings != nil && lone != nil {
		if beside = m.besideSites(renderer, sem, lone, target); len(beside) > 0 && op.Drawn {
			// A drawing states the node whole: what the annotation drawing it binds goes from the others too.
			besideFeatures = setFeatures(features, lone, nil, bindings)
			features = in.lessWrittenFalse(features, lone, beside, bindings, placed)
		} else if len(beside) > 0 {
			besideFeatures = setFeatures(features, lone, beside, bindings)
			features = in.lessWrittenFalse(besideFeatures, lone, nil, bindings, placed)
		}
	}
	var splices []splice
	shared, _ := in.sharedAboutRefs(r, sem, site, target)
	if drawnBy != nil && len(drawnBy) < len(symbols.MetadataAboutRefs(site.Node)) {
		shared = drawnBy
	}
	switch {
	case bindings == nil && (op.generalStated || takesGenerals(sem, target, op.Annotation) || takesDeclared(sem, target, op)):
		// The general's Route or Style, or the declared member's, is the other owners' too, so the owner's own states nothing.
		switch {
		case site == nil:
			splices = []splice{in.insertAnnotation(op.Annotation, nil, target)}
		case shared != nil:
			// The statement stays the general's it also names: the owner's name leaves it for an empty one of its own.
			splices = append(in.dropAboutRefs(site, shared), in.insertAnnotation(op.Annotation, nil, target))
		case statesAny(site):
			splices = in.updateAnnotation(site, nil, features)
		default:
			return nil, &Error{Failure: FailureNotAnnotated, OperationIndex: i,
				Message: fmt.Sprintf("the %s of %s%s states nothing to clear", layoutTypeName(op.Annotation), m.label(op), inView(op.View))}
		}
	case shared != nil:
		splices = in.dropAboutRefs(site, shared)
		if bindings != nil {
			splices = append(splices, in.splitAnnotation(site, shared, bindings, features))
		}
	case bindings == nil:
		if site == nil {
			return nil, &Error{Failure: FailureNotAnnotated, OperationIndex: i,
				Message: fmt.Sprintf("%s carries no %s%s to clear", m.label(op),
					layoutTypeName(op.Annotation), inView(op.View))}
		}
		removed, err := m.clearUnreferenced(i, op, sem, in, site, target.sym)
		if err != nil {
			return nil, err
		}
		splices = []splice{removed}
	case site == nil:
		splices = []splice{in.insertAnnotation(op.Annotation, bindings, target)}
	default:
		splices = in.updateAnnotation(site, bindings, features)
	}
	splices = m.addressed(splices, i, op, in)
	for _, other := range byPath {
		if other == site {
			continue
		}
		stated, err := m.editable(i, op, symbols.DocNameOf(other.Scope))
		if err != nil {
			return nil, err
		}
		removed, err := m.clearUnreferenced(i, op, sem, stated, other, target.sym)
		if err != nil {
			return nil, err
		}
		splices = append(splices, m.addressed([]splice{removed}, i, op, stated)...)
	}
	if bindings == nil && target.sole {
		cleared := []ast.Node{site.Node}
		for _, other := range in.fallbackSites(sem, target, site) {
			if slices.Contains(cleared, other.Node) {
				continue
			}
			cleared = append(cleared, other.Node)
			more, err := m.clearedFor(i, op, r, sem, other, target)
			if err != nil {
				return nil, err
			}
			splices = append(splices, more...)
		}
	}
	if bindings != nil && lone != nil {
		more, err := m.setBeside(i, op, r, lone, beside, target, bindings, besideFeatures)
		if err != nil {
			return nil, err
		}
		splices = append(splices, more...)
	}
	if bindings == nil && lone != nil {
		more, err := m.clearedNext(i, op, r, sem, lone, target)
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

// setBeside gives each of beside, the other annotations about the one node of target, what the
// edit states: the features it rewrites in them all, leaving the ones only some of them state.
func (m Model) setBeside(i int, op Operation, r *resolve.Resolver, site *semantics.LayoutSite, beside []*semantics.LayoutSite, target layoutTarget, bindings []MetadataValue, all []string) ([]splice, error) {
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
	var sem *semantics.Model
	// An annotation already stated is the one written, whichever of the nodes it is about is named.
	type annotation struct {
		typeFQN, view, target string
		site                  *semantics.LayoutSite
	}
	// beside is the annotation still about a node once the one written no longer names it.
	beside := map[int]*semantics.LayoutSite{}
	var renderer *view.Renderer
	written := func(i int, op Operation) annotation {
		if sem == nil {
			var r *resolve.Resolver
			r, sem = m.resolver()
			renderer = view.NewRenderer(sem, r, nil)
		}
		op = m.inStatingView(i, op, sem)
		if target, err := m.layoutTargets(i, op, sem); err == nil && target.site == nil {
			// A Layout a part inheriting the member states is not the member's own, stated beside it.
			target.apart = target.apart || target.owner == nil && op.Annotation == semantics.LayoutFQN && statedApart(ops, op)
			if in, err := m.layoutDocument(i, op, sem, target); err == nil {
				if site := in.layoutSite(sem, target, op.Annotation, m.edgePerOwner(renderer, target)); site != nil {
					if target.owner != nil {
						beside[i] = first(in.fallbackSites(sem, target, site))
					}
					return annotation{typeFQN: op.Annotation, view: op.View, site: site}
				}
				if site := in.statedForAll(i, op, sem, target); site != nil {
					return annotation{typeFQN: op.Annotation, view: op.View, site: site}
				}
			}
		}
		return annotation{typeFQN: op.Annotation, view: op.View, target: op.Target}
	}
	var keys []annotation
	edits, copies, besides := map[annotation][]int{}, map[annotation][]string{}, map[int]*semantics.LayoutSite{}
	unalike := map[annotation]bool{}
	for i, op := range ops {
		if len(op.Copies) == 0 || op.Target == "" || op.Annotation == "" {
			continue
		}
		delete(beside, i)
		key := written(i, op)
		besides[i] = beside[i]
		if edits[key] = append(edits[key], i); len(edits[key]) > 1 {
			ops[i].repeats = key.site != nil
			continue
		}
		keys = append(keys, key)
		for _, c := range op.Copies {
			copied := op.as(c)
			at := slices.IndexFunc(ops, func(other Operation) bool {
				return other.Annotation == op.Annotation && other.Target == copied.Target && other.View == copied.View &&
					other.ImportedFrom == copied.ImportedFrom && !sameAnnotationValue(other, op)
			})
			own := written(i, copied)
			switch follows := m.followsDefinition(i, op, copied, sem); {
			case follows && at >= 0 && (own.site == nil && own.view == key.view && ops[at].Layout == nil || own.site != nil && own.site == key.site):
				// A specialization's node follows the statement unless the request states a Layout of its own.
				// One another view draws follows no statement of this view.
				copies[key], unalike[key] = append(copies[key], c.FQN), true
			case !follows && own == key:
				copies[key] = append(copies[key], c.FQN)
			case at >= 0 && own.site != nil && (key.view == "" || key.view == own.view):
				// One stated in another view draws nothing of this one.
				ops[at].generalStated = op.Route != nil || op.Style != nil
			}
		}
		sort.Strings(copies[key])
	}
	for i, own := range besides {
		ops[i].clearedBeside = own != nil && slices.ContainsFunc(keys, func(k annotation) bool { return k.site == own })
	}
	for _, key := range keys {
		names, at := copies[key], edits[key]
		apart := slices.IndexFunc(at, func(i int) bool { return !sameAnnotationValue(ops[at[0]], ops[i]) })
		op, what := ops[at[max(apart, 0)]], layoutTypeName(key.typeFQN)
		// The annotation in a member's body is about every node of it; so is one naming no usage of them.
		inBody := key.view == "" && key.target == op.Declared && key.site == nil || key.site != nil && !key.site.About
		told := names[0] != names[len(names)-1]
		if unalike[key] {
			return &Error{Failure: FailureOverlappingEdits, OperationIndex: at[0],
				Message: fmt.Sprintf("one %s%s is about %s; edit them alike", what, inView(key.view), strings.Join(slices.Compact(names), " and "))}
		}
		if len(names) < 2 || apart < 0 && (!inBody && !told || len(at) >= len(names)) {
			continue
		}
		if names[0] == names[len(names)-1] {
			return &Error{Failure: FailureOverlappingEdits, OperationIndex: at[max(apart, 0)],
				Message: fmt.Sprintf("%d nodes drawn are each %s, and one %s%s is about them all; edit them alike", len(names), names[0], what, inView(key.view))}
		}
		both := strings.Join(slices.Compact(names), " and ")
		// Edits apart read the same in either order; one edit of some nodes is told where to state the rest.
		if inBody && apart < 0 {
			return &Error{Failure: FailureOverlappingEdits, OperationIndex: at[0],
				Message: fmt.Sprintf("%s are the one member %s, and only the %s in its body is about them both; state a %s about each in the body of a view",
					both, cmp.Or(op.Declared, op.Target), what, what)}
		}
		return &Error{Failure: FailureOverlappingEdits, OperationIndex: at[max(apart, 0)],
			Message: fmt.Sprintf("one %s%s is about %s; edit them alike", what, inView(key.view), both)}
	}
	for i, op := range ops {
		ops[i].apart = statedApart(ops, op)
	}
	return nil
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
	sym, viewSym := target.sym, target.view
	var found *semantics.LayoutSite
	most := -1
	for _, site := range sem.LayoutSitesOf(sym) {
		if site.TypeFQN != typeFQN || site.General != nil || symbols.DocNameOf(site.Scope) != m.Source.Name() {
			continue
		}
		via := sem.MemberLayoutOwner(site, sym)
		if target.owner != nil {
			// Of those naming the member through its owners, the one naming the most of them is its own.
			n := target.nearness(sem, site)
			if !target.through(sem, site) || n <= most {
				continue
			}
			if target.throughDefinition() && (via == nil || via.Decl != target.owner.Decl) {
				// A general's statement is its other specializations' too: the definition is given its own.
				continue
			}
			if viewSym == nil && site.View == nil || viewSym != nil && site.View != nil && site.View.Decl == viewSym.Decl {
				found, most = site, n
			}
			continue
		} else if declaring := sym.Owner(); viewSym == nil && site.View == nil && declaring != nil &&
			(via != nil && via.Decl != declaring.Decl && sem.Conforms(via, declaring) || !sem.AboutDeclared(site, sym)) {
			// One stated about the member through an owner inheriting it places that owner's alone.
			continue
		} else if target.apart && site.View != nil && via != nil && via.IsFeature() && declaring != nil && via.Decl != declaring.Decl && sem.HasMember(via, sym) {
			// So does one a view states through a part inheriting it, beside the member's own in one request.
			continue
		} else if memberAnnotation(typeFQN) && via != nil && sym.Owner() != nil && via.Decl != sym.Owner().Decl &&
			via.Kind.IsDefinition() && sem.Conforms(via, sym.Owner()) && (typeFQN != semantics.RouteFQN || edgePerOwner()) {
			// One naming sym as an inheriting definition's is that definition's node's, not this one's:
			// a Route only where the view draws sym's edge once per owner.
			continue
		}
		if viewSym == nil && (site.View == nil || typeFQN == semantics.NoteFQN && site.View.Decl == sym.Decl) {
			return site
		}
		if viewSym != nil && site.View != nil && site.View.Decl == viewSym.Decl {
			return site
		}
	}
	return found
}

// insertAnnotation is the insertion of a new annotation of type typeFQN: inline
// in the body of the element, or stated about it in the body of the view or, for
// a member reached through an owner inheriting it in no view, of that owner.
func (m Model) insertAnnotation(typeFQN string, bindings []MetadataValue, target layoutTarget) splice {
	owner := target.sym
	text := "@" + typeFQN
	switch {
	case target.view == nil && target.owner != nil:
		owner, text = target.owner, "metadata "+typeFQN+" about "+target.about
	case target.view != nil:
		owner = target.view
		about := target.about
		if about == "" {
			about = notationName(target.sym)
		}
		text = "metadata " + typeFQN + " about " + about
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
	ins := m.memberInsertionAfter(site.Node, "metadata "+typed+" about "+strings.Join(about, ", ")+" "+body)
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
