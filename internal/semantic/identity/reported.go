package identity

import "github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"

// ReportedID is the id sym is named by to another process: its qualified name, or the
// normative id of a library element whose qualified name a model element is declared under.
func ReportedID(idx *symbols.Index, sym *symbols.Symbol) string {
	fqn := symbols.FQNOf(sym)
	if idx == nil || !idx.Library(sym) {
		return fqn
	}
	for _, other := range idx.LookupQualified(fqn) {
		if idx.Library(other) {
			continue
		}
		if element, ok := LibraryCatalogWithOpenSysML(idx).ElementForSymbol(sym); ok {
			return element.ID
		}
		break
	}
	return fqn
}

// ReportedElements is the elements ReportedID names by id: the model's under a name a library
// element shares, which is named by its normative id.
func ReportedElements(idx *symbols.Index, id string) []*symbols.Symbol {
	if idx == nil {
		return nil
	}
	named := idx.LookupReported(id)
	var model []*symbols.Symbol
	for _, sym := range named {
		if !idx.Library(sym) {
			model = append(model, sym)
		}
	}
	if len(model) != 0 {
		return model
	}
	if len(named) != 0 {
		return named
	}
	if element, ok := LibraryCatalogWithOpenSysML(idx).Element(id); ok {
		return []*symbols.Symbol{element.Symbol}
	}
	return nil
}
