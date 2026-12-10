package queryexec

import (
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// PropertyReader reads a metaclass property the semantic model does not, as GetElementProperties
// answers it: through the metamodel evaluator over a model of the reader's own, under its lock.
type PropertyReader interface {
	// Read is the value of the named property of sym; false when nothing answers it.
	Read(sym *symbols.Symbol, property string) (metamodel.Value, bool)
	// SymbolOf is the symbol standing for an element Read answered with; false when it has none.
	SymbolOf(element metamodel.Element) (*symbols.Symbol, metamodel.Element, bool)
}

// PropertySource opens a reader over a model's documents. The converter registers one
// (queryexec/elementids), so a binary that links no translator leaves such a property unserved.
type PropertySource func(index *symbols.Index, docs []ElementIDDocument, text source.Lookup) PropertyReader

var propertySource PropertySource

// RegisterPropertySource installs the source metaclass properties are read from.
func RegisterPropertySource(s PropertySource) {
	if propertySource != nil {
		panic("queryexec: property source registered twice")
	}
	propertySource = s
}

// OpenProperties is the registered source over docs, opened on the first read (it resolves the
// model a second time); nil when none is linked.
func OpenProperties(index *symbols.Index, docs []ElementIDDocument, text source.Lookup) func() PropertyReader {
	if propertySource == nil {
		return nil
	}
	return sync.OnceValue(func() PropertyReader { return propertySource(index, docs, text) })
}

// readProperty reads a property the model declines through the context's reader; false when the
// reader declines it too or answers with an element that has no symbol to make a row of.
func (e *executor) readProperty(sym *symbols.Symbol, property string) ([]Value, bool) {
	if e.context.Properties == nil {
		return nil, false
	}
	reader := e.context.Properties()
	if reader == nil {
		return nil, false
	}
	value, ok := reader.Read(sym, property)
	if !ok {
		return nil, false
	}
	return e.readerValues(reader, sym, value, nil)
}

// readerValues appends the query values of an evaluated value to out: a collection's members
// in order, nothing for null.
func (e *executor) readerValues(reader PropertyReader, of *symbols.Symbol, value metamodel.Value, out []Value) ([]Value, bool) {
	switch value.Kind {
	case metamodel.NullValue:
		return out, true
	case metamodel.SequenceValue:
		for _, member := range value.Values {
			var ok bool
			if out, ok = e.readerValues(reader, of, member, out); !ok {
				return nil, false
			}
		}
		return out, true
	case metamodel.ElementValue, metamodel.MembershipValue:
		element := value.Element
		if value.Kind == metamodel.MembershipValue {
			element = metamodel.MembershipElement(value.Membership)
		}
		target, _, ok := reader.SymbolOf(element)
		if !ok || target == nil {
			return nil, false
		}
		return append(out, valueAt(ElementValue(target), ElementValue(of).Origin())), true
	case metamodel.StringValue:
		return append(out, StringValue(value.String)), true
	case metamodel.EnumValue:
		return append(out, StringValue(value.Enum)), true
	case metamodel.BooleanValue:
		return append(out, BooleanValue(value.Boolean)), true
	case metamodel.IntegerValue:
		return append(out, IntegerValue(value.Integer)), true
	case metamodel.RealValue:
		return append(out, RealValue(value.Real)), true
	}
	return nil, false
}
