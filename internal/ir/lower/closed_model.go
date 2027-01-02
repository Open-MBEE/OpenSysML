package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ModelBehavior is one behavior a closed model states: the element declaring it and the
// graph it lowered to, or the error it failed to lower with. Exactly one of the three is set.
type ModelBehavior struct {
	Element *symbols.Symbol
	Action  *ActionGraph
	Machine *StateGraph
	Invalid error
	// StateMachine says an Invalid behavior is a state machine rather than an action.
	StateMachine bool
}

// ShapeFeature is one effective feature of an element, as the closed model states it.
type ShapeFeature struct {
	Name string
	// Symbol is the feature, Owner the type declaring it and Type its resolved type; each may be nil.
	Symbol, Owner, Type   *symbols.Symbol
	Multiplicity          semantics.Range
	MultiplicityDefaulted bool
	// Value is the value the feature states or inherits, ValueDecl the feature it was
	// written on and ValueScope the scope its names resolve in; nil for a feature stating none.
	Value           ast.Node
	ValueDecl       *symbols.Symbol
	ValueScope      *symbols.Scope
	HoldsSet        bool
	Unique          bool
	YieldsToBinding bool
}

// Shapes answers the effective features of an element: own and inherited less the
// redefined, in the order an object of it lays them out; nil for an element holding none.
type Shapes interface {
	ShapeOf(element *symbols.Symbol) []ShapeFeature
}

// ElementRelations is how a type or a feature stands to the model's other elements, as
// the closed model states it.
type ElementRelations struct {
	// Owner is the element declaring it; Specializes its direct generals; Redefines the
	// features it redefines itself.
	Owner           *symbols.Symbol
	Specializes     []*symbols.Symbol
	References      *symbols.Symbol
	Redefines       []*symbols.Symbol
	CompleteMembers bool
	// Members is the names whose member is not the first one its generals in order and
	// then the feature it references have under the name.
	Members []NamedMember
}

// NamedMember is the member an element has under a name; nil where it has none.
type NamedMember struct {
	Name   string
	Member *symbols.Symbol
}

// ElementTraits is what a type or a feature is declared or classified as, as the closed
// model states it (bir.Traits).
type ElementTraits struct {
	// Connectors is the connector usages of no name an object of the element owns. Each
	// is one symbol however often it is answered.
	Connectors []*symbols.Symbol
	// LiteralValue is the value a literal declares and LiteralScope where it is read.
	LiteralValue                       ast.Node
	LiteralScope                       *symbols.Scope
	Direction                          program.Direction
	Abstract, Reference, End           bool
	Parameter, OwnedParameter, Result  bool
	Held, Frame, Self, ConnectorObject bool
	Enumeration, Variation             bool
	LiteralOf, VariantOf               *symbols.Symbol
	Literals, Variants, Types, Unions  []*symbols.Symbol
}

// ConnectorEnds is the ends an object of a connector usage attaches, as the closed model
// states them (bir.Connector): Scope is where they read the features they name.
type ConnectorEnds struct {
	Scope *symbols.Scope
	Ends  []semantics.ConnectorEndAttachment
}

// Content answers what a closed model states of an element beside its record.
type Content interface {
	Shapes
	// RelationsOf is the relations of a type or a feature; false for any other element.
	RelationsOf(element *symbols.Symbol) (ElementRelations, bool)
	// TraitsOf is what a type or a feature is declared or classified as.
	TraitsOf(element *symbols.Symbol) ElementTraits
	// EndsOf is the ends an object of a connector usage attaches; none for any other element.
	EndsOf(element *symbols.Symbol) ConnectorEnds
	// MetadataOf is the metadata annotating an element, of any kind, in the order
	// `.metadata` reads it.
	MetadataOf(element *symbols.Symbol) []semantics.ElementMetadata
}

// CloseModel is the behaviors in closed form over tables they share, with the shape and
// the relations of every element those tables name and of every element either names in
// turn. A content that answers shapes alone leaves the relations out. elements is the
// element each record of the model's element table was written for, in the table's order.
func CloseModel(resolver *resolve.Resolver, behaviors []ModelBehavior, shapes Shapes) (model *bir.Model, elements []*symbols.Symbol, err error) {
	c := newCloser("", resolver)
	return c.model(behaviors, shapes)
}

