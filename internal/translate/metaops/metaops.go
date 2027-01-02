// Package metaops evaluates the operations the KerML and SysML metamodels declare
// (KerML 8.3, SysML 8.3) by their specified bodies, over a model read through its
// specification-named properties.
package metaops

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// Kind identifies what a Value holds.
type Kind uint8

// The kinds of Value; an enumeration literal is held in String.
const (
	ElementKind Kind = iota + 1
	StringKind
	BooleanKind
	IntegerKind
	RealKind
	EnumKind
)

// Element names a model element: ID is its identity, Metaclass its metaclass.
type Element struct {
	ID, Metaclass, QualifiedName string
}

// Value is one argument or result value.
type Value struct {
	Kind    Kind
	Element Element
	String  string
	Boolean bool
	Integer int64
	Real    float64
}

// Model reads the model the operations are evaluated over.
type Model interface {
	// Property reads a property of an element by its specification name; the error says why it has no answer.
	Property(element Element, name string) ([]Value, error)
	// ResolveGlobal resolves a qualified name in the global namespace to its Membership (KerML 8.2.3.5).
	ResolveGlobal(qualifiedName string) (membership Element, found bool, err error)
}

// ConditionModel is the optional part of a Model that checks filter conditions itself
// (Package::includeAsMember, ViewUsage::includeAsExposed), applying the library's functions.
type ConditionModel interface {
	MeetsConditions(element Element, conditions []Element) (bool, error)
}

// ErrUnsupported marks an invocation OpenSysML has no faithful answer for.
var ErrUnsupported = errors.New("operation is not supported")

// ErrInvalidArgument marks an invocation whose arguments do not fit the operation's parameters.
var ErrInvalidArgument = errors.New("invalid argument")

// ErrUndeclared marks an operation the element's metaclass does not declare.
var ErrUndeclared = errors.New("operation is not declared")

// maxReads bounds the property reads of one invocation, maxDepth its recursion and maxCalls the
// operations it evaluates in all: a body that revisits a shared supertype once per path to it reads
// nothing new, so only the count of calls bounds it.
const (
	maxReads = 200_000
	maxDepth = 256
	maxCalls = 1_000_000
)

// Arguments are an invocation's argument values by parameter name.
type Arguments map[string][]Value

// Invoke evaluates the operation a metaclass of self declares under name, and returns it as declared.
func Invoke(model Model, self Element, name string, arguments Arguments) ([]Value, ontology.Operation, error) {
	operation, declared := ontology.OperationOf(self.Metaclass, name)
	if !declared {
		return nil, ontology.Operation{}, fmt.Errorf("%w: %s declares no operation %s", ErrUndeclared, self.Metaclass, name)
	}
	if err := checkArguments(operation, arguments); err != nil {
		return nil, operation, err
	}
	c := &call{model: model, properties: map[propertyKey][]Value{}, answers: map[string]answer{}}
	values := c.invoke(self, name, arguments)
	if c.err != nil {
		return nil, operation, fmt.Errorf("%s: %w", operation.QualifiedName(), c.err)
	}
	return values, operation, nil
}

// Supported reports whether the operation has an evaluation for some metaclass.
func Supported(operation ontology.Operation) bool {
	return len(implementations[operation.Name]) > 0
}

