package export

import (
	"fmt"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// NormativeSubject reports whether id is the id the norm fixes for the subject a
// graph names qualifiedName: the library element the encoder writes under that
// name, or its owning membership, which names nothing. A user element that
// carries a library uuid is not the library element, so its id stays its own.
func NormativeSubject(id, qualifiedName string) bool {
	return normativeSubject(id, qualifiedName, nil)
}

func normativeSubject(id, qualifiedName string, library *Library) bool {
	catalog := identity.LibraryCatalog(library.base())
	el, ok := catalog.Element(id)
	if !ok {
		return anonymousSubject(id, qualifiedName, library)
	}
	if el.FQN == qualifiedName {
		return true
	}
	written, err := writtenLibraryName(el.Symbol.DocName, el.ID, library)
	return err == nil && written == qualifiedName
}

// anonymousSubject reports whether id is a library owning membership's, which names
// nothing, or an unnamed library member's, which the graph names under its catalogued
// owner by its position (`Owner::@3`) or its effective name, or not at all.
func anonymousSubject(id, qualifiedName string, library *Library) bool {
	index := library.orShared()
	if _, om := index.catalog.OwningMembership(id); om {
		return qualifiedName == ""
	}
	if _, ok := index.anonymous.OwningMembership(id); ok {
		return qualifiedName == ""
	}
	member, ok := index.anonymous.Element(id)
	if !ok {
		return false
	}
	if qualifiedName == "" {
		return true
	}
	written, err := writtenLibraryName(member.Symbol.DocName, id, library)
	return err == nil && written == qualifiedName
}

// libraryDocument is the bundled library document a graph is a version of: the
// one declaring every root, each a top-level package the norm names and ids as
// the graph does. A graph rooted anywhere else — in a nested library element,
// or in several documents — is none, and is read beside the library.
func libraryDocument(roots []*element, library *Library) string {
	var read []identity.LibraryRoot
	for _, root := range roots {
		read = append(read, identity.LibraryRoot{QName: root.qname, ID: root.elementID, Pkg: root.metaclass == mPackage || root.metaclass == mLibraryPackage})
	}
	return identity.LibraryCatalog(library.base()).DocumentRootedAt(read)
}

// documentLibrary is the bundled library document a parsed file is a version of,
// read over the library alone in the language it was parsed as (see identity.LibraryVersion).
func documentLibrary(file *source.SourceFile, root *ast.RootNamespace) string {
	return documentLibraryOver(file, root, libs.SharedBase())
}

func documentLibraryOver(file *source.SourceFile, root *ast.RootNamespace, base *symbols.Index) string {
	idx := symbols.NewOverlay(base)
	if !identity.LibraryNamesEveryRoot(idx, root) {
		return ""
	}
	name := file.Name()
	idx.AddDocumentWithKind(name, root, file.Kind())
	res := resolve.New(idx)
	model := semantics.NewModel(res)
	res.SetModel(model)
	return identity.LibraryVersion(model, res, name)
}

// libraryGraphNames memoizes, per bundled library document, the qualified name
// the encoder writes for each element the norm fixes an id for, keyed by that id.
var libraryGraphNames sync.Map // document name → map[string]string, or error

// writtenLibraryName is the qualified name the encoder writes the element of a
// bundled library document with the fixed id under: a declared or effective name, or `Owner::@n`.
func writtenLibraryName(doc, id string, library *Library) (string, error) {
	var cached any
	if library == nil {
		var ok bool
		cached, ok = libraryGraphNames.Load(doc)
		if !ok {
			cached, _ = libraryGraphNames.LoadOrStore(doc, encodeLibraryNames(doc, nil))
		}
	} else {
		cached = encodeLibraryNames(doc, library)
	}
	switch names := cached.(type) {
	case map[string]string:
		if name, ok := names[id]; ok {
			return name, nil
		}
		return "", fmt.Errorf("library element %s is not written by %s", id, doc)
	case error:
		return "", names
	}
	return "", fmt.Errorf("library document %s: unexpected cache entry %T", doc, cached)
}

// encodeLibraryNames runs the encoder's naming over one bundled library
// document, so the names it answers with are the ones it writes.
func encodeLibraryNames(doc string, library *Library) any {
	src := libs.BundledSource()
	if library != nil {
		src = library.source
	}
	data, err := src.Read(doc)
	if err != nil {
		return err
	}
	file := source.New(doc, data)
	p := parser.New(file)
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		lines := file.Lines()
		messages := make([]string, 0, len(p.Diagnostics))
		for _, diag := range p.Diagnostics {
			pos := lines.PosAt(diag.Span.Offset)
			messages = append(messages, fmt.Sprintf("%d:%d: %s", pos.Line, pos.Col, diag.Message))
		}
		return fmt.Errorf("%s: %d syntax error(s):\n  %s", doc, len(messages), strings.Join(messages, "\n  "))
	}
	e, err := newEncoderWithLibrary(file, root, doc, IDQualifiedName, library)
	if err != nil {
		return err
	}
	names := make(map[string]string)
	for node, el := range e.ids.byNode {
		if !el.source.Fixed() {
			continue
		}
		if fqn, ok := e.names.FQN[node]; ok {
			names[el.id] = fqn
		}
	}
	return names
}
