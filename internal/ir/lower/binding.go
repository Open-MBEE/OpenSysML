package lower

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Binding is a lowered binding connector with its two endpoint expressions and
// the scope in which those expressions were declared.
type Binding struct {
	Ends  [2]BindingEnd
	Scope *symbols.Scope
	decl  *ast.Usage
	// Sym is the connector's symbol, the member of Scope it declares; nil where Scope declares none.
	Sym *symbols.Symbol
	// Origin is where the connector was written, Kind "binding"; it has no Path.
	Origin program.Origin
	// Name is the name a `bind` was written with, "" for one without and for another connector.
	Name string
	// multiplicity is the connector's own as written (`binding [1] bind …`), nil when none.
	multiplicity *ast.Multiplicity
	// Links is that multiplicity, how many links the binding has, its bounds read in Scope; nil when none is written.
	Links *semantics.Range
}

// BindingEnd is one binding endpoint. Path is the runtime lvalue path, empty for
// an end that is read as an expression — an indexed end `xs#(2)` selects one
// element of a feature and is no feature to write through; Expr retains the
// lossless expression for diagnostics and calc evaluation; multiplicity is the
// end multiplicity as written (`bind [0..1] a = b`), nil when none.
type BindingEnd struct {
	Path string
	expr ast.Node
	// ExprID is Expr in the table the binding was interned in, 0 before it is.
	ExprID program.ExprID
	// Index selects one element of the feature Path reaches (`xs#(2)`), nil for the whole feature.
	index ast.Node
	// IndexID is Index in the table the binding was interned in.
	IndexID      program.ExprID
	multiplicity *ast.Multiplicity
	// Links is that multiplicity, how many links each value of the other end takes part
	// in, its bounds read in the binding's scope; nil when none is written.
	Links *semantics.Range
	// Via leads from the binding's holder to the connector object an expression or a path end is
	// read on, empty for the holder itself; Default marks the expression of a `default =` value.
	Via     []Hop
	Default bool
}

// Hop is one step from a holder to a connector object it holds: by feature name, or by the
// declaration of an anonymous connector member.
type Hop struct {
	Feature   string
	Anonymous *ast.Usage
}

// Reaches reports a hop that leads somewhere: a named feature or an anonymous declaration.
func (h Hop) Reaches() bool {
	return h.Feature != "" || h.Anonymous != nil
}

// HolderPath is the feature path the end reaches from the binding's holder: empty for an
// expression, or a path read on a connector object Via leads to.
func (e BindingEnd) HolderPath() string {
	if len(e.Via) != 0 {
		return ""
	}
	return e.Path
}

// Stated reports whether the end states an expression: what it is evaluated from, or the
// selection it is written as.
func (e BindingEnd) Stated() bool { return e.expr != nil }

// Selects reports whether the end selects one element of the feature its path reaches.
func (e BindingEnd) Selects() bool { return e.index != nil }

// Intern interns the expressions the binding's ends state in exprs, in the scope the
// binding is evaluated in; one lowered apart from a flow has no ids until it is called.
func (b *Binding) Intern(exprs *ExprTable) {
	for i := range b.Ends {
		b.Ends[i].ExprID = exprs.Intern(b.Ends[i].expr, b.Scope)
		b.Ends[i].IndexID = exprs.Intern(b.Ends[i].index, b.Scope)
	}
}

// ToBindings lowers binding connectors directly declared by a type or usage.
// Namespace-owned bindings are intentionally left to callers to exclude.
func ToBindings(decl ast.Node, scope *symbols.Scope, model *semantics.Model) []Binding {
	var out []Binding
	for _, member := range declMembers(decl) {
		u, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || u.Kind != ast.UsageBinding {
			continue
		}
		binding, ok := lowerBinding(u, scope, model)
		if ok {
			out = append(out, binding)
		}
	}
	return out
}

// NamespaceBindings lowers the binding connectors a namespace scope owns
// directly. ToBindings reads a declaration's members, which a package or
// namespace body is not, so bindings owned there are collected from the
// scope's own symbols.
func NamespaceBindings(scope *symbols.Scope, model *semantics.Model) []Binding {
	if scope == nil {
		return nil
	}
	var out []Binding
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		u, ok := sym.Decl.(*ast.Usage)
		if !ok || u.Kind != ast.UsageBinding {
			return true
		}
		if binding, ok := lowerBinding(u, scope, model); ok {
			out = append(out, binding)
		}
		return true
	})
	return out
}

func lowerBinding(u *ast.Usage, scope *symbols.Scope, model *semantics.Model) (Binding, bool) {
	binding, ok := writtenBinding(u, scope)
	if ok {
		binding.measure(model)
	}
	return binding, ok
}

// writtenBinding is the binding as written, its multiplicities not yet read.
func writtenBinding(u *ast.Usage, scope *symbols.Scope) (Binding, bool) {
	if u == nil {
		return Binding{}, false
	}

	if len(u.ConnectorEnds) != 2 {
		return Binding{}, false
	}
	var ends [2]BindingEnd
	for i, end := range u.ConnectorEnds {
		if end == nil {
			return Binding{}, false
		}
		target := end.AttachedTarget()
		if target == nil {
			return Binding{}, false
		}
		if _, failed := target.(*ast.ErrorNode); failed {
			return Binding{}, false
		}
		ends[i] = BindingEnd{Path: FeaturePath(target), expr: target, multiplicity: end.Multiplicity}
		if index := end.AttachedIndex(); index != nil {
			ends[i].expr, ends[i].index = end.AttachedSelection(), index
		}
	}
	return Binding{Ends: ends, Scope: scope, decl: u, Sym: scope.MemberDeclaring(u), Origin: bindingOrigin(u, scope), Name: bindName(u), multiplicity: u.Multiplicity}, true
}

