// Package workspace holds the checks made of a workspace as a whole rather than
// of one document: how the documents it holds fit together, which no document's
// own analysis sees. Each finding is a diagnostic attached to the document it is
// best acted on in, reported once per workspace.
package workspace

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// CodeLibraryDeclaredTwice is the code of the warning that two documents in
// the workspace declare the same library package.
const CodeLibraryDeclaredTwice = "library-declared-twice"

// Source is the Source every finding of this package carries.
const Source = "workspace"

// Finding is one workspace-level diagnostic.
type Finding struct {
	// Document anchors the diagnostic span in a shadowed document. A tree-level
	// finding may also cover packages declared in other shadowed documents.
	Document string
	// Library reports whether Document is a library document (bundled, or
	// loaded from the library path) rather than one of the workspace's own,
	// whose text the workspace does not hold.
	Library bool
	// Used is the other copy of the declaration at the diagnostic span.
	Used string
	// Replaced reports that a loaded package of each name replaces both copies, so neither is read.
	Replaced bool
	// Packages are the duplicated library packages across the two copies, sorted.
	Packages   []string
	Diagnostic diag.Diagnostic
}

// duplicate is one library package declared by more than one document.
type duplicate struct {
	name     string
	used     *symbols.Symbol
	shadowed []*symbols.Symbol // the declarations references do not reach, by document
	replaced bool              // a loaded package of the name replaces these copies: none is read
}

// DuplicateLibraries reports the library packages the index holds more than one
// declaration of. Two documents declaring the same `library package` — two copies
// of the standard library under the workspace folder or the library path, or a
// user library vendored twice — leave every reference to it resolving to one copy
// (the first the index registered) with the other silently unused. The findings
// are grouped by the pair of trees the copies lie in, so two copies of the whole
// standard library are one warning, not one per file.
func DuplicateLibraries(idx *symbols.Index) []Finding {
	return duplicateLibraries(idx, nil, nil)
}

// duplicateLibraries is DuplicateLibraries with the displaced library documents left out and
// each document of standsFor read as a library document, which is what it stands in for.
func duplicateLibraries(idx *symbols.Index, displaced map[string]bool, standsFor map[string]string) []Finding {
	byName, order := repeatedLibraryPackages(idx, displaced, standsFor)
	var dups []duplicate
	for _, name := range order {
		library, loaded := apartFromReplaced(idx, name, byName[name], standsFor)
		for i, syms := range [][]*symbols.Symbol{library, loaded} {
			if len(syms) < 2 {
				continue
			}
			if d := duplicateOf(idx, name, syms, i == 0 && loaded != nil); len(d.shadowed) > 0 {
				dups = append(dups, d)
			}
		}
	}
	return group(idx, dups)
}

// repeatedLibraryPackages gathers the declarations of each root library package name declared
// more than once, and the names in the order their second declaration is met.
func repeatedLibraryPackages(idx *symbols.Index, displaced map[string]bool, standsFor map[string]string) (map[string][]*symbols.Symbol, []string) {
	repeated := repeatedPackages{first: map[string]*symbols.Symbol{}, byName: map[string][]*symbols.Symbol{}}
	for _, doc := range idx.Documents() {
		root := idx.DocumentRoot(doc)
		if root == nil || displaced[doc] {
			continue
		}
		library := idx.IsLibraryDocument(doc) || standsFor[doc] != ""
		root.ForEachMember(func(sym *symbols.Symbol) bool {
			if sym.Named() && sym.Kind == symbols.SymbolPackage && (library || symbols.IsLibraryPackage(sym)) {
				repeated.note(sym)
			}
			return true
		})
	}
	return repeated.byName, repeated.order
}

// repeatedPackages keeps the declarations of each package name declared more than once. Nearly
// every library package is declared once, so only the first declaration of a name is kept until
// a second is met.
type repeatedPackages struct {
	first  map[string]*symbols.Symbol
	byName map[string][]*symbols.Symbol
	order  []string
}

func (r *repeatedPackages) note(sym *symbols.Symbol) {
	if before, seen := r.first[sym.Name]; !seen {
		r.first[sym.Name] = sym
	} else if syms := r.byName[sym.Name]; syms == nil {
		r.order = append(r.order, sym.Name)
		r.byName[sym.Name] = []*symbols.Symbol{before, sym}
	} else {
		r.byName[sym.Name] = append(syms, sym)
	}
}

// duplicateOf is the duplication the declarations syms of name make: the one used, and one
// shadowed declaration for each other document declaring it.
func duplicateOf(idx *symbols.Index, name string, syms []*symbols.Symbol, replaced bool) duplicate {
	used := usedDeclaration(idx, name, syms)
	d := duplicate{name: name, used: used, replaced: replaced}
	seen := map[string]bool{used.DocName: true}
	for _, sym := range syms {
		if !seen[sym.DocName] {
			seen[sym.DocName] = true
			d.shadowed = append(d.shadowed, sym)
		}
	}
	return d
}