// CloseModelWithLibrary closes only the elements that external does not identify in snapshot.
func CloseModelWithLibrary(resolver *resolve.Resolver, behaviors []ModelBehavior, shapes Shapes, snapshot *bir.LibrarySnapshot, external func(*symbols.Symbol) string) (*bir.Model, []*symbols.Symbol, error) {
	c := newCloser("", resolver)
	local := make(map[*symbols.Symbol]bool, len(behaviors))
	for _, b := range behaviors {
		local[b.Element] = true
	}
	library := &bir.LibraryRefs{Snapshot: snapshot.Digest()}
	refs := map[string]bir.ElementRef{}
	c.library = func(sym *symbols.Symbol) bir.ElementRef {
		if local[sym] {
			return 0
		}
		id := external(sym)
		if id == "" {
			return 0
		}
		if ref := refs[id]; ref != 0 {
			return ref
		}
		library.Elements = append(library.Elements, id)
		ref := bir.LibraryElementRef(tableIndex(len(library.Elements)))
		refs[id] = ref
		return ref
	}
	model, elements, err := c.model(behaviors, shapes)
	if err != nil {
		return nil, nil, err
	}
	if len(library.Elements) != 0 {
		model.Library = library
		if err := model.BindLibrary(snapshot); err != nil {
			return nil, nil, err
		}
	}
	return model, elements, nil
}

// CloseElements closes the given declarations and all the records they name.
func CloseElements(resolver *resolve.Resolver, elements []*symbols.Symbol, content Content, owner func(*symbols.Symbol), depend func(*symbols.Symbol)) (*bir.Model, []*symbols.Symbol, error) {
	c := newCloser("", resolver)
	c.depend, c.recordOwner = depend, owner
	for _, sym := range elements {
		c.element(sym)
	}
	return c.model(nil, content)
}

func (c *closer) model(behaviors []ModelBehavior, shapes Shapes) (model *bir.Model, elements []*symbols.Symbol, err error) {
	model = &bir.Model{Version: bir.ModelVersion}
	for _, b := range behaviors {
		unit := bir.Unit{Element: c.element(b.Element), Kind: bir.KindAction}
		switch {
		case b.Element == nil:
			return nil, nil, &UnclosedError{What: "a behavior of no element"}
		case b.Invalid != nil:
			if b.StateMachine {
				unit.Kind = bir.KindStateMachine
			}
			unit.Invalid = b.Invalid.Error()
		case b.Action != nil && b.Machine == nil:
			if b.Action.draft != nil {
				return nil, nil, &UnclosedError{What: "an action graph still being lowered"}
			}
			unit.Root = c.flowRef(b.Action)
		case b.Machine != nil && b.Action == nil:
			if b.Machine.draft != nil {
				return nil, nil, &UnclosedError{What: "a state graph still being lowered"}
			}
			unit.Kind = bir.KindStateMachine
			unit.Machine = c.machine(b.Machine)
		default:
			return nil, nil, &UnclosedError{What: "a behavior that is not one graph"}
		}
		model.Units = append(model.Units, unit)
	}
	model.Shapes, model.Relations, model.Traits, model.Connectors, model.Metadata = c.content(shapes)
	art, err := c.finish()
	if err != nil {
		return nil, nil, err
	}
	model.Elements, model.Scopes, model.Expressions, model.Flows = art.Elements, art.Scopes, art.Expressions, art.Flows
	return model, c.symbols, nil
}

// content writes the shape, relations, traits and ends of each element in table order,
// then the flows and expressions those name, until none is left.
func (c *closer) content(source Shapes) (shapes []bir.Shape, relations []bir.Relations, traits []bir.Traits, connectors []bir.Connector, metadata []bir.Metadata) {
	related, _ := source.(Content)
	for done := 0; ; {
		c.drain()
		c.closeExprs()
		if source == nil || done == len(c.symbols) {
			if len(c.pending) == 0 && c.exprsClosed() {
				return shapes, relations, traits, connectors, metadata
			}
			continue
		}
		for ; done < len(c.symbols); done++ {
			if c.recordOwner != nil {
				c.recordOwner(c.symbols[done])
			}
			ref := bir.ElementRef(tableIndex(done + 1))
			if features := source.ShapeOf(c.symbols[done]); len(features) > 0 {
				shape := bir.Shape{Element: ref, Features: make([]bir.ShapeFeature, 0, len(features))}
				for _, f := range features {
					shape.Features = append(shape.Features, c.shapeFeature(f))
				}
				shapes = append(shapes, shape)
			}
			if related == nil {
				continue
			}
			if annotations := related.MetadataOf(c.symbols[done]); len(annotations) > 0 {
				metadata = append(metadata, c.metadata(ref, annotations))
			}
			if r, ok := related.RelationsOf(c.symbols[done]); ok {
				relations = append(relations, c.relations(ref, r))
				// An element with no trait has no record.
				if rec := c.traits(ref, related.TraitsOf(c.symbols[done])); !rec.Empty() {
					traits = append(traits, rec)
				}
				if ends := related.EndsOf(c.symbols[done]); len(ends.Ends) > 0 {
					connectors = append(connectors, c.connector(ref, ends))
				}
			}
		}
		if c.recordOwner != nil {
			c.recordOwner(nil)
		}
	}
}

