// Package elementids gives queries and renderings the elementId a conversion of
// the model writes for each element, read from the RDF export; a binary links it
// to fill them, and one that does not reports elementId absent.
package elementids

import (
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/elementids"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

func init() {
	queryexec.RegisterElementIDSource(open)
	view.RegisterElementIDSource(openRendered)
	queryexec.RegisterPropertySource(openProperties)
}

// openProperties is the reader GetElementProperties answers from, over the model docs make.
func openProperties(index *symbols.Index, docs []queryexec.ElementIDDocument, text source.Lookup) queryexec.PropertyReader {
	documents := make([]elementids.Document, 0, len(docs))
	for _, doc := range docs {
		documents = append(documents, elementids.Document{File: doc.File, Root: doc.Root, Unreadable: elementids.Unreadable(doc.File, doc.ParseDiags)})
	}
	return elementids.OpenReader(index, documents, elementids.ReaderOptions{SourceText: text, Fallback: index.QualifiedIdentity})
}

// openRendered is the table a rendering of the model docs make reads its element ids from: the
// book a frontend's element lookup reads them back through.
func openRendered(index *symbols.Index, docs []view.ElementIDDocument, text view.SourceText) view.ElementIDs {
	// A resolver and model of the table's own: walking ownership memoizes in them, not in the rendering's.
	resolver := resolve.New(index)
	model := semantics.NewModel(resolver)
	resolver.SetModel(model)
	documents := make([]elementids.Document, 0, len(docs))
	for _, doc := range docs {
		documents = append(documents, elementids.Document{File: doc.File, Root: doc.Root, Unreadable: doc.Unreadable})
	}
	model.SetSourceText(text)
	opened := elementids.Open(new(sync.Mutex), index, resolver, model, documents, nil)
	left := map[string]bool{}
	for _, excluded := range opened.Excluded {
		left[excluded.Document] = true
	}
	return opened.Book.Renderer(func(doc string) bool { return left[doc] })
}

// open reads, from one conversion of docs made on the first read, the
// elementId each element is written with.
func open(docs []queryexec.ElementIDDocument) queryexec.ElementIDReader {
	documents := make([]export.ElementIDDocument, 0, len(docs))
	for _, doc := range docs {
		documents = append(documents, export.ElementIDDocument{File: doc.File, Root: doc.Root, ParseDiags: doc.ParseDiags})
	}
	return export.NewElementIDReader(documents)
}
