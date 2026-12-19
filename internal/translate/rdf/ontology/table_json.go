package ontology

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Table is the generated metamodel table in one record, the form -metamodel-table
// writes so tools outside this module read the same table the writers do.
type Table struct {
	// Metamodel is Version, the date in the ecore's namespace URI.
	Metamodel string `json:"metamodel"`
	// PilotTag and PilotCommit name the pilot release the table was generated from.
	PilotTag     string             `json:"pilotTag"`
	PilotCommit  string             `json:"pilotCommit"`
	Classes      []TableClass       `json:"classes"`
	Properties   []TableProperty    `json:"properties"`
	Enumerations []TableEnumeration `json:"enumerations"`
}

// TableClass is Class with JSON names and QualifiedName, the name the reflective library declares it under
// (KerML::Root::Comment). Name is its key in the table: parents, definingClass and ranges refer to it.
type TableClass struct {
	Name          string   `json:"name"`
	Abstract      bool     `json:"abstract"`
	Parents       []string `json:"parents"`
	QualifiedName string   `json:"qualifiedName"`
}

// TableEnumeration is Enumeration with JSON names and QualifiedName, as TableClass has it.
type TableEnumeration struct {
	Name          string   `json:"name"`
	Literals      []string `json:"literals"`
	QualifiedName string   `json:"qualifiedName"`
}

// TableProperty gives each property its kind ("object"/"datatype"), its range as a metaclass
// or enumeration name (else the datatype IRI) and its ecore upper bound as stated (-1 unbounded, -2 unspecified).
type TableProperty struct {
	Name          string   `json:"name"`
	DefiningClass string   `json:"definingClass"`
	Kind          string   `json:"kind"`
	Range         string   `json:"range"`
	Lower         int      `json:"lower"`
	Upper         int      `json:"upper"`
	Ordered       bool     `json:"ordered"`
	Nonunique     bool     `json:"nonunique"`
	Derived       bool     `json:"derived"`
	Default       *string  `json:"default,omitempty"`
	Redefines     []string `json:"redefines,omitempty"`
	Subsets       []string `json:"subsets,omitempty"`
	Opposite      string   `json:"opposite,omitempty"`
}

// CurrentTable returns the committed table as one record. declared gives the qualified names the reflective
// library declares each simple name under; a class or enumeration without exactly one is an error.
func CurrentTable(declared map[string][]string) (Table, error) {
	table := Table{
		Metamodel:    Version,
		PilotTag:     SourceTag,
		PilotCommit:  SourceCommit,
		Classes:      make([]TableClass, 0, len(classes)),
		Enumerations: make([]TableEnumeration, 0, len(enumerations)),
		Properties:   make([]TableProperty, 0, len(properties)),
	}
	var errs []error
	qualified := func(kind, name string) string {
		names := declared[name]
		switch len(names) {
		case 1:
			return names[0]
		case 0:
			errs = append(errs, fmt.Errorf("%s %s: the reflective library declares none of the name", kind, name))
		default:
			errs = append(errs, fmt.Errorf("%s %s: the reflective library declares %d of the name: %s",
				kind, name, len(names), strings.Join(names, ", ")))
		}
		return ""
	}
	for _, c := range classes {
		table.Classes = append(table.Classes, TableClass{
			Name: c.Name, Abstract: c.Abstract, Parents: append([]string{}, c.Parents...),
			QualifiedName: qualified("metaclass", c.Name),
		})
	}
	for _, e := range enumerations {
		table.Enumerations = append(table.Enumerations, TableEnumeration{
			Name: e.Name, Literals: append([]string{}, e.Literals...), QualifiedName: qualified("enumeration", e.Name),
		})
	}
	for _, p := range properties {
		table.Properties = append(table.Properties, tableProperty(p))
	}
	if len(errs) != 0 {
		return Table{}, fmt.Errorf("metamodel table: %w", errors.Join(errs...))
	}
	return table, nil
}

func tableProperty(p Property) TableProperty {
	out := TableProperty{
		Name: p.Name, DefiningClass: p.DefiningClass, Kind: "datatype", Range: p.Range,
		Lower: p.Lower, Upper: p.UpperBound(), Ordered: p.Ordered, Nonunique: p.Nonunique, Derived: p.Derived,
		Redefines: append([]string(nil), p.Redefines...), Subsets: append([]string(nil), p.Subsets...),
		Opposite: p.Opposite,
	}
	if p.Kind == ObjectProperty {
		out.Kind = "object"
	}
	if local := LocalName(p.Range); local != "" {
		if _, ok := LookupClass(local); ok {
			out.Range = local
		} else if _, ok := LookupEnumeration(local); ok {
			out.Range = local
		}
	}
	if p.HasDefault {
		value := p.Default
		out.Default = &value
	}
	return out
}

// MarshalTable writes CurrentTable as indented JSON ending in a newline.
func MarshalTable(declared map[string][]string) ([]byte, error) {
	table, err := CurrentTable(declared)
	if err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(table, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}
