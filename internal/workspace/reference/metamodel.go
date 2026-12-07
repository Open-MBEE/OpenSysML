package reference

import (
	"sort"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// Metaclass is one class of the metamodel with the properties its instances have.
type Metaclass struct {
	Name     string `json:"name"`
	Abstract bool   `json:"abstract"`
	// Parents are the direct superclasses; Ancestors every superclass, sorted.
	Parents   []string `json:"parents"`
	Ancestors []string `json:"ancestors"`
	// Properties are the class's own, in the metamodel's order, then the
	// inherited ones by defining class and name.
	Properties []Property `json:"properties"`
	Source     Source     `json:"source"`
}

// Property is one metamodel property as a class declares it.
type Property struct {
	Name          string `json:"name"`
	DefiningClass string `json:"definingClass"`
	// Type is the local name of the property's type: a metaclass, an
	// enumeration or a primitive.
	Type string `json:"type"`
	// Multiplicity is "lower..upper", upper "*" when unbounded.
	Multiplicity string   `json:"multiplicity"`
	Derived      bool     `json:"derived"`
	Ordered      bool     `json:"ordered,omitempty"`
	Nonunique    bool     `json:"nonunique,omitempty"`
	Default      *string  `json:"default,omitempty"`
	Redefines    []string `json:"redefines,omitempty"`
	Subsets      []string `json:"subsets,omitempty"`
	Opposite     string   `json:"opposite,omitempty"`
	// IRI names the property in the RDF vocabulary of the metamodel.
	IRI    string `json:"iri"`
	Source Source `json:"source"`
}

// Enumeration is one metamodel enumeration with its literals in declaration order.
type Enumeration struct {
	Name     string   `json:"name"`
	Literals []string `json:"literals"`
	Source   Source   `json:"source"`
}

// metamodelPackages are the reflective packages a metaclass may be qualified
// with, each with the packages whose members it holds: SysML imports KerML's.
var metamodelPackages = map[string][]string{"SysML": {"SysML", "KerML"}, "KerML": {"KerML"}}

// metamodelName is the unqualified metamodel name segments spell, when they
// name one: the name alone, or qualified by a reflective package that holds it.
func (s *Set) metamodelName(segments []string) (string, bool) {
	switch {
	case len(segments) == 1:
		return segments[0], true
	case len(segments) == 2 && s.reflects(segments[0], segments[1]):
		return segments[1], true
	}
	return "", false
}

// reflects reports whether the reflective package pkg holds a declaration
// named name; any name passes where the library has no such package to ask.
func (s *Set) reflects(pkg, name string) bool {
	if _, ok := metamodelPackages[pkg]; !ok {
		return false
	}
	return s.reflective().holds(pkg, name)
}

// reflective is, per library package, the last segments of the names declared in it; nil
// where the library has no reflective package to consult, and every qualifier then stands.
type reflective map[string]map[string]bool

func (s *Set) reflective() reflective {
	d, err := s.load()
	if err != nil {
		return nil
	}
	held := reflective{}
	for _, owners := range metamodelPackages {
		for _, owner := range owners {
			held[owner] = map[string]bool{}
		}
	}
	for _, decl := range d.all {
		segments := symbols.SegmentsOf(decl.QualifiedName)
		if names, ok := held[segments[0]]; ok && len(segments) > 1 {
			names[segments[len(segments)-1]] = true
		}
	}
	return held
}

func (r reflective) holds(pkg, name string) bool {
	if r == nil || len(r[pkg]) == 0 {
		return true
	}
	for _, owner := range metamodelPackages[pkg] {
		if r[owner][name] {
			return true
		}
	}
	return false
}

// names are the spellings of a metamodel name under the reflective packages that hold it.
func (r reflective) names(name string) []string {
	var names []string
	for _, pkg := range []string{"KerML", "SysML"} {
		if r.holds(pkg, name) {
			names = append(names, pkg+"::"+name)
		}
	}
	return names
}

// Metaclass describes the named class with its own and inherited properties.
func (s *Set) Metaclass(name string) (Metaclass, bool) {
	class, ok := s.classes[name]
	if !ok {
		return Metaclass{}, false
	}
	ancestors := s.ancestors(name)
	m := Metaclass{
		Name:       class.Name,
		Abstract:   class.Abstract,
		Parents:    append([]string{}, class.Parents...),
		Ancestors:  ancestors,
		Properties: []Property{},
		Source:     s.metamodelSource(),
	}
	for _, p := range s.props[name] {
		m.Properties = append(m.Properties, s.property(p))
	}
	for _, ancestor := range ancestors {
		inherited := append([]ontology.Property{}, s.props[ancestor]...)
		sort.SliceStable(inherited, func(i, j int) bool { return inherited[i].Name < inherited[j].Name })
		for _, p := range inherited {
			m.Properties = append(m.Properties, s.property(p))
		}
	}
	return m, true
}

// ancestors are every superclass of the class, sorted.
func (s *Set) ancestors(name string) []string {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(n string) {
		for _, parent := range s.classes[n].Parents {
			if !seen[parent] {
				seen[parent] = true
				walk(parent)
			}
		}
	}
	walk(name)
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Property finds the property a class has under name: its own, else the nearest
// superclass's, superclasses at one distance read in name order.
func (s *Set) Property(class, name string) (Property, bool) {
	if _, ok := s.classes[class]; !ok {
		return Property{}, false
	}
	seen := map[string]bool{class: true}
	for level := []string{class}; len(level) > 0; {
		var next []string
		for _, c := range level {
			for _, p := range s.props[c] {
				if p.Name == name {
					return s.property(p), true
				}
			}
			for _, parent := range s.classes[c].Parents {
				if !seen[parent] {
					seen[parent] = true
					next = append(next, parent)
				}
			}
		}
		sort.Strings(next)
		level = next
	}
	return Property{}, false
}

// Enumeration describes the named enumeration.
func (s *Set) Enumeration(name string) (Enumeration, bool) {
	e, ok := s.enums[name]
	if !ok {
		return Enumeration{}, false
	}
	return Enumeration{Name: e.Name, Literals: append([]string{}, e.Literals...), Source: s.metamodelSource()}, true
}

func (s *Set) property(p ontology.Property) Property {
	out := Property{
		Name:          p.Name,
		DefiningClass: p.DefiningClass,
		Type:          ontology.LocalName(p.Range),
		Multiplicity:  multiplicity(p.Lower, p.UpperBound()),
		Derived:       p.Derived,
		Ordered:       p.Ordered,
		Nonunique:     p.Nonunique,
		Redefines:     p.Redefines,
		Subsets:       p.Subsets,
		Opposite:      p.Opposite,
		IRI:           p.IRI,
		Source:        s.metamodelSource(),
	}
	if p.HasDefault {
		out.Default = &p.Default
	}
	return out
}

// multiplicity writes ecore bounds as "lower..upper": -1 is unbounded and -2
// unspecified, both written "*" since neither states a bound.
func multiplicity(lower, upper int) string {
	hi := "*"
	if upper >= 0 {
		hi = strconv.Itoa(upper)
	}
	return strconv.Itoa(lower) + ".." + hi
}
