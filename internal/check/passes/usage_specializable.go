package passes

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// UsageTakesTypesOf reports whether usage, subsetting or redefining feature, would inherit only
// types its kind takes: what the occurrence, inherited-typing and nearest-typing rules then accept.
func UsageTakesTypesOf(model *semantics.Model, resolver *resolve.Resolver, usage, feature *symbols.Symbol) bool {
	u, ok := usage.Decl.(*ast.Usage)
	if !ok || feature == nil {
		return true
	}
	decl := declKind{useKind: u.Kind, direction: u.Direction, keyword: u.Keyword, span: u.Span(), sym: usage}
	for _, typ := range usageTypesOf(model, resolver, feature, false, make(map[*symbols.Symbol]bool)) {
		if w8dOccurrenceUsageKinds[u.Kind] && w8dDataTypeKinds[typ.sym.Kind] {
			return false
		}
		if w11aInheritedTypingKinds[u.Kind] && typ.sym.Kind != symbols.SymbolUnknown && isDefKind(typ.sym.Kind) &&
			!usageTypeAllowed(model, resolver, decl, typ.sym) {
			return false
		}
	}
	if !feature.DeclaresUsage() || u.IsReference || u.Keyword == "" || u.Keyword == "feature" ||
		w11aInheritedTypingKinds[u.Kind] {
		return true
	}
	if _, _, stated := pilotTypingMessage(decl); !stated {
		return true
	}
	for _, typ := range nearestDeclaredUsageTypesOf(model, resolver, feature, make(map[*symbols.Symbol]bool)) {
		if isDefKind(typ.sym.Kind) && !usageTypeAllowed(model, resolver, decl, typ.sym) {
			return false
		}
	}
	return true
}
