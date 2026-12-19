package export

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
)

// LibraryElementName answers only a canonical UUID from the catalog, so every
// catalogued id must be spelled as one, and a name must be answered as no id.
func TestLibraryElementNameReadsEveryCataloguedID(t *testing.T) {
	elements := sharedLibraryIndex().catalog.Elements()
	if len(elements) == 0 {
		t.Fatal("the library catalog is empty")
	}
	for _, element := range elements {
		if !identity.IsCanonicalID(element.ID) {
			t.Fatalf("%s is catalogued under %q, which is no canonical UUID", element.FQN, element.ID)
		}
		if _, ok := LibraryElementName(element.ID); !ok {
			t.Fatalf("LibraryElementName(%q) does not name %s", element.ID, element.FQN)
		}
	}
	for _, id := range []string{"", "Parts::Part", "Demo::Controller::@1"} {
		if name, ok := LibraryElementName(id); ok {
			t.Errorf("LibraryElementName(%q) = %q, want no element", id, name)
		}
	}
}
