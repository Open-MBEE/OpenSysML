package metaops

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// TestEveryDeclaredOperationHasABody pins that no operation of the metamodel is left without an evaluation,
// and that every body belongs to an operation the defining metaclass or an ancestor declares.
func TestEveryDeclaredOperationHasABody(t *testing.T) {
	for _, operation := range ontology.Operations() {
		found := false
		for _, body := range implementations[operation.Name] {
			found = found || ontology.IsAncestorOrSelf(operation.DefiningClass, body.class)
		}
		if !found {
			t.Errorf("%s has no body for its defining metaclass", operation.QualifiedName())
		}
	}
	for name, bodies := range implementations {
		for _, body := range bodies {
			if _, ok := ontology.OperationOf(body.class, name); !ok {
				t.Errorf("%s::%s is a body of no declared operation", body.class, name)
			}
		}
	}
}
