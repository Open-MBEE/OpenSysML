package elementids

import (
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// Document is one document of the model a book addresses, as it was parsed.
type Document struct {
	File *source.SourceFile
	Root *ast.RootNamespace
	// Unreadable is why the parser could not read the document whole, nil when it could.
	Unreadable error
}

// Unreadable is the reason a document parsed with diags could not be read whole, nil when it was.
func Unreadable(file *source.SourceFile, diags []parser.Diagnostic) error {
	if file == nil {
		return nil
	}
	if syntax := convert.SyntaxErrorOf(file.Name(), file, diags); syntax != nil {
		return syntax
	}
	return nil
}

// Model is a book with what it was made over.
type Model struct {
	Book      *Book
	Structure *metamodel.SymbolStructure
	// IDs spells the elements as the element form writes them, nil when the form refuses the model whole (Refusal).
	IDs     *export.SymbolIDs
	Refusal error
	// Excluded are the documents the model is read without, in document order: one the parser could not
	// read whole, one whose ids cannot be minted or an earlier document declares.
	Excluded []export.ExcludedDocument
}

// Open makes the book of the model documents make, resolved by resolver into sem, whose reads mu
// guards; a document without a tree is not addressed. It walks the model's ownership once, so it is
// called before anything shares sem.
func Open(mu sync.Locker, index *symbols.Index, resolver *resolve.Resolver, sem *semantics.Model, documents []Document, fallback func(*symbols.Symbol) string) *Model {
	return open(mu, index, resolver, sem, documents, fallback, nil)
}

func open(mu sync.Locker, index *symbols.Index, resolver *resolve.Resolver, sem *semantics.Model, documents []Document, fallback func(*symbols.Symbol) string, library *export.Library) *Model {
	model := &Model{Structure: metamodel.NewSymbolStructure(resolver, sem)}
	unreadable := map[string]error{}
	written := make([]export.ModelDocument, 0, len(documents))
	for _, doc := range documents {
		if doc.File == nil || doc.Root == nil {
			continue
		}
		if doc.Unreadable != nil {
			unreadable[doc.File.Name()] = doc.Unreadable
		}
		written = append(written, export.ModelDocument{File: doc.File, Root: doc.Root})
	}
	if len(written) > 0 {
		ids, excluded, err := export.ReadableElementIDsWithLibrary(written, unreadable, library)
		if model.Refusal = err; err == nil {
			model.Excluded = excluded
			model.IDs = export.NewSymbolIDs(ids, resolver, sem)
			model.Structure.SetIdentities(model.IDs.Of)
			// The ownership walk reads the semantic model, which memoizes without locking.
			model.IDs.Reachable()
		}
	}
	model.Book = New(mu, index, sem, model.Structure, model.IDs, fallback)
	model.Book.librarySnapshot = library
	return model
}
