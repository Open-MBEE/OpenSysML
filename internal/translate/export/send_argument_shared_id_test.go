package export

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Sends of two documents that declare the same element id keep their own argument parameters: each is the
// unnamed member the conversion mints off its own send's qualified name.
func TestSendsSharingAnElementIDAcrossDocumentsKeepTheirOwnArguments(t *testing.T) {
	var documents []ModelDocument
	for _, name := range []string{"A", "B"} {
		sf := source.New(name+".sysml", []byte(`package `+name+` {
    private import IdentityMetadata::*;
    part def M {
        port p;
    }
    part m : M {
        action a {
            action s send 1 via p {
                @ElementId { id = "11111111-1111-4111-8111-111111111111"; }
            }
        }
    }
}
`))
		documents = append(documents, ModelDocument{File: sf, Root: parser.New(sf).ParseFile()})
	}
	res, encoders, err := modelEncodersOf(documents, IDQualifiedName)
	if err != nil {
		t.Fatal(err)
	}
	model := encoders[0].ids.model
	ids := NewSymbolIDs(recordedElementIDs(res, encoders), res, model)
	got := map[string]string{}
	for _, sym := range ids.Reachable() {
		if sym.Expr == nil || sym.Expr.Role != symbols.ExpressionPayload || sym.Expr.Index != 0 {
			continue
		}
		if id, ok := ids.Of(sym); ok {
			got[sym.DocName] = id
		}
	}
	for doc, want := range map[string]string{"A.sysml": "A__m__a__s___400", "B.sysml": "B__m__a__s___400"} {
		if got[doc] != want {
			t.Errorf("%s: the send's payload parameter is %q, the conversion writes %q", doc, got[doc], want)
		}
	}
}
