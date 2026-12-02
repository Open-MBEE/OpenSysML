package edit

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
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
	semantics.StyleFQN:   {"fill", "line", "text", "font", "fontSize", "bold", "italic"},
	semantics.NoteFQN:    {"text", "x", "y", "width", "height"},
	semantics.PictureFQN: {"location", "x", "y", "width", "height", "alt", "above"},
}

// layoutSplices turns a set-layout operation into the bytes it rewrites: the
// values of an annotation already there, a new annotation where the notation
// puts one, or the removal of the one being cleared, in the annotation's document.
func (m Model) layoutSplices(i int, op Operation) ([]splice, error) {
	features, known := layoutFeatures[op.Annotation]
	if !known {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: fmt.Sprintf("%q is no DiagramLayout annotation this edit writes; the annotations are %s",
				op.Annotation, strings.Join(semantics.LayoutFQNs, ", "))}
	}
	bindings, err := m.layoutBindings(i, op)
	if err != nil {
		return nil, err
	}
	r, sem := m.resolver()
	target, err := m.layoutTargets(i, op, sem)
	if err != nil {
		return nil, err
	}
	renderer := view.NewRenderer(sem, r, nil)
	if m.statedInRendering(i, op, sem, renderer, target) {
		op.View = op.Rendering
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
	if site == nil {
		if err := m.checkPlaceable(i, op, renderer, sem, target); err != nil {
			return nil, err
		}
		site = in.layoutSite(sem, target, op.Annotation, func() bool {
			if target.view == nil {
				return view.EdgePerOwner(target.sym)
			}
			drawn, err := renderer.DrawnIn(target.view)
			return err == nil && drawn.EdgePerOwner(target.sym)
		})
		if site != nil {
			if err := in.checkSoleTarget(i, op, sem, target, site); err != nil {
				return nil, err
			}
		}
	}
	var splices []splice
	switch {
	case bindings == nil && takesGenerals(sem, target, op.Annotation):
		// The general's Route or Style is the other owners' too, so the owner's own states nothing.
		switch {
		case site == nil:
			splices = []splice{in.insertAnnotation(op.Annotation, nil, target)}
		case statesAny(site):
			splices = in.updateAnnotation(site, nil, features)
		default:
			return nil, &Error{Failure: FailureNotAnnotated, OperationIndex: i,
				Message: fmt.Sprintf("the %s of %s%s states nothing to clear", layoutTypeName(op.Annotation), m.label(op), inView(op.View))}
		}
	case bindings == nil:
		if site == nil {
			return nil, &Error{Failure: FailureNotAnnotated, OperationIndex: i,
				Message: fmt.Sprintf("%s carries no %s%s to clear", m.label(op),
					layoutTypeName(op.Annotation), inView(op.View))}
		}
		splices = []splice{in.clearAnnotation(site, target.sym)}
	case site == nil:
		splices = []splice{in.insertAnnotation(op.Annotation, bindings, target)}
	default:
		splices = in.updateAnnotation(site, bindings, features)
	}
	return m.addressed(splices, i, op, in), nil
}

