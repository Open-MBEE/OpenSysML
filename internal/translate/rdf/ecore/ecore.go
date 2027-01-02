// Package ecore reads the classes, properties and enumerations of the SysML v2
// metamodel out of its Ecore model, the SysML.ecore a pilot release publishes.
package ecore

import (
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	// The classifier and feature kinds the Ecore model spells.
	ecoreClass     = "ecore:EClass"
	ecoreEnum      = "ecore:EEnum"
	ecoreReference = "ecore:EReference"
	ecoreAttribute = "ecore:EAttribute"
	sysmlNS        = "https://www.omg.org/spec/SysML#"
	xsdNS          = "http://www.w3.org/2001/XMLSchema#"
	owlNS          = "http://www.w3.org/2002/07/owl#"
)

// nsURIVersion reads the version a namespace URI ends in: a date, or 2.0 as
// the releases before 2023-02 spell it, under http.
var nsURIVersion = regexp.MustCompile(`^https?://www\.omg\.org/spec/SysML/(\d{8}|2\.0)$`)

// Property is one eStructuralFeature. Kind is "ObjectProperty" or
// "DatatypeProperty"; Upper is the ecore upperBound as stated, 1 when absent.
type Property struct {
	Name, DefiningClass, IRI, Kind, Range, Opposite string
	Lower, Upper                                    int
	Default                                         string
	HasDefault, Many, Ordered, Nonunique, Derived   bool
	Redefines, Subsets                              []string
}

// Parameter is one eParameter of an operation; Type is a metaclass, an
// enumeration or a primitive ("Boolean", "String", "Integer", "Real").
type Parameter struct {
	Name, Type string
	Many       bool
}

// Operation is one eOperation; Type and Many describe its result.
type Operation struct {
	Name, DefiningClass, Type string
	Many                      bool
	Parameters                []Parameter
}

// Class is one EClass with its direct superclasses, sorted.
type Class struct {
	Name     string
	Abstract bool
	Parents  []string
}

// Enumeration is one EEnum with its literals in declaration order.
type Enumeration struct {
	Name     string
	Literals []string
}

// Model is what a metamodel declares: properties ordered by IRI, classes and
// enumerations by name.
type Model struct {
	// NsURI is the package's namespace URI and Version the date or version it ends in.
	NsURI, Version string
	Properties     []Property
	Classes        []Class
	Enumerations   []Enumeration
	// Operations are ordered by defining class, then name.
	Operations []Operation
}

// Read parses the XMI of an Ecore model, which must be one flat package.
func Read(data []byte) (Package, error) {
	var pkg Package
	if err := xml.Unmarshal(data, &pkg); err != nil {
		return Package{}, err
	}
	if len(pkg.Subpackages) > 0 {
		return Package{}, errors.New("eSubpackages are not supported; the metamodel is one flat package")
	}
	if len(pkg.Classifiers) == 0 {
		return Package{}, errors.New("no eClassifiers found")
	}
	return pkg, nil
}

// Model reads the tables out of the package, checking that every
// cross-reference resolves inside it.
func (pkg Package) Model() (Model, error) {
	match := nsURIVersion.FindStringSubmatch(pkg.NsURI)
	if match == nil {
		return Model{}, fmt.Errorf("nsURI %q is not https://www.omg.org/spec/SysML/<yyyymmdd> or http://www.omg.org/spec/SysML/2.0", pkg.NsURI)
	}
	properties, classes, err := tables(pkg)
	if err != nil {
		return Model{}, err
	}
	enums, err := enumerationTables(pkg)
	if err != nil {
		return Model{}, err
	}
	operations, err := operationTables(pkg)
	if err != nil {
		return Model{}, err
	}
	return Model{
		NsURI: pkg.NsURI, Version: match[1], Properties: properties, Classes: classes, Enumerations: enums,
		Operations: operations,
	}, nil
}

// datatypeRanges maps an ecore primitive, in the pilot's own spelling and in
// Ecore's, to the XSD or OWL datatype the RDF mapping writes it as.
var datatypeRanges = map[string]string{
	"Boolean": xsdNS + "boolean", "EBoolean": xsdNS + "boolean",
	"String": xsdNS + "string", "EString": xsdNS + "string",
	"Integer": xsdNS + "int", "EInt": xsdNS + "int",
	"Real": owlNS + "real", "EDouble": owlNS + "real",
}