// measure reads the multiplicities the binding writes as model evaluates their bounds
// in its scope, constants alone where model is nil.
func (b *Binding) measure(model *semantics.Model) {
	links := func(written *ast.Multiplicity) *semantics.Range {
		if written == nil {
			return nil
		}
		if model == nil {
			model = semantics.NewModel(nil)
		}
		r, _ := model.RangeIn(b.Scope, written)
		return &r
	}
	b.Links = links(b.multiplicity)
	for i := range b.Ends {
		b.Ends[i].Links = links(b.Ends[i].multiplicity)
	}
}

// LinksNothing reports a binding with an end or connector multiplicity of [0],
// which links no value and so constrains neither feature (KerML 1.0 §7.4.9.2).
func (b Binding) LinksNothing() bool {
	none := func(r *semantics.Range) bool {
		return r != nil && r.Upper.Known && !r.Upper.Infinite && r.Upper.Value == 0
	}
	return none(b.Links) || none(b.Ends[0].Links) || none(b.Ends[1].Links)
}

// declaredName is the name a binding's declaration goes by: the one written, else the name of
// the feature it redefines; "" for neither and for no declaration.
func declaredName(u *ast.Usage) string {
	name, _ := ast.EffectiveName(u)
	return name
}

// bindName is the name a `bind` was written with, "" for another connector.
func bindName(u *ast.Usage) string {
	if u.Kind != ast.UsageBinding {
		return ""
	}
	return u.Ident.Name
}

func bindingOrigin(u *ast.Usage, scope *symbols.Scope) program.Origin {
	name, _ := ast.EffectiveName(u)
	return program.Origin{Doc: symbols.DocNameOf(scope), Span: u.Span(), Kind: "binding", Name: name}
}

// EndValueBindings lowers each `=` or `default =` in a connector end's body as a binding of the end's
// feature to the value expression (SysML v2 §7.13.4, an implicit binding; a default yields to own values).
func EndValueBindings(decl ast.Node, scope *symbols.Scope) []Binding {
	var out []Binding
	for _, member := range declMembers(decl) {
		end, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || !end.IsEnd {
			continue
		}
		endName := symbols.LastSegment(usageName(scope, end))
		if endName == "" {
			continue
		}
		endScope := scope
		if sym := scope.MemberDeclaring(end); sym != nil && sym.Scope != nil {
			endScope = sym.Scope
		}
		for _, node := range end.Members {
			u, ok := unwrapMembership(node).(*ast.Usage)
			if !ok || u.Value == nil || u.ValueIsInitial {
				continue
			}
			name := symbols.LastSegment(usageName(endScope, u))
			if name == "" {
				continue
			}
			out = append(out, Binding{
				Ends: [2]BindingEnd{
					{Path: endName + "." + name, expr: u.Value},
					{expr: u.Value, Default: u.ValueIsDefault},
				},
				Scope: endScope, decl: u, Sym: endScope.MemberDeclaring(u), Origin: bindingOrigin(u, endScope),
			})
		}
	}
	return out
}

func declMembers(decl ast.Node) []ast.Node {
	switch n := decl.(type) {
	case *ast.Usage:
		return n.Members
	case *ast.Definition:
		return n.Members
	}
	return nil
}

// usageName is the name u is known by in scope: declared, recorded by its symbol, or the redefined feature's.
func usageName(scope *symbols.Scope, u *ast.Usage) string {
	if u.Ident.Name != "" {
		return u.Ident.Name
	}
	if sym := scope.MemberDeclaring(u); sym != nil && sym.Named() {
		return sym.Name
	}
	for _, rel := range u.Relationships {
		if rel != nil && rel.Kind == ast.RelRedefines {
			return FeaturePath(rel.Target)
		}
	}
	return ""
}

// ThroughEnds re-roots a path at what roots maps its head to and leads an expression end, a path through a
// feature owned names, or one already on a connector object, to the connector at self; false if it cannot.
func (b Binding) ThroughEnds(roots map[string]string, owned map[string]bool, self Hop) (Binding, bool) {
	out := b
	for i, end := range b.Ends {
		head, rest, _ := strings.Cut(end.Path, ".")
		if end.Path == "" && end.expr == nil {
			return Binding{}, false
		}
		if end.Path == "" || len(end.Via) != 0 || owned[head] {
			if !self.Reaches() {
				return Binding{}, false
			}
			out.Ends[i].Via = append([]Hop{self}, end.Via...)
			continue
		}
		target, ok := roots[head]
		if !ok || target == "" {
			return Binding{}, false
		}
		out.Ends[i].Path = joinPath(target, rest)
	}
	return out, true
}

func joinPath(base, rest string) string {
	if rest == "" {
		return base
	}
	return base + "." + rest
}