func (c *closer) relations(ref bir.ElementRef, r ElementRelations) bir.Relations {
	rec := bir.Relations{Element: ref, Owner: c.element(r.Owner), References: c.element(r.References), CompleteMembers: r.CompleteMembers}
	for _, general := range r.Specializes {
		rec.Specializes = append(rec.Specializes, c.element(general))
	}
	for _, redefined := range r.Redefines {
		rec.Redefines = append(rec.Redefines, c.element(redefined))
	}
	for _, m := range r.Members {
		rec.Members = append(rec.Members, bir.Member{Name: m.Name, Element: c.element(m.Member)})
	}
	return rec
}

func (c *closer) metadata(ref bir.ElementRef, annotations []semantics.ElementMetadata) bir.Metadata {
	rec := bir.Metadata{Element: ref, Annotations: make([]bir.Annotation, 0, len(annotations))}
	for _, a := range annotations {
		rec.Annotations = append(rec.Annotations, bir.Annotation{
			Type: c.element(a.Type), About: a.About, Owned: a.Owned, Values: c.annotationValues(a.Bindings),
		})
	}
	return rec
}

func (c *closer) annotationValues(bindings []semantics.MetadataBinding) []bir.AnnotationValue {
	var out []bir.AnnotationValue
	for _, b := range bindings {
		value := bir.AnnotationValue{Feature: b.Feature, Nested: c.annotationValues(b.Nested)}
		if value.Value = c.tree(b.Value, b.Scope); value.Value != nil {
			value.Scope = c.scope(b.Scope)
		}
		out = append(out, value)
	}
	return out
}

func (c *closer) connector(ref bir.ElementRef, ends ConnectorEnds) bir.Connector {
	rec := bir.Connector{Element: ref, Scope: c.scope(ends.Scope), Ends: make([]bir.End, 0, len(ends.Ends))}
	for _, end := range ends.Ends {
		rec.Ends = append(rec.Ends, bir.End{
			Name:       end.Name,
			Named:      end.Named,
			Feature:    c.element(end.EndFeature),
			Declared:   c.element(end.Declared),
			Attachment: c.tree(end.Attachment, ends.Scope),
			Index:      c.tree(end.Index, ends.Scope),
			Selection:  c.tree(end.Selection, ends.Scope),
		})
	}
	return rec
}

func (c *closer) traits(ref bir.ElementRef, t ElementTraits) bir.Traits {
	rec := bir.Traits{
		Element:         ref,
		Direction:       direction(t.Direction),
		Abstract:        t.Abstract,
		Reference:       t.Reference,
		End:             t.End,
		Parameter:       t.Parameter,
		OwnedParameter:  t.OwnedParameter,
		Result:          t.Result,
		Held:            t.Held,
		Frame:           t.Frame,
		Self:            t.Self,
		ConnectorObject: t.ConnectorObject,
		Enumeration:     t.Enumeration,
		LiteralOf:       c.element(t.LiteralOf),
		Variation:       t.Variation,
		VariantOf:       c.element(t.VariantOf),
	}
	if rec.LiteralValue = c.tree(t.LiteralValue, t.LiteralScope); rec.LiteralValue != nil {
		rec.LiteralScope = c.scope(t.LiteralScope)
	}
	for _, connector := range t.Connectors {
		rec.Connectors = append(rec.Connectors, c.element(connector))
	}
	for _, literal := range t.Literals {
		rec.Literals = append(rec.Literals, c.element(literal))
	}
	for _, variant := range t.Variants {
		rec.Variants = append(rec.Variants, c.element(variant))
	}
	for _, typ := range t.Types {
		rec.Types = append(rec.Types, c.element(typ))
	}
	for _, union := range t.Unions {
		rec.Unions = append(rec.Unions, c.element(union))
	}
	return rec
}

func (c *closer) shapeFeature(f ShapeFeature) bir.ShapeFeature {
	rec := bir.ShapeFeature{
		Name:                  f.Name,
		Element:               c.element(f.Symbol),
		Owner:                 c.element(f.Owner),
		Type:                  c.element(f.Type),
		Multiplicity:          bir.Range{Lower: closedBound(f.Multiplicity.Lower), Upper: closedBound(f.Multiplicity.Upper)},
		MultiplicityDefaulted: f.MultiplicityDefaulted,
		HoldsSet:              f.HoldsSet,
		Unique:                f.Unique,
		YieldsToBinding:       f.YieldsToBinding,
	}
	if f.Value == nil {
		return rec
	}
	rec.Value = c.tree(f.Value, f.ValueScope)
	if rec.Value == nil {
		return rec
	}
	rec.ValueElement = c.element(f.ValueDecl)
	rec.ValueScope = c.scope(f.ValueScope)
	if f.ValueDecl != nil {
		_, rec.ValueIsDefault, rec.ValueIsInitial, _ = ast.ValuePartOf(f.ValueDecl.Decl)
	}
	return rec
}

func closedBound(b semantics.Bound) bir.Bound {
	return bir.Bound{Value: b.Value, Infinite: b.Infinite, Known: b.Known}
}