// Package and the types below are the part of the ecore XMI the tables read.
type Package struct {
	NsURI       string        `xml:"nsURI,attr"`
	Classifiers []eClassifier `xml:"eClassifiers"`
	Subpackages []struct{}    `xml:"eSubpackages"`
}

type eClassifier struct {
	Type       string       `xml:"http://www.w3.org/2001/XMLSchema-instance type,attr"`
	Name       string       `xml:"name,attr"`
	Abstract   bool         `xml:"abstract,attr"`
	SuperTypes string       `xml:"eSuperTypes,attr"`
	Features   []eFeature   `xml:"eStructuralFeatures"`
	Operations []eOperation `xml:"eOperations"`
	Literals   []eLiteral   `xml:"eLiterals"`
}

type eLiteral struct {
	Name string `xml:"name,attr"`
}

type eFeature struct {
	Type                string        `xml:"http://www.w3.org/2001/XMLSchema-instance type,attr"`
	Name                string        `xml:"name,attr"`
	EType               string        `xml:"eType,attr"`
	LowerBound          string        `xml:"lowerBound,attr"`
	UpperBound          string        `xml:"upperBound,attr"`
	DefaultValueLiteral *string       `xml:"defaultValueLiteral,attr"`
	Ordered             string        `xml:"ordered,attr"`
	Unique              string        `xml:"unique,attr"`
	Derived             bool          `xml:"derived,attr"`
	Opposite            string        `xml:"eOpposite,attr"`
	Annotations         []eAnnotation `xml:"eAnnotations"`
}

type eOperation struct {
	Name       string       `xml:"name,attr"`
	EType      string       `xml:"eType,attr"`
	UpperBound string       `xml:"upperBound,attr"`
	Parameters []eParameter `xml:"eParameters"`
}

type eParameter struct {
	Name       string `xml:"name,attr"`
	EType      string `xml:"eType,attr"`
	UpperBound string `xml:"upperBound,attr"`
}

type eAnnotation struct {
	Source     string `xml:"source,attr"`
	References string `xml:"references,attr"`
}

// primitiveTypes maps an ecore primitive to the name the specification gives it.
var primitiveTypes = map[string]string{
	"Boolean": "Boolean", "EBoolean": "Boolean",
	"String": "String", "EString": "String",
	"Integer": "Integer", "EInt": "Integer",
	"Real": "Real", "EDouble": "Real",
}

func operationTables(pkg Package) ([]Operation, error) {
	classifiers := map[string]bool{}
	for _, c := range pkg.Classifiers {
		classifiers[c.Name] = true
	}
	typeOf := func(ref string) (string, error) {
		name := ref[strings.LastIndexAny(ref, "/#")+1:]
		if primitive, ok := primitiveTypes[name]; ok {
			return primitive, nil
		}
		if local, ok := strings.CutPrefix(ref, "#//"); ok && classifiers[local] {
			return local, nil
		}
		return "", fmt.Errorf("eType %q is neither a primitive nor a classifier of the package", ref)
	}
	var operations []Operation
	seen := map[string]bool{}
	for _, c := range pkg.Classifiers {
		for _, o := range c.Operations {
			qualified := c.Name + "::" + o.Name
			if o.Name == "" || seen[qualified] {
				return nil, fmt.Errorf("%s: eOperations without a name or declared twice", qualified)
			}
			seen[qualified] = true
			op := Operation{Name: o.Name, DefiningClass: c.Name}
			var err error
			if op.Type, err = typeOf(o.EType); err != nil {
				return nil, fmt.Errorf("%s: %w", qualified, err)
			}
			if op.Many, err = isMany(o.UpperBound); err != nil {
				return nil, fmt.Errorf("%s: %w", qualified, err)
			}
			for _, p := range o.Parameters {
				param := Parameter{Name: p.Name}
				if param.Type, err = typeOf(p.EType); err != nil {
					return nil, fmt.Errorf("%s(%s): %w", qualified, p.Name, err)
				}
				if param.Many, err = isMany(p.UpperBound); err != nil {
					return nil, fmt.Errorf("%s(%s): %w", qualified, p.Name, err)
				}
				op.Parameters = append(op.Parameters, param)
			}
			operations = append(operations, op)
		}
	}
	sort.Slice(operations, func(i, j int) bool {
		if operations[i].DefiningClass != operations[j].DefiningClass {
			return operations[i].DefiningClass < operations[j].DefiningClass
		}
		return operations[i].Name < operations[j].Name
	})
	return operations, nil
}

