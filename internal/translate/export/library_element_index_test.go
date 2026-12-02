package export

import (
	"testing"
)

// The committed index is the bundled library's: it places an id no catalog derives in the
// document whose form writes it, and names the relationship a declaration states by its span.
func TestLibraryElementIndexPlacesTheIDsNoCatalogDerives(t *testing.T) {
	shared := sharedLibraryIndex()
	index := shared.elementIndex()
	if index == nil {
		t.Fatalf("%s is not the index of the bundled library; run `make stdlib-element-ids`", LibraryElementIndexName)
	}
	const subclassification = "a03e9dbc-20d9-5e88-95c4-5dd0831671f1"
	doc, ok := index.document(subclassification)
	if !ok {
		t.Fatalf("the index places no %s", subclassification)
	}
	element, _, known, err := LibraryElementForm(subclassification)
	if err != nil || !known || element.ID != subclassification || element.Metaclass != "Subclassification" {
		t.Fatalf("LibraryElementForm(%s) = %+v, %v, %v", subclassification, element, known, err)
	}
	integer, ok := shared.catalog.ElementNamed("ScalarValues::Integer")
	if !ok || integer.Symbol.DocName != doc {
		t.Errorf("%s is placed in %q, not the document of ScalarValues::Integer", subclassification, doc)
	}
	if _, ok := index.document("00000000-0000-0000-0000-000000000000"); ok {
		t.Error("the index places an id no library document writes")
	}
	if _, ok := index.document("ScalarValues::Integer"); ok {
		t.Error("the index places a qualified name")
	}
}

// An index generated from other files, or absent as in a build without it, names no id of the
// library read: the lookup then answers not found rather than another library's element.
func TestLibraryElementIndexOfAnotherLibraryNamesNothing(t *testing.T) {
	shared := sharedLibraryIndex()
	integer, ok := shared.catalog.ElementNamed("ScalarValues::Integer")
	if !ok {
		t.Fatal("ScalarValues::Integer is not catalogued")
	}
	doc := integer.Symbol.DocName
	published, err := shared.source.Read(doc)
	if err != nil {
		t.Fatal(err)
	}
	other := overriddenLibrarySource{Source: shared.source, doc: doc, text: append([]byte("// edited\n"), published...)}
	const subclassification = "a03e9dbc-20d9-5e88-95c4-5dd0831671f1"
	for name, generated := range map[string][]byte{"another library's": bundledLibraryElementIndex, "no": nil} {
		index := newLibraryIndex(shared.resolver.Index(), other, generated)
		if index.elementIndex() != nil {
			t.Errorf("%s index is read for the edited library", name)
		}
		if _, _, known := index.elementDocument(subclassification); known {
			t.Errorf("with %s index, %s is placed", name, subclassification)
		}
		if got, _, known := index.elementDocument("ScalarValues::Integer"); !known || got != doc {
			t.Errorf("with %s index, ScalarValues::Integer is placed in %q, %v", name, got, known)
		}
	}
	if _, err := decodeLibraryElementIndex([]byte("not an index"), shared.source); err == nil {
		t.Error("bytes that are no index decode")
	}
	if _, err := decodeLibraryElementIndex(bundledLibraryElementIndex[:len(bundledLibraryElementIndex)-1], shared.source); err == nil {
		t.Error("a truncated index decodes")
	}
}
