package query

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// MetamodelTypeNameOf returns the reflective metaclass name an element reports as @type.
func MetamodelTypeNameOf(sym *symbols.Symbol) string {
	return (*semantics.Model)(nil).MetaclassNameOf(sym)
}

// MetamodelTypeName returns the default metamodel type associated with a symbol kind.
func MetamodelTypeName(kind symbols.SymbolKind) string {
	return semantics.MetaclassNameForKind(kind)
}

// IsMetamodelTypeName reports whether some element can report name as its @type.
func IsMetamodelTypeName(name string) bool {
	return semantics.IsMetaclassName(name)
}
