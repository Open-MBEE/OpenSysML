package kit

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// WalkSymbols visits every symbol of the scope subtree exactly once.
func WalkSymbols(ctx *Context, root *symbols.Scope, visit func(*symbols.Symbol)) {
	for _, sym := range Symbols(ctx, root) {
		visit(sym)
	}
}

func Symbols(ctx *Context, root *symbols.Scope) []*symbols.Symbol {
	if ctx != nil {
		if cached, ok := ctx.symbolCache[root]; ok {
			return cached
		}
	}
	out := symbols.CollectSymbols(root)
	if ctx != nil {
		if ctx.symbolCache == nil {
			ctx.symbolCache = make(map[*symbols.Scope][]*symbols.Symbol)
		}
		ctx.symbolCache[root] = out
	}
	return out
}

// ReferenceScope returns the scope a symbol's own references resolve in.
func ReferenceScope(sym *symbols.Symbol) *symbols.Scope {
	if sym == nil {
		return nil
	}
	if sym.Scope != nil {
		return sym.Scope
	}
	return sym.OwnerScope
}
