package diagram

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// LayoutPass validates the DiagramLayout annotations of a document, and its
// ConnectionContext annotations that follow nothing: a
// Layout, Route, Style or Note the rendering it applies to cannot draw, a
// binding that does not read as geometry, a Canvas stated outside the body of
// the view it annotates, a Picture annotating anything but a view, and two
// `about` annotations of one kind for one element in one view, of which the
// first applies; a Note or Picture is never a duplicate, since every one is drawn.
type LayoutPass struct{}

// Diagnostic codes of the pass.
const (
	layoutUnplacedCode    = "diagram-layout-unplaced"
	layoutValueCode       = "diagram-layout-value"
	layoutCanvasCode      = "diagram-layout-canvas"
	layoutDuplicateCode   = "diagram-layout-duplicate"
	viewDepthCode         = "view-depth-value"
	connectionContextCode = "view-connection-context"
)

func (LayoutPass) Level() kit.PassLevel { return kit.LevelConstraint }

func (LayoutPass) Run(ctx *kit.Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	c := &layoutChecker{
		model:    ctx.Model(),
		renderer: view.NewRenderer(ctx.Model(), ctx.Resolver(), nil),
		docRoot:  rootScope,
		fqn:      func(sym *symbols.Symbol) string { return ctx.Index.GetFQN(sym) },
		drawn:    map[ast.Node]*view.Drawn{},
		trees:    ctx.RequireTrees,
	}
	// An `about` annotation stated in this document may annotate an element of
	// another, so the annotated elements of the whole workspace are visited too.
	seen := map[*symbols.Symbol]bool{}
	kit.WalkSymbols(ctx, rootScope, func(sym *symbols.Symbol) {
		seen[sym] = true
		c.check(sym)
		c.checkDepth(sym)
		c.checkConnectionContext(sym)
	})
	for _, sym := range c.model.AboutAnnotatedSymbols() {
		if !seen[sym] {
			seen[sym] = true
			c.check(sym)
			c.checkConnectionContext(sym)
		}
	}
	return c.diags
}

type layoutChecker struct {
	model    *semantics.Model
	renderer *view.Renderer
	docRoot  *symbols.Scope
	fqn      func(*symbols.Symbol) string
	diags    []diag.Diagnostic
	// drawn is what each view's rendering draws, by the view's declaration.
	drawn map[ast.Node]*view.Drawn
	// trees notes that the renderer was asked what it draws, which reads the elements' trees.
	trees func()
}

// inDoc reports whether a scope lies in the document under validation, so each
// document reports the annotations it states and no other.
func (c *layoutChecker) inDoc(scope *symbols.Scope) bool {
	for sc := scope; sc != nil; sc = sc.Parent() {
		if sc == c.docRoot {
			return true
		}
	}
	return false
}

// checkDepth reports a view's depth attribute bound to anything but a
// non-negative integer literal, the way a Layout binding that reads as no
// geometry is reported.
func (c *layoutChecker) checkDepth(sym *symbols.Symbol) {
	for _, problem := range c.model.ViewDepthProblems(sym) {
		c.errorf(problem.Node.Span(), viewDepthCode, "%s: %s", c.describe(sym), problem.Message)
	}
}

// checkConnectionContext reports each ConnectionContext annotation of sym
// that follows nothing: one that annotates no view or is stated outside the
// view's body, and one in a view that is no interconnection view. A limit
// that names no element is an unresolved reference already.
func (c *layoutChecker) checkConnectionContext(sym *symbols.Symbol) {
	for _, stated := range c.model.ConnectionContextsOf(sym) {
		if !c.inDoc(stated.Scope) {
			continue
		}
		switch {
		case !semantics.IsView(sym):
			c.warnf(stated.Node.Span(), connectionContextCode,
				"ConnectionContext annotates %s, which is no view; it belongs in the body of the interconnection view it extends", c.describe(sym))
			continue
		case !stated.StatedInBodyOf(sym):
			c.warnf(stated.Node.Span(), connectionContextCode,
				"ConnectionContext about %s is stated outside its body and follows nothing; it belongs in the body of the view it extends", c.describe(sym))
			continue
		}
		if kind, _, err := c.renderer.KindOf(sym); err == nil && kind != view.KindInterconnection {
			c.warnf(stated.Node.Span(), connectionContextCode,
				"ConnectionContext is stated in %s, which is rendered as %s; only an interconnection view follows connections", c.describe(sym), kind)
		}
	}
}

