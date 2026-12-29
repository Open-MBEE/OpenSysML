// A term goes to the module of the XMI package declaring it: a property with its
// rdfs:domain class, an anonymous axiom with its subject; modules import what they refer to.

package main

import "fmt"

// Well-known namespaces.
const (
	SysMLNS = "https://www.omg.org/spec/SysML#"
	RDFNS   = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	RDFSNS  = "http://www.w3.org/2000/01/rdf-schema#"
	OWLNS   = "http://www.w3.org/2002/07/owl#"
	XSDNS   = "http://www.w3.org/2001/XMLSchema#"
	EcoreNS = "http://www.eclipse.org/emf/2002/Ecore#"
	DCNS    = "http://purl.org/dc/elements/1.1/"

	// EcoreOntology is the ontology SysML.owl imports for Ecore:isOrdered.
	EcoreOntology = "http://www.eclipse.org/emf/2002/Ecore"
)

// NodeKind discriminates the three RDF node kinds an OWL ontology needs.
type NodeKind int

const (
	// IRINode is a named node.
	IRINode NodeKind = iota
	// BlankNode is an anonymous node (a restriction, a list cell).
	BlankNode
	// LiteralNode is a literal, plain or typed.
	LiteralNode
)

// Node is one RDF term.
type Node struct {
	Kind NodeKind
	// Value is the IRI, the blank node label, or the literal's lexical form.
	Value string
	// Datatype is the literal's datatype IRI; empty for a plain literal.
	Datatype string
}

// IRI returns a named node.
func IRI(iri string) Node { return Node{Kind: IRINode, Value: iri} }

// Blank returns an anonymous node with the given label.
func Blank(label string) Node { return Node{Kind: BlankNode, Value: label} }

// Literal returns a literal, typed when datatype is not empty.
func Literal(value, datatype string) Node {
	return Node{Kind: LiteralNode, Value: value, Datatype: datatype}
}

func (n Node) String() string {
	switch n.Kind {
	case BlankNode:
		return "_:" + n.Value
	case LiteralNode:
		if n.Datatype != "" {
			return fmt.Sprintf("%q^^<%s>", n.Value, n.Datatype)
		}
		return fmt.Sprintf("%q", n.Value)
	default:
		return "<" + n.Value + ">"
	}
}

// Triple is one statement.
type Triple struct {
	Subject, Predicate, Object Node
}

func (t Triple) String() string {
	return t.Subject.String() + " " + t.Predicate.String() + " " + t.Object.String()
}