// apartFromReplaced splits the library's declarations of name from the loaded ones where a loaded
// document declares the root too: the replacement is the notice's to report, each side's copies are not.
func apartFromReplaced(idx *symbols.Index, name string, syms []*symbols.Symbol, standsFor map[string]string) (library, loadedOnes []*symbols.Symbol) {
	bundled := func(sym *symbols.Symbol) bool {
		return idx.IsLibraryDocument(sym.DocName) && !idx.LibraryDocumentOf(sym.DocName).StandIn && standsFor[sym.DocName] == ""
	}
	loaded := func(sym *symbols.Symbol) bool { return !bundled(sym) }
	if !slices.ContainsFunc(idx.LookupQualified(name), loaded) {
		return syms, nil
	}
	return slices.DeleteFunc(slices.Clone(syms), loaded), slices.DeleteFunc(slices.Clone(syms), bundled)
}

// usedDeclaration is the declaration of name a qualified reference resolves to:
// the first the index registered under the name, the one every lookup by
// qualified name reads first.
func usedDeclaration(idx *symbols.Index, name string, syms []*symbols.Symbol) *symbols.Symbol {
	for _, sym := range idx.LookupQualified(name) {
		for _, s := range syms {
			if s == sym {
				return sym
			}
		}
	}
	return syms[0]
}

// treePair names the two trees a duplication lies in: what is left of each
// document's path once the path the copies share is stripped.
type treePair struct {
	used, shadowed string
	replaced       bool // the copies a loaded package replaces are a finding of their own
}

// grouped is one finding in the making: the duplicated packages of one tree pair.
type grouped struct {
	pair     treePair
	names    []string
	used     string          // the used declaration's document, paired with shadowed
	shadowed *symbols.Symbol // the shadowed declaration the finding is attached to
}

// group folds the duplicates into one finding per pair of trees.
func group(idx *symbols.Index, dups []duplicate) []Finding {
	groups := map[treePair]*grouped{}
	var order []treePair
	for _, d := range dups {
		for _, sh := range d.shadowed {
			pair := treesOf(d.used.DocName, sh.DocName)
			pair.replaced = d.replaced
			g := groups[pair]
			if g == nil {
				g = &grouped{pair: pair, used: d.used.DocName, shadowed: sh}
				groups[pair] = g
				order = append(order, pair)
			}
			g.names = append(g.names, d.name)
			if sh.DocName < g.shadowed.DocName {
				g.shadowed, g.used = sh, d.used.DocName
			}
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := groups[order[i]], groups[order[j]]
		if a.shadowed.DocName != b.shadowed.DocName {
			return a.shadowed.DocName < b.shadowed.DocName
		}
		return a.used < b.used
	})
	out := make([]Finding, 0, len(order))
	for _, pair := range order {
		g := groups[pair]
		sort.Strings(g.names)
		span := g.shadowed.NameSpan
		if span.Len == 0 {
			span = g.shadowed.DeclSpan
		}
		out = append(out, Finding{
			Document: g.shadowed.DocName,
			Library:  idx.IsLibraryDocument(g.shadowed.DocName),
			Used:     g.used,
			Replaced: pair.replaced,
			Packages: g.names,
			Diagnostic: diag.Diagnostic{
				Severity: diag.SeverityWarning,
				Span:     span,
				Message:  message(g),
				Code:     CodeLibraryDeclaredTwice,
				Source:   Source,
			},
		})
	}
	return out
}

// treesOf strips the path the two documents share from their ends, keeping the
// outermost directory they share: two copies of one library tree differ only in
// where the tree lies, and that tree is named by its own directory.
func treesOf(used, shadowed string) treePair {
	a := strings.Split(path.Clean(used), "/")
	b := strings.Split(path.Clean(shadowed), "/")
	n := 0
	for n < len(a) && n < len(b) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	if n > 1 {
		n-- // the file's own name is shared; keep the directory above the shared path
	}
	return treePair{used: strings.Join(a[:len(a)-n], "/"), shadowed: strings.Join(b[:len(b)-n], "/")}
}

// message words the finding: what is declared twice, where both copies lie and
// which one references resolve to, or that a loaded package replaces both.
func message(g *grouped) string {
	if g.pair.replaced {
		if len(g.names) == 1 {
			return fmt.Sprintf("library package %s is declared both here and in %s; a loaded package %s replaces both, and neither is read",
				g.names[0], g.used, g.names[0])
		}
		return fmt.Sprintf("%s declared both under %s and under %s; loaded packages of those names replace them, and neither copy is read; remove one copy of every duplicate package to clear this warning",
			packagesPhrase(g.names), treeName(g.pair.shadowed), treeName(g.pair.used))
	}
	if len(g.names) == 1 {
		return fmt.Sprintf("library package %s is declared both here and in %s; references resolve to the declaration in %s, and this one is unused",
			g.names[0], g.used, g.used)
	}
	usedAt, shadowedAt := treeName(g.pair.used), treeName(g.pair.shadowed)
	return fmt.Sprintf("%s declared both under %s and under %s; references resolve to the declarations under %s, and the ones under %s are unused; remove every unused duplicate package to clear this warning",
		packagesPhrase(g.names), shadowedAt, usedAt, usedAt, shadowedAt)
}

// treeName names a tree; the empty one is the library tree the index was loaded from.
func treeName(tree string) string {
	if tree == "" {
		return "the loaded standard library"
	}
	return tree
}

// packagesPhrase names the duplicated packages, the first few by name.
func packagesPhrase(names []string) string {
	const shown = 3
	if len(names) <= shown {
		return fmt.Sprintf("library packages %s are", strings.Join(names, ", "))
	}
	return fmt.Sprintf("%d library packages (%s, …) are", len(names), strings.Join(names[:shown], ", "))
}