// check validates every DiagramLayout annotation of sym stated in the document.
func (c *layoutChecker) check(sym *symbols.Symbol) {
	sites := c.model.LayoutSitesOf(sym)
	if len(sites) == 0 {
		return
	}
	firstInView := map[viewKey]*semantics.LayoutSite{}
	for _, site := range sites {
		c.checkDuplicate(firstInView, site, sym)
		if !c.inDoc(site.Scope) {
			continue
		}
		for _, problem := range site.Problems {
			c.errorf(problem.Node.Span(), layoutValueCode, "%s: %s", c.describe(sym), problem.Message)
		}
		c.checkKind(site, sym)
	}
}

// checkDuplicate warns when site restates, in one view's body, an annotation of
// its kind already stated there about sym; firstInView keeps the first stated.
func (c *layoutChecker) checkDuplicate(firstInView map[viewKey]*semantics.LayoutSite, site *semantics.LayoutSite, sym *symbols.Symbol) {
	if site.View == nil || site.TypeFQN == semantics.NoteFQN || site.TypeFQN == semantics.PictureFQN {
		return
	}
	key := viewKey{view: site.View.Decl, typeFQN: site.TypeFQN}
	if owner := c.memberOwner(site, sym); owner != nil {
		key.owner = owner.Decl
	}
	if site.General != nil {
		key.general = site.General.Decl
	}
	if _, dup := firstInView[key]; !dup {
		firstInView[key] = site
	} else if c.inDoc(site.Scope) {
		c.warnf(site.Node.Span(), layoutDuplicateCode,
			"%s about %s is already stated in %s; the first stated applies",
			layoutTypeName(site.TypeFQN), c.describe(sym), c.describe(site.View))
	}
}

// checkKind checks what an annotation of the site's kind may be about: a Canvas
// or Picture a view, a Layout, Route, Style or Note an element a rendering draws.
func (c *layoutChecker) checkKind(site *semantics.LayoutSite, sym *symbols.Symbol) {
	switch site.TypeFQN {
	case semantics.CanvasFQN:
		if !semantics.IsView(sym) {
			c.errorf(site.Node.Span(), layoutCanvasCode,
				"Canvas annotates %s, which is no view; a Canvas belongs in the body of the view it sizes", c.describe(sym))
		} else if !site.StatedInBodyOf(sym) {
			c.errorf(site.Node.Span(), layoutCanvasCode,
				"Canvas about %s is stated outside its body and sizes nothing; a Canvas belongs in the body of the view it sizes", c.describe(sym))
		}
	case semantics.PictureFQN:
		if !semantics.IsView(sym) {
			c.errorf(site.Node.Span(), layoutCanvasCode,
				"Picture annotates %s, which is no view; a Picture is drawn on the surface of the view it annotates", c.describe(sym))
		}
	case semantics.LayoutFQN, semantics.RouteFQN, semantics.StyleFQN:
		c.checkPlaced(site, sym)
	case semantics.NoteFQN:
		if !semantics.IsView(sym) {
			c.checkPlaced(site, sym)
		}
	}
}

// viewKey identifies the annotations of one kind stated in one view's body about
// one element, an inherited member as one owner's; declarations stand for the
// view and the owner across re-indexed symbols.
type viewKey struct {
	view    ast.Node
	typeFQN string
	owner   ast.Node
	general ast.Node
}

// memberOwner is the namespace a Layout positions sym as a member of, or a Route steers or a
// Style colours it as one where the view draws it per owner; nil for another kind or no owner.
func (c *layoutChecker) memberOwner(site *semantics.LayoutSite, sym *symbols.Symbol) *symbols.Symbol {
	switch site.TypeFQN {
	case semantics.LayoutFQN:
	case semantics.StyleFQN:
		if drawn, ok := c.drawnIn(site.View); !ok || !drawn.NodePerOwner(sym) && !drawn.EdgePerOwner(sym) {
			return nil
		}
	case semantics.RouteFQN:
		if drawn, ok := c.drawnIn(site.View); !ok || !drawn.EdgePerOwner(sym) {
			return nil
		}
	default:
		return nil
	}
	return c.model.MemberLayoutOwner(site, sym)
}