func enumerationTables(pkg Package) ([]Enumeration, error) {
	var enums []Enumeration
	for _, classifier := range pkg.Classifiers {
		if classifier.Type != ecoreEnum {
			continue
		}
		if len(classifier.Literals) == 0 {
			return nil, fmt.Errorf("EEnum %s has no literals", classifier.Name)
		}
		enum := Enumeration{Name: classifier.Name, Literals: make([]string, 0, len(classifier.Literals))}
		for _, literal := range classifier.Literals {
			if literal.Name == "" {
				return nil, fmt.Errorf("EEnum %s has a literal without a name", classifier.Name)
			}
			enum.Literals = append(enum.Literals, literal.Name)
		}
		enums = append(enums, enum)
	}
	sort.Slice(enums, func(i, j int) bool { return enums[i].Name < enums[j].Name })
	return enums, nil
}

// tables reads the classes and properties out of the package, checking every
// cross-reference resolves inside it.
func tables(pkg Package) ([]Property, []Class, error) {
	kinds := map[string]string{}
	features := map[string]bool{}
	for _, c := range pkg.Classifiers {
		if c.Name == "" {
			return nil, nil, errors.New("eClassifiers without a name")
		}
		if _, dup := kinds[c.Name]; dup {
			return nil, nil, fmt.Errorf("eClassifiers %s declared twice", c.Name)
		}
		kinds[c.Name] = c.Type
		for _, f := range c.Features {
			features[c.Name+"::"+f.Name] = true
		}
	}
	var (
		properties []Property
		classes    []Class
	)
	for _, c := range pkg.Classifiers {
		if c.Type != ecoreClass {
			if len(c.Features) > 0 {
				return nil, nil, fmt.Errorf("%s: a %s with eStructuralFeatures", c.Name, c.Type)
			}
			continue
		}
		var parents []string
		for _, ref := range strings.Fields(c.SuperTypes) {
			parent, ok := strings.CutPrefix(ref, "#//")
			if !ok || kinds[parent] != ecoreClass {
				return nil, nil, fmt.Errorf("%s: eSuperTypes %s is no EClass of the package", c.Name, ref)
			}
			parents = append(parents, parent)
		}
		sort.Strings(parents)
		classes = append(classes, Class{Name: c.Name, Abstract: c.Abstract, Parents: parents})
		for _, f := range c.Features {
			p, err := newProperty(c.Name, f, kinds, features)
			if err != nil {
				return nil, nil, fmt.Errorf("%s::%s: %w", c.Name, f.Name, err)
			}
			properties = append(properties, p)
		}
	}
	sort.Slice(properties, func(i, j int) bool { return properties[i].IRI < properties[j].IRI })
	sort.Slice(classes, func(i, j int) bool { return classes[i].Name < classes[j].Name })
	return properties, classes, nil
}

