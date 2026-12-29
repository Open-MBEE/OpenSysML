package ontology

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// Unmapped is one statement of a profiled graph the ontology has no term for:
// its property is undeclared, declared on another metaclass, or of the other kind.
type Unmapped struct {
	// Class is the subject's metaclass name, or "" for an untyped subject.
	Class string
	// Property is the unqualified name the statement was written under.
	Property string
	Subject  string
}

// UnmappedPrefix opens the extension-namespace name of a statement the ontology has no
// property for: sysml:target becomes sysx:flexo_target. No other extension term holds
// an underscore, so a moved statement never takes a name that already means something else.
const UnmappedPrefix = "flexo_"

// Profile returns g in the OWL ontology's convention: each SysML-namespace
// property under the IRI of the metaclass declaring it (sysml:Element_declaredName).
// A statement the ontology has no term for moves to the extension namespace under
// UnmappedPrefix and is reported.
func Profile(g *rdf.Graph) (*rdf.Graph, []Unmapped) {
	triples := g.Triples()
	builder := rdf.NewGraphBuilder(len(triples))
	types := make(map[rdf.Term]string)
	var unmapped []Unmapped
	for _, triple := range triples {
		name, ok := strings.CutPrefix(triple.Predicate.Value, rdf.SysML)
		if !ok {
			builder.AddTriple(triple)
			continue
		}
		class, known := types[triple.Subject]
		if !known {
			class = classNameOf(subjectType(g, triple.Subject))
			types[triple.Subject] = class
		}
		if property, ok := profileProperty(class, name, triple.Object); ok {
			builder.Add(triple.Subject, rdf.IRI(property.IRI), triple.Object)
			continue
		}
		builder.Add(triple.Subject, rdf.OpenSysMLTerm(UnmappedPrefix+name), triple.Object)
		unmapped = append(unmapped, Unmapped{Class: class, Property: name, Subject: triple.Subject.Value})
	}
	for prefix, namespace := range g.Prefixes {
		builder.SetPrefix(prefix, namespace)
	}
	return builder.Build(), unmapped
}

// IsProfiled reports whether g states a property under its metaclass-qualified
// IRI or under UnmappedPrefix, which only a graph in the ontology profile does.
func IsProfiled(g *rdf.Graph) bool {
	index()
	moved := rdf.OpenSysML + UnmappedPrefix
	for _, triple := range g.Triples() {
		if _, qualified := propertiesByIRI[triple.Predicate.Value]; qualified || strings.HasPrefix(triple.Predicate.Value, moved) {
			return true
		}
	}
	return false
}

// profileProperty is the declaration class holds name under whose kind accepts
// object, the most specific one first; a subject outside the metamodel has none.
func profileProperty(class, name string, object rdf.Term) (Property, bool) {
	if _, declared := LookupClass(class); !declared {
		return Property{}, false
	}
	if property, ok := PropertyOf(class, name); ok && objectMatchesKind(property.Kind, object) {
		return property, true
	}
	for _, property := range LookupProperty(name) {
		if IsAncestorOrSelf(class, property.DefiningClass) && objectMatchesKind(property.Kind, object) {
			return property, true
		}
	}
	return Property{}, false
}

// CheckProfile reports every way a graph in the ontology profile disagrees
// with the ontology: a SysML-namespace predicate that is no property IRI of it,
// one whose domain the subject's metaclass is outside, or an object of the other kind.
func CheckProfile(g *rdf.Graph) []Violation {
	index()
	var out []Violation
	types := make(map[rdf.Term]string)
	for _, triple := range g.Triples() {
		name, ok := strings.CutPrefix(triple.Predicate.Value, rdf.SysML)
		if !ok {
			continue
		}
		class, known := types[triple.Subject]
		if !known {
			class = classNameOf(subjectType(g, triple.Subject))
			types[triple.Subject] = class
		}
		found := Violation{Class: class, Property: name, Subject: triple.Subject.Value}
		property, declared := propertiesByIRI[triple.Predicate.Value]
		switch {
		case class == "":
			found.Kind, found.Class, found.Detail = UntypedSubject, missing, "subject carries SysML properties but no rdf:type"
		case !declared:
			found.Kind, found.Detail = UnknownProperty, "the ontology declares no property "+triple.Predicate.Value
		case !IsAncestorOrSelf(class, property.DefiningClass):
			found.Kind, found.Detail = DomainMismatch, "the domain "+property.DefiningClass+" is not "+class+" or an ancestor of it"
		case property.Kind == DatatypeProperty && !triple.Object.IsLiteral():
			found.Kind, found.Detail = IRIForDatatypeProperty, "the object is the IRI "+triple.Object.Value
		case property.Kind == ObjectProperty && !triple.Object.IsIRI():
			found.Kind, found.Detail = LiteralForObjectProperty, "the object is the literal "+triple.Object.String()
		default:
			continue
		}
		out = append(out, found)
	}
	return out
}