// takesGenerals reports whether target's owner follows, stating none of its own for the
// member, a Route or Style a general states: what an emptied one of its own stands in for.
func takesGenerals(sem *semantics.Model, target layoutTarget, typeFQN string) bool {
	if target.owner == nil {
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

// statesAny reports whether a Route states a waypoint or a Style a colour or font.
func statesAny(site *semantics.LayoutSite) bool {
	return site.Route != nil && len(site.Route.Points) > 0 || site.Style != nil && !site.Style.Empty()
}

// statedInRendering reports whether the view an inline operation was read from states in its
// own body the annotation it draws the target by: one written beside the element would change nothing there.
func (m Model) statedInRendering(i int, op Operation, sem *semantics.Model, renderer *view.Renderer, target layoutTarget) bool {
	if op.View != "" || op.Rendering == "" || strings.HasPrefix(op.Rendering, "#") || op.Target == "" || target.sym == nil {
		return false
	}
	viewSym, err := m.viewNamed(i, op.Rendering, "", "")
	if err != nil || viewSym == nil {
		return false
	}
	if target.owner == nil {
		// The statement an edit in the view would rewrite: none naming the target as another owner's.
		target.view = viewSym
		return m.layoutSite(sem, target, op.Annotation, func() bool {
			drawn, err := renderer.DrawnIn(viewSym)
			return err == nil && drawn.EdgePerOwner(target.sym)
		}) != nil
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

// checkSoleTarget refuses an edit of a member through one owner of a statement that names it
// as other owners' too: rewriting or removing it would move those, and no edit splits one.
func (m Model) checkSoleTarget(i int, op Operation, sem *semantics.Model, target layoutTarget, site *semantics.LayoutSite) error {
	names := aboutNames(site.Node)
	if !site.About || len(names) < 2 {
		return nil
	}
	owner := target.owner
	if owner == nil {
		owner = target.sym.Owner()
	}
	// Through the declaring owner a statement about unrelated elements is rewritten whole, as
	// ever, but for a case's role: each case draws its own, so another target is another node.
	shared, mine := target.owner != nil || view.EdgePerOwner(target.sym), 0
	for _, other := range sem.LayoutSitesOf(target.sym) {
		if other.Node != site.Node || other.TypeFQN != site.TypeFQN {
			continue
		}
		if via := sem.MemberLayoutOwner(other, target.sym); via != nil && owner != nil && via.Decl != owner.Decl {
			shared = true
		} else {
			mine++
		}
	}
	if !shared || mine >= len(names) {
		return nil
	}
	own := target.sym.Name
	if owner != nil {
		own = notationName(owner) + "::" + source.QualifiedNameOf([]string{target.sym.Name})
	}
	// The statement names the target as often as it resolves to it; the rest are other targets.
	others := slices.Clone(names)
	for _, same := range []func(string) bool{
		func(name string) bool { return name == target.about || name == own },
		func(name string) bool { return strings.HasSuffix(own, "::"+name) },
	} {
		for at := slices.IndexFunc(others, same); at >= 0 && mine > 0; at = slices.IndexFunc(others, same) {
			others, mine = slices.Delete(others, at, at+1), mine-1
		}
	}
	pos := m.Source.Lines().PosAt(site.Node.Span().Offset)
	return &Error{Failure: FailureSharedAnnotation, OperationIndex: i,
		Message: fmt.Sprintf("the %s at %d:%d of %s is about %s as well as %s; rewriting or removing it would change those too, so state one about %s alone",
			layoutTypeName(op.Annotation), pos.Line, pos.Col, docLabel(m.Source.Name()), strings.Join(others, ", "), m.label(op), m.label(op))}
}

// aboutNames are the names the `about` clause of an annotating declaration lists, as written.
func aboutNames(decl ast.Node) []string {
	var names []string
	for i := 0; ; i++ {
		switch clause := ast.AboutClauseNode(decl, i).(type) {
		case nil:
			return names
		case *ast.QualifiedName:
			names = append(names, clause.Text())
		case *ast.Relationship:
			names = append(names, ast.AsQualifiedName(clause.Target).Text())
		}
	}
}

// layoutTarget is what a layout operation annotates: the element, the view whose
// body states the annotation (nil inline), and, for a member reached through an
// owner inheriting it (`Machines::VehicleStates::start`), that owner and the
// name the `about` clause states: as the operation wrote it in a view's body,
// the member's own in the owner's body, where an annotation in no view goes.
type layoutTarget struct {
	sym, view, owner *symbols.Symbol
	about            string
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
		if target.owner != nil {
			// Stated in the body of the owner inheriting the member, by the member's own name.
			target.about = source.QualifiedNameOf([]string{target.sym.Name})
			return target, nil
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
		return layoutTarget{sym: sym}, nil
	}
	var refusal *Error
	if !errors.As(err, &refusal) || refusal.Failure != FailureUnknownTarget || op.Target == "" || !memberAnnotation(op.Annotation) {
		return layoutTarget{}, err
	}
	names, ok := source.QualifiedNameSegments(op.Target)
	if !ok || len(names) < 2 {
		return layoutTarget{}, err
	}
	owner, ownerErr := m.declaredOnceIn(i, source.QualifiedNameOf(names[:len(names)-1]), op.DeclarationDoc)
	if ownerErr != nil {
		return layoutTarget{}, err
	}
	member, ok := sem.LookupMember(owner, names[len(names)-1])
	if !ok {
		return layoutTarget{}, err
	}
	return layoutTarget{sym: member, owner: owner, about: op.Target, unknown: err}, nil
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
	if placed {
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

// steeredPerOwner reports whether target's view, or in no view some rendering, draws an edge for
// its member as its owner's, which alone a Route may name through an owner inheriting the member.
func (m Model) steeredPerOwner(renderer *view.Renderer, target layoutTarget) bool {
	if target.view == nil {
		return view.EdgePerOwner(target.sym)
	}
	drawn, err := renderer.DrawnIn(target.view)
	return err == nil && drawn.EdgePerOwner(target.sym) && drawn.MemberEdge(target.owner, target.sym)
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
	for _, site := range sem.LayoutSitesOf(sym) {
		if site.TypeFQN != typeFQN || site.General != nil || symbols.DocNameOf(site.Scope) != m.Source.Name() {
			continue
		}
		if via := sem.MemberLayoutOwner(site, sym); target.owner != nil {
			if via == nil || via.Decl != target.owner.Decl {
				continue
			}
		} else if memberAnnotation(typeFQN) && via != nil && sym.Owner() != nil && via.Decl != sym.Owner().Decl &&
			(typeFQN != semantics.RouteFQN || edgePerOwner()) {
			// One naming sym as an inheriting owner's is that owner's node's, not this one's:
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
	return nil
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