func newProperty(defining string, f eFeature, kinds map[string]string, features map[string]bool) (Property, error) {
	if f.Name == "" || strings.Contains(f.Name, "_") {
		return Property{}, fmt.Errorf("feature name %q cannot form a <Metaclass>_<name> IRI", f.Name)
	}
	many, err := isMany(f.UpperBound)
	if err != nil {
		return Property{}, err
	}
	upper, err := upperBound(f.UpperBound)
	if err != nil {
		return Property{}, err
	}
	lower, err := lowerBound(f.LowerBound)
	if err != nil {
		return Property{}, err
	}
	p := Property{
		Name:          f.Name,
		DefiningClass: defining,
		IRI:           sysmlNS + defining + "_" + f.Name,
		Lower:         lower,
		Many:          many,
		Upper:         upper,
		Derived:       f.Derived,
	}
	// Like ordered, unique only means something on a multi-valued feature.
	p.Ordered = p.Many && f.Ordered != "false"
	p.Nonunique = p.Many && f.Unique == "false"
	local, isLocal := strings.CutPrefix(f.EType, "#//")
	switch {
	case f.Type == ecoreReference && isLocal && kinds[local] == ecoreClass:
		p.Kind, p.Range = "ObjectProperty", sysmlNS+local
	case f.Type == ecoreAttribute && isLocal && kinds[local] == ecoreEnum:
		p.Kind, p.Range = "DatatypeProperty", sysmlNS+local
	case f.Type == ecoreAttribute && !isLocal:
		_, primitive, _ := strings.Cut(f.EType, "#//")
		if p.Range = datatypeRanges[primitive]; p.Range == "" {
			return Property{}, fmt.Errorf("eType %q is no primitive the table maps", f.EType)
		}
		p.Kind = "DatatypeProperty"
	default:
		return Property{}, fmt.Errorf("a %s typed %q, which the table cannot range over", f.Type, f.EType)
	}
	if f.Type == ecoreAttribute {
		p.Default, p.HasDefault = defaultValue(f.DefaultValueLiteral, p.Range)
	}
	if f.Opposite != "" {
		var opposite []string
		if opposite, err = featureRefs(f.Opposite, features); err != nil {
			return Property{}, fmt.Errorf("eOpposite: %w", err)
		}
		if len(opposite) != 1 {
			return Property{}, fmt.Errorf("eOpposite %q names %d features", f.Opposite, len(opposite))
		}
		p.Opposite = opposite[0]
	}
	for _, a := range f.Annotations {
		switch a.Source {
		case "redefines":
			p.Redefines, err = featureRefs(a.References, features)
		case "subsets":
			p.Subsets, err = featureRefs(a.References, features)
		}
		if err != nil {
			return Property{}, fmt.Errorf("%s: %w", a.Source, err)
		}
	}
	return p, nil
}

// isMany is EMF's ETypedElement.isMany: a bound above 1, or -1 (unbounded). An absent
// bound is ecore's default 1; -2 (unspecified) is single-valued, and EcoreValidator rejects the rest.
func isMany(upperBound string) (bool, error) {
	if upperBound == "" {
		return false, nil
	}
	n, err := strconv.Atoi(upperBound)
	if err != nil || n == 0 || n < -2 {
		return false, fmt.Errorf("upperBound %q is not -2, -1 or a positive integer, as ecore requires", upperBound)
	}
	return n > 1 || n == -1, nil
}

// upperBound is the ecore upperBound as stated: -1 unbounded, -2 unspecified, else the
// bound; an absent one is ecore's default 1.
func upperBound(bound string) (int, error) {
	if _, err := isMany(bound); err != nil {
		return 0, err
	}
	if bound == "" {
		return 1, nil
	}
	return strconv.Atoi(bound)
}

// lowerBound is the ecore lowerBound, whose absence means 0; EcoreValidator rejects a negative one.
func lowerBound(bound string) (int, error) {
	if bound == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(bound)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("lowerBound %q is not a non-negative integer, as ecore requires", bound)
	}
	return n, nil
}

// defaultValue is EMF's getDefaultValue for an attribute: its defaultValueLiteral, else the
// datatype's own default, which among the mapped primitives only boolean has (false).
func defaultValue(literal *string, rangeIRI string) (value string, ok bool) {
	if literal != nil {
		return *literal, true
	}
	if rangeIRI == xsdNS+"boolean" {
		return "false", true
	}
	return "", false
}

// featureRefs turns "#//Class/feature ..." references into "Class::feature" names, each a declared feature.
func featureRefs(refs string, features map[string]bool) ([]string, error) {
	var out []string
	for _, ref := range strings.Fields(refs) {
		path, ok := strings.CutPrefix(ref, "#//")
		owner, name, qualified := strings.Cut(path, "/")
		if !ok || !qualified || !features[owner+"::"+name] {
			return nil, fmt.Errorf("%s is no eStructuralFeature of the package", ref)
		}
		out = append(out, owner+"::"+name)
	}
	return out, nil
}