// checkPlaced warns when the rendering a Layout, Route, Style or Note applies
// to draws no node, or no edge, for the element: the rendering of the view an
// `about` annotation is stated in, any kind for an annotation applying in every
// view. A Layout wants a node, a Route an edge, a Style or a Note either.
func (c *layoutChecker) checkPlaced(site *semantics.LayoutSite, sym *symbols.Symbol) {
	if site.General != nil {
		c.checkSpecializationPlaced(site, sym)
		return
	}
	wantNode := site.TypeFQN != semantics.RouteFQN
	wantEdge := site.TypeFQN != semantics.LayoutFQN
	verb := map[string]string{
		semantics.LayoutFQN: "Layout positions", semantics.RouteFQN: "Route steers",
		semantics.StyleFQN: "Style colours", semantics.NoteFQN: "Note annotates",
	}[site.TypeFQN]
	role := "a node"
	switch {
	case wantNode && wantEdge:
		role = "a node or an edge"
	case wantEdge:
		role = "an edge"
	}
	if site.View == nil {
		c.trees()
		node, edge := c.renderer.DrawsAnywhere(sym)
		if !(wantNode && node) && !(wantEdge && edge) {
			c.warnf(site.Node.Span(), layoutUnplacedCode,
				"%s %s, which no rendering draws as %s", verb, c.describe(sym), role)
		}
		return
	}
	kind, _, err := c.renderer.KindOf(site.View)
	if err != nil {
		return
	}
	drawn, ok := c.drawnIn(site.View)
	if !ok {
		return
	}
	node, edge := drawn.Node(sym), drawn.Edge(sym)
	if owner := c.memberOwner(site, sym); owner != nil {
		node, edge = drawn.MemberNode(owner, sym), drawn.MemberEdge(owner, sym)
	}
	if !(wantNode && node) && !(wantEdge && edge) {
		c.warnf(site.Node.Span(), layoutUnplacedCode,
			"%s %s, which the %s rendering of %s does not draw as %s",
			verb, c.describe(sym), kind, c.describe(site.View), role)
	}
}

// checkSpecializationPlaced warns when the rendering a Route naming a general
// applies to draws no edge from the element to that general.
func (c *layoutChecker) checkSpecializationPlaced(site *semantics.LayoutSite, sym *symbols.Symbol) {
	if site.View == nil {
		c.trees()
		if !c.renderer.DrawsSpecializationAnywhere(sym, site.General) {
			c.warnf(site.Node.Span(), layoutUnplacedCode,
				"Route steers the edge from %s to %s, which no rendering draws", c.describe(sym), c.describe(site.General))
		}
		return
	}
	kind, _, err := c.renderer.KindOf(site.View)
	if err != nil {
		return
	}
	drawn, ok := c.drawnIn(site.View)
	if !ok {
		return
	}
	if !drawn.Specialization(sym, site.General) {
		c.warnf(site.Node.Span(), layoutUnplacedCode,
			"Route steers the edge from %s to %s, which the %s rendering of %s does not draw",
			c.describe(sym), c.describe(site.General), kind, c.describe(site.View))
	}
}

// drawnIn is what the rendering of v draws, rendered once per view; false when
// the view does not render, which other passes report.
func (c *layoutChecker) drawnIn(v *symbols.Symbol) (*view.Drawn, bool) {
	if drawn, ok := c.drawn[v.Decl]; ok {
		return drawn, drawn != nil
	}
	c.trees()
	drawn, err := c.renderer.DrawnIn(v)
	if err != nil {
		drawn = nil
	}
	c.drawn[v.Decl] = drawn
	return drawn, drawn != nil
}

// layoutTypeName is the simple name of a DiagramLayout metadata definition.
func layoutTypeName(fqn string) string {
	return fqn[strings.LastIndex(fqn, "::")+2:]
}

// describe names an element as the notation declares it: "part def Kit::Cog",
// or "an unnamed transition of state def Kit::Motor".
func (c *layoutChecker) describe(sym *symbols.Symbol) string {
	if !sym.Named() {
		if sym.OwnerScope != nil && sym.OwnerScope.Owner() != nil {
			return "an unnamed " + sym.Notation() + " of " + c.describe(sym.OwnerScope.Owner())
		}
		return "an unnamed " + sym.Notation()
	}
	name := c.fqn(sym)
	if name == "" {
		name = sym.Name
	}
	return sym.Notation() + " " + name
}

func (c *layoutChecker) errorf(span source.Span, code, format string, args ...any) {
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.SeverityError, Span: span, Message: fmt.Sprintf(format, args...), Code: code, Source: "constraint",
	})
}

func (c *layoutChecker) warnf(span source.Span, code, format string, args ...any) {
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.SeverityWarning, Span: span, Message: fmt.Sprintf(format, args...), Code: code, Source: "constraint",
	})
}
