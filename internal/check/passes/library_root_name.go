package passes

import (
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// LibraryRootNamePass warns of a top-level member, alias included, named like a standard library
// package: it is read here, but KerML 1.0 §8.2.3.5.4 lets a tool choose either. OpenSysML's own libraries are exempt.
type LibraryRootNamePass struct{}

func (LibraryRootNamePass) Level() PassLevel { return LevelNameResolution }

func (LibraryRootNamePass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	if w9cIsLibraryDocument(ctx, name) {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	var diags []diag.Diagnostic
	seen := map[source.Span]bool{}
	rootScope.ForEachMember(func(sym *symbols.Symbol) bool {
		for _, key := range libraryRootKeys(sym) {
			if seen[key.span] {
				continue
			}
			for _, lib := range ctx.Index.LookupLibrary(key.name) {
				if standardLibraryTier(ctx.Index.LibraryTier(lib)) {
					seen[key.span] = true
					diags = append(diags, diag.Diagnostic{
						Severity: diag.SeverityWarning,
						Span:     key.span,
						Message:  "Root namespace `" + key.name + "` has the name of a standard library package: a name starting with it that no nearer declaration or import answers resolves to " + readDeclaration(ctx, name, key.name, sym) + ", and another tool may resolve it to the library's",
						Code:     "library-root-name",
						Source:   "name-resolution",
					})
					break
				}
			}
		}
		return true
	})
	sort.SliceStable(diags, func(i, j int) bool { return diags[i].Span.Offset < diags[j].Span.Offset })
	return diags
}

// readDeclaration names the loaded declaration a root-level name reads: sym, or the one another
// document registered first, which leaves sym unread.
func readDeclaration(ctx *Context, doc, name string, sym *symbols.Symbol) string {
	for _, read := range ctx.Index.LookupQualified(name) {
		if read == sym || read.DocName == doc {
			break
		}
		if !ctx.Index.IsLibraryDocument(read.DocName) {
			return "the declaration in " + read.DocName + ", not to this one"
		}
	}
	return "this declaration here"
}

// standardLibraryTier reports a tier of the standard library — the Kernel,
// Systems and Domain libraries, and library content of no stated tier — as
// against this implementation's own extension libraries.
func standardLibraryTier(tier symbols.LibraryTier) bool {
	return tier.Library() && tier != symbols.TierOpenSysML
}

// libraryRootKeys is w9cKeysOf plus the alias case w9cIdentOf does not carry:
// other W9C passes share those helpers, whose contract must not move for this.
func libraryRootKeys(sym *symbols.Symbol) []w9cKey {
	if d, ok := sym.Decl.(*ast.Alias); ok {
		var out []w9cKey
		if d.Ident.ShortName != "" {
			out = append(out, w9cKey{name: d.Ident.ShortName, span: d.Ident.ShortNameSpan})
		}
		if d.Ident.Name != "" && d.Ident.Name != d.Ident.ShortName {
			out = append(out, w9cKey{name: d.Ident.Name, span: d.Ident.NameSpan})
		}
		return out
	}
	return w9cKeysOf(sym)
}