func checkArguments(operation ontology.Operation, arguments Arguments) error {
	for name := range arguments {
		if !slices.ContainsFunc(operation.Parameters, func(p ontology.Parameter) bool { return p.Name == name }) {
			return fmt.Errorf("%w: %s has no parameter %s", ErrInvalidArgument, operation.QualifiedName(), name)
		}
	}
	for _, parameter := range operation.Parameters {
		values := arguments[parameter.Name]
		if len(values) > 1 && !parameter.Many {
			return fmt.Errorf("%w: %s takes one value, got %d", ErrInvalidArgument, parameter.Name, len(values))
		}
		required := parameter.Type == "Boolean" || parameter.Type == "Integer"
		if len(values) == 0 && required && !parameter.Many {
			return fmt.Errorf("%w: %s (%s) is required", ErrInvalidArgument, parameter.Name, parameter.Type)
		}
		for _, value := range values {
			if err := checkArgument(parameter, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkArgument(parameter ontology.Parameter, value Value) error {
	mismatch := func(got string) error {
		return fmt.Errorf("%w: %s takes %s, got %s", ErrInvalidArgument, parameter.Name, parameter.Type, got)
	}
	switch parameter.Type {
	case "Boolean":
		if value.Kind != BooleanKind {
			return mismatch("another kind of value")
		}
	case "String":
		if value.Kind != StringKind {
			return mismatch("another kind of value")
		}
	case "Integer":
		if value.Kind != IntegerKind {
			return mismatch("another kind of value")
		}
	case "Real":
		if value.Kind != RealKind && value.Kind != IntegerKind {
			return mismatch("another kind of value")
		}
	default:
		if enumeration, ok := ontology.LookupEnumeration(parameter.Type); ok {
			if value.Kind != EnumKind && value.Kind != StringKind || !slices.Contains(enumeration.Literals, value.String) {
				return mismatch(fmt.Sprintf("%q", value.String))
			}
			return nil
		}
		if value.Kind != ElementKind {
			return mismatch("another kind of value")
		}
		if value.Element.ID == "" {
			return fmt.Errorf("%w: %s names no element", ErrInvalidArgument, parameter.Name)
		}
		if !ontology.IsAncestorOrSelf(value.Element.Metaclass, parameter.Type) {
			return mismatch("a " + value.Element.Metaclass)
		}
	}
	return nil
}

// implementation is the body a metaclass gives an operation; a subclass's redefines its ancestors'.
type implementation struct {
	class string
	body  func(c *call, self Element, a Arguments) []Value
}

var implementations = map[string][]implementation{}

func define(class, name string, body func(c *call, self Element, a Arguments) []Value) {
	implementations[name] = append(implementations[name], implementation{class: class, body: body})
}

type propertyKey struct{ id, name string }

// call is one invocation: the first failure is kept in err, after which every read answers empty.
type call struct {
	model      Model
	properties map[propertyKey][]Value
	reads      int
	depth      int
	calls      int
	err        error
	answers    map[string]answer
	frames     []*frame
}

// answer is the result of an operation that took exclusions, and the elements it tested against them:
// it holds for any exclusions that name none of those elements.
type answer struct {
	values []Value
	tested map[string]struct{}
}

// frame collects what one such evaluation tests; excluded says a test found its element excluded.
type frame struct {
	tested   map[string]struct{}
	excluded bool
}

var exclusionParameters = []string{"excluded", "excludedNamespaces", "excludedTypes"}

// excludes is the membership test of an exclusion argument, recorded for the evaluation's answer.
func (c *call) excludes(excluded []Element, element Element) bool {
	found := includes(excluded, element)
	if len(c.frames) > 0 {
		top := c.frames[len(c.frames)-1]
		top.tested[element.ID] = struct{}{}
		top.excluded = top.excluded || found
	}
	return found
}

// answerKey identifies an evaluation apart from its exclusions; ok is false when it takes none.
func answerKey(self Element, name string, a Arguments) (key string, ok bool) {
	names := make([]string, 0, len(a))
	for parameter := range a {
		if slices.Contains(exclusionParameters, parameter) {
			ok = true
			continue
		}
		names = append(names, parameter)
	}
	if !ok {
		return "", false
	}
	slices.Sort(names)
	var b strings.Builder
	fmt.Fprintf(&b, "%q %s", self.ID, name)
	for _, parameter := range names {
		fmt.Fprintf(&b, " %s=", parameter)
		for _, value := range a[parameter] {
			fmt.Fprintf(&b, "%d:%q:%q:%t:%d:%g,", value.Kind, value.Element.ID, value.String, value.Boolean, value.Integer, value.Real)
		}
	}
	return b.String(), true
}

// remembered answers a repeated evaluation whose exclusions name nothing the first one tested.
func (c *call) remembered(key string, a Arguments) ([]Value, bool) {
	known, ok := c.answers[key]
	if !ok {
		return nil, false
	}
	for _, parameter := range exclusionParameters {
		for _, element := range a.elements(parameter) {
			if _, tested := known.tested[element.ID]; tested {
				return nil, false
			}
		}
	}
	if len(c.frames) > 0 {
		maps.Copy(c.frames[len(c.frames)-1].tested, known.tested)
	}
	return known.values, true
}

// evaluate runs a body that takes exclusions and remembers its answer when no test excluded anything.
func (c *call) evaluate(key string, body func() []Value) []Value {
	current := &frame{tested: map[string]struct{}{}}
	c.frames = append(c.frames, current)
	values := body()
	c.frames = c.frames[:len(c.frames)-1]
	if len(c.frames) > 0 {
		outer := c.frames[len(c.frames)-1]
		maps.Copy(outer.tested, current.tested)
		outer.excluded = outer.excluded || current.excluded
	}
	if c.err == nil && !current.excluded {
		c.answers[key] = answer{values: values, tested: current.tested}
	}
	return values
}

func (c *call) fail(err error) {
	if c.err == nil {
		c.err = err
	}
}

func (c *call) unsupported(format string, args ...any) []Value {
	c.fail(fmt.Errorf("%w: %s", ErrUnsupported, fmt.Sprintf(format, args...)))
	return nil
}

// invoke evaluates the most specific body of the operation for self's metaclass.
func (c *call) invoke(self Element, name string, a Arguments) []Value {
	if c.err != nil {
		return nil
	}
	var chosen *implementation
	for i := range implementations[name] {
		candidate := &implementations[name][i]
		if !ontology.IsAncestorOrSelf(self.Metaclass, candidate.class) {
			continue
		}
		if chosen == nil || ontology.IsAncestorOrSelf(candidate.class, chosen.class) {
			chosen = candidate
		}
	}
	if chosen == nil {
		return c.unsupported("%s has no evaluation of %s", self.Metaclass, name)
	}
	if c.calls++; c.calls > maxCalls {
		return c.unsupported("the evaluation of %s takes more than %d operation calls", name, maxCalls)
	}
	if c.depth++; c.depth > maxDepth {
		return c.unsupported("the evaluation of %s recurses deeper than %d calls", name, maxDepth)
	}
	defer func() { c.depth-- }()
	key, ok := answerKey(self, name, a)
	if !ok {
		return chosen.body(c, self, a)
	}
	if values, known := c.remembered(key, a); known {
		return values
	}
	return c.evaluate(key, func() []Value { return chosen.body(c, self, a) })
}

// get reads a property of an element, once per invocation.
func (c *call) get(element Element, name string) []Value {
	if c.err != nil {
		return nil
	}
	if element.ID == "" {
		return c.unsupported("an element without an id cannot be read for %s", name)
	}
	key := propertyKey{element.ID, name}
	if values, ok := c.properties[key]; ok {
		return values
	}
	if c.reads++; c.reads > maxReads {
		return c.unsupported("the evaluation reads more than %d properties", maxReads)
	}
	values, err := c.model.Property(element, name)
	if err != nil {
		return c.unsupported("%s of %s is not derived: %v", name, describe(element), err)
	}
	c.properties[key] = values
	return values
}

func describe(element Element) string {
	if element.QualifiedName != "" {
		return element.QualifiedName
	}
	return element.Metaclass + " " + element.ID
}

// elements reads an element-valued property.
func (c *call) elements(element Element, name string) []Element {
	return elementsOf(c.get(element, name))
}

// element reads a single-valued element property; false when it is null.
func (c *call) element(element Element, name string) (Element, bool) {
	values := c.elements(element, name)
	if len(values) == 0 {
		return Element{}, false
	}
	return values[0], true
}

// text reads a String or enumeration property; false when it is null.
func (c *call) text(element Element, name string) (string, bool) {
	values := c.get(element, name)
	if len(values) == 0 || values[0].Kind != StringKind && values[0].Kind != EnumKind {
		return "", false
	}
	return values[0].String, true
}

// flag reads a Boolean property, false when it is unset.
func (c *call) flag(element Element, name string) bool {
	values := c.get(element, name)
	return len(values) > 0 && values[0].Kind == BooleanKind && values[0].Boolean
}

// through reads a property of each element in turn, as an OCL navigation over a collection does.
func (c *call) through(from []Element, name string) []Element {
	var out []Element
	for _, element := range from {
		out = append(out, c.elements(element, name)...)
	}
	return out
}

// closure is OCL's closure: from and everything step reaches from it, each once, in discovery order.
func (c *call) closure(from []Element, step func(Element) []Element) []Element {
	out := unique(from)
	for i := 0; i < len(out) && c.err == nil; i++ {
		for _, next := range step(out[i]) {
			if !includes(out, next) {
				out = append(out, next)
			}
		}
	}
	return out
}

func isKind(element Element, class string) bool {
	return ontology.IsAncestorOrSelf(element.Metaclass, class)
}

func selectKind(from []Element, class string) []Element {
	var out []Element
	for _, element := range from {
		if isKind(element, class) {
			out = append(out, element)
		}
	}
	return out
}

func includes(in []Element, element Element) bool {
	return slices.ContainsFunc(in, func(other Element) bool { return other.ID == element.ID })
}

// unique keeps the first occurrence of each element.
func unique(in []Element) []Element {
	out := make([]Element, 0, len(in))
	for _, element := range in {
		if !includes(out, element) {
			out = append(out, element)
		}
	}
	return out
}

// union is the ordered-set union of its operands.
func union(sets ...[]Element) []Element {
	return unique(slices.Concat(sets...))
}

func elementsOf(values []Value) []Element {
	out := make([]Element, 0, len(values))
	for _, value := range values {
		if value.Kind == ElementKind {
			out = append(out, value.Element)
		}
	}
	return out
}

func valuesOf(elements []Element) []Value {
	out := make([]Value, 0, len(elements))
	for _, element := range elements {
		out = append(out, Value{Kind: ElementKind, Element: element})
	}
	return out
}

func optional(element Element, ok bool) []Value {
	if !ok {
		return nil
	}
	return []Value{{Kind: ElementKind, Element: element}}
}

func boolean(value bool) []Value { return []Value{{Kind: BooleanKind, Boolean: value}} }

func text(value string, ok bool) []Value {
	if !ok {
		return nil
	}
	return []Value{{Kind: StringKind, String: value}}
}

func enum(value string, ok bool) []Value {
	if !ok {
		return nil
	}
	return []Value{{Kind: EnumKind, String: value}}
}

func (a Arguments) elements(name string) []Element { return elementsOf(a[name]) }

func (a Arguments) element(name string) (Element, bool) {
	values := a.elements(name)
	if len(values) == 0 {
		return Element{}, false
	}
	return values[0], true
}

func (a Arguments) flag(name string) bool { return len(a[name]) > 0 && a[name][0].Boolean }

func (a Arguments) text(name string) (string, bool) {
	if len(a[name]) == 0 {
		return "", false
	}
	return a[name][0].String, true
}

func (a Arguments) integer(name string) int64 {
	if len(a[name]) == 0 {
		return 0
	}
	return a[name][0].Integer
}

// Typed re-entries into an operation from another body.

func (c *call) elementsOp(self Element, name string, a Arguments) []Element {
	return elementsOf(c.invoke(self, name, a))
}

func (c *call) elementOp(self Element, name string, a Arguments) (Element, bool) {
	values := c.elementsOp(self, name, a)
	if len(values) == 0 {
		return Element{}, false
	}
	return values[0], true
}

func (c *call) flagOp(self Element, name string, a Arguments) bool {
	values := c.invoke(self, name, a)
	return len(values) > 0 && values[0].Boolean
}

func (c *call) textOp(self Element, name string, a Arguments) (string, bool) {
	values := c.invoke(self, name, a)
	if len(values) == 0 {
		return "", false
	}
	return values[0].String, true
}

func one(element Element) []Value { return valuesOf([]Element{element}) }
func flagOf(value bool) []Value   { return boolean(value) }
func textOf(value string) []Value { return text(value, true) }
func args(pairs ...any) Arguments {
	a := Arguments{}
	for i := 0; i+1 < len(pairs); i += 2 {
		name, _ := pairs[i].(string)
		switch value := pairs[i+1].(type) {
		case []Element:
			a[name] = valuesOf(value)
		case Element:
			a[name] = one(value)
		case bool:
			a[name] = boolean(value)
		case string:
			a[name] = textOf(value)
		case []Value:
			a[name] = value
		}
	}
	return a
}
