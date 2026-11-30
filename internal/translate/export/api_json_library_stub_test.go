package export

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// A kept usage stub states isReference as the negation of its isComposite, stated or defaulted.
func TestInterchangeLibraryStubDerivesIsReference(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		composite any
		reference bool
	}{{"unstated", nil, true}, {"referential", false, true}, {"composite", true, false}} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			element := apiJSONObject{{key: pQualifiedName, value: "Lib::u"}}
			if test.composite != nil {
				element = append(element, apiJSONMember{key: "isComposite", value: test.composite})
			}
			stub := interchangeLibraryStub(rdf.SysML+"AttributeUsage", element)
			if got := apiJSONMemberValue(stub, "isReference"); got != test.reference {
				t.Errorf("isReference = %v, want %t", got, test.reference)
			}
			if got, want := apiJSONMemberValue(stub, "isComposite"), !test.reference; got != want {
				t.Errorf("isComposite = %v, want %t", got, want)
			}
		})
	}
}
