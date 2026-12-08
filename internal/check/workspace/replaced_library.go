package workspace

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// CodeLibraryReplaced is the code of the notice that a root package of a
// workspace document takes the place of a library package of its name.
const CodeLibraryReplaced = "library-replaced"

// TextComparison is how the text of a replacing document compares with the
// library document's it replaces.
type TextComparison int

const (
	// TextUnknown is the comparison of a document whose text digest is not held.
	TextUnknown TextComparison = iota
	TextIdentical
	TextDiffers
)

// CompareDigests compares two text digests (see symbols.TextDigest); unknown when either is empty.
func CompareDigests(replacing, library string) TextComparison {
	switch {
	case replacing == "" || library == "":
		return TextUnknown
	case replacing == library:
		return TextIdentical
	}
	return TextDiffers
}

// Findings reports everything this package checks of the index: the library packages declared
// twice, then the ones a workspace document replaces. digest is a workspace document's text digest.
func Findings(idx *symbols.Index, digest func(doc string) string) []Finding {
	return FindingsStoodIn(idx, digest, nil)
}

// FindingsStoodIn is Findings of an index that still holds the library documents some of its own
// stand in for: standsFor names, by such a document, the library document it is a version of.
// Each is reported as replacing that document, which is read as though the index did not hold it,
// so what is reported is what an index the stand-ins displaced those documents from reports.
func FindingsStoodIn(idx *symbols.Index, digest func(doc string) string, standsFor map[string]string) []Finding {
	displaced := make(map[string]bool, len(standsFor))
	for _, library := range standsFor {
		displaced[library] = true
	}
	return append(duplicateLibraries(idx, displaced), replacedLibraries(idx, digest, standsFor, displaced)...)
}

// ReplacedLibraries reports each root package of a workspace document that a library document of
// the index declares too: names resolve to the workspace's, so the library's is not exercised.
func ReplacedLibraries(idx *symbols.Index, digest func(doc string) string) []Finding {
	return replacedLibraries(idx, digest, nil, nil)
}

// replacedLibraries is ReplacedLibraries with the documents of standsFor read as stand-ins for
// the displaced library documents they name, which replace nothing else.
func replacedLibraries(idx *symbols.Index, digest func(doc string) string, standsFor map[string]string, displaced map[string]bool) []Finding {
	var out []Finding
	for _, doc := range idx.Documents() {
		root := idx.DocumentRoot(doc)
		if root == nil || idx.IsLibraryDocument(doc) {
			continue
		}
		stoodFor := standsFor[doc]
		root.ForEachMember(func(sym *symbols.Symbol) bool {
			if !sym.Named() || sym.Kind != symbols.SymbolPackage {
				return true
			}
			if stoodFor != "" {
				same := CompareDigests(digest(doc), idx.LibraryDocumentOf(stoodFor).Digest)
				out = append(out, Replacement(sym, stoodFor, same))
				return true
			}
			for _, library := range idx.LookupLibrary(sym.Name) {
				record := idx.LibraryDocumentOf(library.DocName)
				// A stand-in is a loaded declaration: a name is ambiguous between it and this one.
				if library.Kind == symbols.SymbolPackage && idx.IsLibraryDocument(library.DocName) && !record.StandIn && !displaced[library.DocName] {
					same := CompareDigests(digest(doc), record.Digest)
					out = append(out, Replacement(sym, library.DocName, same))
					break
				}
			}
			return true
		})
	}
	return out
}

// Replacement is the notice that the root package sym takes the place of the
// one the library document declares, whose text compares as same with its own.
func Replacement(sym *symbols.Symbol, library string, same TextComparison) Finding {
	span := sym.NameSpan
	if span.Len == 0 {
		span = sym.DeclSpan
	}
	message := fmt.Sprintf("package %s replaces the library package %s of %s: names resolve to the loaded package, and the library's is not read",
		sym.Name, sym.Name, library)
	switch same {
	case TextIdentical:
		message += "; the text of this file is identical to that file's"
	case TextDiffers:
		message += "; the text of this file differs from that file's"
	}
	return Finding{
		Document: sym.DocName,
		Used:     sym.DocName,
		Packages: []string{sym.Name},
		Diagnostic: diag.Diagnostic{
			Severity: diag.SeverityInfo,
			Span:     span,
			Message:  message,
			Code:     CodeLibraryReplaced,
			Source:   Source,
		},
	}
}
