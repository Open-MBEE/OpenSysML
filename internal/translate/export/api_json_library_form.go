package export

import (
	"context"
	"fmt"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
)

// libraryDocumentForm is the element form of one library document, converted
// once per library index: the library is immutable once loaded, and the whole
// of it is far too large to convert for one element.
type libraryDocumentForm struct {
	once sync.Once
	form *ElementForm
	err  error
}

// LibraryElementForm reads a standard-library element by the id a model's form
// references it under, or by its qualified name: the library document declaring
// it is converted as a model of its own — which gives its elements their
// normative ids, as -stdlib conversion does — and the element is read from that
// form, which is also returned so the element's references can be named. The
// document is the text of the library the shared index was built from, the
// configured one (LibraryPathEnvVar) included. False when no library element
// is known by idOrName.
func LibraryElementForm(idOrName string) (APIJSONElement, *ElementForm, bool, error) {
	return (*Library)(nil).ElementForm(idOrName, false)
}

// ElementForm reads an element from its library document, by qualified name or ID.
func (library *libraryIndex) ElementForm(idOrName string, byName bool) (APIJSONElement, *ElementForm, bool, error) {
	index := library.orShared()
	if byName {
		element, ok := index.catalog.ElementNamed(idOrName)
		if !ok {
			return APIJSONElement{}, nil, false, nil
		}
		return index.elementForm(element.Symbol.DocName, element.ID, true, library)
	}
	doc, id, ok := index.elementDocument(idOrName)
	return index.elementForm(doc, id, ok, library)
}

// LibraryElementFormNamed is LibraryElementForm for a qualified name alone: an id names nothing.
func LibraryElementFormNamed(name string) (APIJSONElement, *ElementForm, bool, error) {
	return (*Library)(nil).ElementForm(name, true)
}

// elementForm reads the element id from the form of the library document doc.
func (index *libraryIndex) elementForm(doc, id string, ok bool, library *Library) (APIJSONElement, *ElementForm, bool, error) {
	if !ok {
		return APIJSONElement{}, nil, false, nil
	}
	var form *ElementForm
	var err error
	if library == nil {
		form, err = index.documentElementForm(doc)
	} else {
		form, err = index.documentElementFormWithLibrary(doc, library)
	}
	if err != nil {
		return APIJSONElement{}, nil, true, err
	}
	element, found := form.ByID(id)
	if !found {
		return APIJSONElement{}, nil, true, fmt.Errorf("library document %s writes no element %s", doc, id)
	}
	return element, form, true, nil
}

// LibraryElementName is the qualified name of the standard-library element whose normative
// id is id, the id a model's form references it under.
func LibraryElementName(id string) (string, bool) {
	return (*Library)(nil).ElementName(id)
}

// ElementName is the qualified name of the library element with the given ID.
func (index *libraryIndex) ElementName(id string) (string, bool) {
	// Only a UUID is a catalogued id, so no other spelling loads the library's catalog.
	if !identity.IsCanonicalID(id) {
		return "", false
	}
	element, ok := index.orShared().catalog.Element(id)
	if !ok {
		return "", false
	}
	return element.FQN, true
}

// elementDocument names the library document declaring the element idOrName
// refers to, and the element's id: a catalogued element by id or qualified
// name, its owning membership, or an unnamed member by minted id.
func (index *libraryIndex) elementDocument(idOrName string) (doc, id string, ok bool) {
	if element, found := index.catalog.Element(idOrName); found {
		return element.Symbol.DocName, element.ID, true
	}
	if element, found := index.catalog.ElementNamed(idOrName); found {
		return element.Symbol.DocName, element.ID, true
	}
	if element, found := index.catalog.OwningMembership(idOrName); found {
		return element.Symbol.DocName, element.OwningMembershipID, true
	}
	if member, found := index.anonymous.Element(idOrName); found && member.Owner != nil {
		return member.Owner.Symbol.DocName, member.ID, true
	}
	if member, found := index.anonymous.OwningMembership(idOrName); found && member.Owner != nil {
		return member.Owner.Symbol.DocName, member.OwningMembershipID, true
	}
	// Every other element a library document's form writes: the generated index names its document.
	if doc, found := index.elementIndex().document(idOrName); found {
		return doc, idOrName, true
	}
	return "", "", false
}

// documentElementForm converts one document of the index's library on first
// use, from the text the index was built from. A library document among a
// model's documents takes the library's own copy's place (analyzeModel), so
// its elements carry the normative ids and resolve the rest of the library as
// that copy does.
func (index *libraryIndex) documentElementForm(doc string) (*ElementForm, error) {
	return index.documentElementFormWithLibrary(doc, nil)
}

func (index *libraryIndex) documentElementFormWithLibrary(doc string, library *Library) (*ElementForm, error) {
	entry, _ := index.forms.LoadOrStore(doc, &libraryDocumentForm{})
	cached := entry.(*libraryDocumentForm)
	cached.once.Do(func() {
		file, root, err := index.parsedDocument(doc)
		if err != nil {
			cached.err = err
			return
		}
		documents := []ModelDocument{{File: file, Root: root}}
		if library == nil {
			cached.form, cached.err = modelElementFormWith(documents, IDUUID)
			return
		}
		graph, err := PrepareModelWithLibrary(documents, library).ElementGraph(context.Background(), nil, IDUUID)
		if err != nil {
			cached.err = err
			return
		}
		cached.form, cached.err = elementFormOfGraphWithLibrary(graph, library)
	})
	return cached.form, cached.err
}
