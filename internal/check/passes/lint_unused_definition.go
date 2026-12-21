package passes

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// CodeUnusedDefinition marks a named definition no name written in any
// workspace document reaches.
const CodeUnusedDefinition = "unused-definition"

// UnusedDefinitionPass warns of a named definition that no name written in the
// workspace, outside its own declaration, reaches.
type UnusedDefinitionPass struct{}

// Level reports the name-resolution level: what the written names reach is
// all it reads.
func (UnusedDefinitionPass) Level() PassLevel { return LevelNameResolution }

func (UnusedDefinitionPass) ElementScoped() { /* marker: per-element gating */ }

// Run checks the definitions of one workspace document.
func (UnusedDefinitionPass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || !ctx.Options.UnusedDefinitions || ctx.Index == nil || root == nil || ctx.Index.IsLibraryDocument(name) {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	union := usedDefinitionUnionOf(ctx)
	var local map[definitionName]bool
	if !ctx.Gathers().Has(name) {
		local = gatherUsedDefinitions(ctx, rootScope)
	}
	var diags []diag.Diagnostic
	for _, sym := range kit.Symbols(ctx, rootScope) {
		noun, ok := typeNoun(ctx, sym)
		if !ok || ctx.DownstreamAnchoredIn(sym.DeclSpan) {
			continue
		}
		ref, ok := definitionRef(ctx.Index, sym)
		if !ok {
			continue
		}
		ctx.Resolver().ReadName(usedDefinitionName(ref))
		if union.used.Has(ref) || local[ref] {
			continue
		}
		diags = append(diags, diag.Diagnostic{
			Severity: diag.SeverityWarning,
			Span:     sym.NameSpan,
			Message: fmt.Sprintf("%s %s is named nowhere in the workspace: nothing is typed by it, specializes it or imports it; use it or remove it",
				noun, sym.Name),
			Code:   CodeUnusedDefinition,
			Source: lintSource,
		})
	}
	return diags
}

// declaresType reports a named definition, or a KerML classifier, which the
// parser records as a usage.
func declaresType(ctx *Context, sym *symbols.Symbol) bool {
	return isDefinition(sym) || sym != nil && sym.Named() && ctx.Model().DeclaresKerMLClassifier(sym)
}

// typeNoun is how a message calls the type sym declares in a document read
// here: its keywords as written. False when sym declares none.
func typeNoun(ctx *Context, sym *symbols.Symbol) (string, bool) {
	if !declaresType(ctx, sym) {
		return "", false
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return definitionNoun(d), true
	case *ast.Usage:
		return d.Keyword, true
	}
	return "", false
}

// definitionName names a definition by its qualified name and document.
type definitionName struct{ doc, fqn string }

// definitionRef names the definition sym, false when its qualified name does
// not tell it from every other declaration of its document.
func definitionRef(idx *symbols.Index, sym *symbols.Symbol) (definitionName, bool) {
	ref, ok := idx.RefTo(sym)
	if !ok || len(ref.Path) > 0 {
		return definitionName{}, false
	}
	return definitionName{doc: ref.Doc, fqn: ref.FQN}, true
}

// gatherUsedDefinitions returns the workspace definitions the names written under
// root reach, a name inside the definition's own declaration aside.
func gatherUsedDefinitions(ctx *Context, root *symbols.Scope) map[definitionName]bool {
	used := map[definitionName]bool{}
	tree, ok := root.Node().(*ast.RootNamespace)
	if !ok {
		return used
	}
	// Each name is read off a copy of its node: a resolution the gather's frame
	// left on the written node would not go when the document's analysis does.
	var refs []resolve.Reference
	copies := map[ast.Node]bool{}
	for _, ref := range resolve.References(tree, root) {
		if ref.QN == nil || len(ref.QN.Parts) == 0 {
			continue
		}
		qn := *ref.QN
		if chainMember(ref) {
			// A chain's member names a feature of its operand; a definition is
			// named by its qualifier alone, which reads outward (KerML 7.2.5).
			if len(qn.Parts) == 1 {
				continue
			}
			qn.Parts = qn.Parts[:len(qn.Parts)-1]
			ref = resolve.Reference{Scope: ref.Scope, QN: ref.QN}
		}
		copies[&qn] = true
		refs = append(refs, ref.Spelled(&qn))
	}
	r := ctx.Resolver()
	r.Scratch(copies, func() {
		for _, ref := range refs {
			reading := r.ProbeReading(ref)
			for i, part := range ref.QN.Parts {
				sym, ok := reading.Part(i)
				if !ok || !declaresType(ctx, sym) || ctx.Index.IsLibraryDocument(sym.DocName) {
					continue
				}
				if sym.DocName == ref.Scope.DocName() && sym.DeclSpan.Contains(part.Span) {
					continue
				}
				if named, ok := definitionRef(ctx.Index, sym); ok {
					used[named] = true
				}
			}
		}
	})
	return used
}

// chainMember reports a name written after the one its feature chain opens with.
func chainMember(ref resolve.Reference) bool {
	if ref.Head != nil && ref.Head.Member != nil {
		return ref.Head.Lead != ref.QN
	}
	return ref.Chain != nil
}

// usedDefinitionUnion is the definitions every workspace document names,
// counted per document, as signalUnion is.
type usedDefinitionUnion struct {
	perDoc map[string]map[definitionName]bool
	used   kit.CountSet[definitionName]
}

const usedDefinitionPrefix = "\x00used-definitions/"

func usedDefinitionName(ref definitionName) string {
	return usedDefinitionPrefix + ref.doc + "\x00" + ref.fqn
}

// usedDefinitionUnionOf returns the workspace-wide union of named definitions.
func usedDefinitionUnionOf(ctx *Context) *usedDefinitionUnion {
	return ctx.Gathers().UnionOf(ctx, "used-definitions", func() kit.Regatherer {
		return &usedDefinitionUnion{perDoc: map[string]map[definitionName]bool{}, used: kit.CountSet[definitionName]{}}
	}).(*usedDefinitionUnion)
}

// ReuseDocument adds a frozen document's names to this model's own counts.
func (u *usedDefinitionUnion) ReuseDocument(base kit.Regatherer, doc string) bool {
	names, ok := base.(*usedDefinitionUnion).perDoc[doc]
	if ok {
		kit.Move(u.used, nil, names, usedDefinitionName, nil)
		u.perDoc[doc] = names
	}
	return ok
}

// Regather replaces doc's named definitions with a fresh gather — none when
// doc is no workspace document — naming what the union now answers differently.
func (u *usedDefinitionUnion) Regather(ctx *Context, g *Gathers, doc string, changed map[string]bool) {
	old := u.perDoc[doc]
	var cur map[definitionName]bool
	if g.Gathered(doc) {
		cur = map[definitionName]bool{}
		g.Gather(ctx, doc, func(root *symbols.Scope) {
			maps.Copy(cur, gatherUsedDefinitions(ctx, root))
			// A recorded document's body is gone; its record kept what it named.
			if rec := ctx.Index.Gathered(doc); rec != nil {
				for _, ref := range rec.UsedDefinitions {
					cur[definitionName{doc: ref.Doc, fqn: ref.FQN}] = true
				}
			}
		})
	}
	kit.Move(u.used, old, cur, usedDefinitionName, changed)
	if cur == nil {
		delete(u.perDoc, doc)
	} else {
		u.perDoc[doc] = cur
	}
}

// Contributors implements kit.ContributorNamer: the documents naming the definition name stands for.
func (u *usedDefinitionUnion) Contributors(name string) ([]string, bool) {
	rest, ok := strings.CutPrefix(name, usedDefinitionPrefix)
	if !ok {
		return nil, false
	}
	doc, fqn, _ := strings.Cut(rest, "\x00")
	ref := definitionName{doc: doc, fqn: fqn}
	var out []string
	for doc, used := range u.perDoc {
		if used[ref] {
			out = append(out, doc)
		}
	}
	return out, true
}

// usedDefinitionRefs lists what gatherUsedDefinitions gathered, in a stable order.
func usedDefinitionRefs(used map[definitionName]bool) []symbols.ElementRef {
	names := slices.SortedFunc(maps.Keys(used), func(a, b definitionName) int {
		return strings.Compare(usedDefinitionName(a), usedDefinitionName(b))
	})
	var out []symbols.ElementRef
	for _, name := range names {
		out = append(out, symbols.ElementRef{FQN: name.fqn, Doc: name.doc})
	}
	return out
}
