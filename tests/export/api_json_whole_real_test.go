package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// JSON has one number type, so a server that keeps the API's own properties
// alone hands a real stated as 899.0 back as 899: it is read as the real its
// property takes, and an integer property's 899 stays an integer.
func TestReadAPIJSONWholeNumberOfARealProperty(t *testing.T) {
	t.Parallel()
	graph, err := export.ReadAPIJSON([]byte(`[
		{"@type": "LiteralRational", "@id": "real", "value": 899},
		{"@type": "LiteralRational", "@id": "negative", "value": -3},
		{"@type": "LiteralInteger", "@id": "integer", "value": 899}
	]`))
	if err != nil {
		t.Fatalf("ReadAPIJSON: %v", err)
	}
	for id, want := range map[string]rdf.Term{
		"real":     rdf.TypedLiteral("899", rdf.XSD+"decimal"),
		"negative": rdf.TypedLiteral("-3", rdf.XSD+"decimal"),
		"integer":  rdf.TypedLiteral("899", rdf.XSD+"integer"),
	} {
		if !graph.Has(rdf.Triple{Subject: rdf.IRI(rdf.Expression + id), Predicate: rdf.SysMLTerm("value"), Object: want}) {
			t.Errorf("%s: value is not %v in %v", id, want, graph.Triples())
		}
	}
}

func TestAPIJSONWithoutSysxKeepsAWholeReal(t *testing.T) {
	t.Parallel()
	const model = `package Mission {
    part def Rover {
        attribute mass : ScalarValues::Real = 899.0;
        attribute wheels : ScalarValues::Integer = 6;
    }
}
`
	document, err := convert.Convert("model.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("write api-json: %v", err)
	}
	plain := apiJSONWithoutSysx(t, document)
	if strings.Contains(string(plain), "899.0") {
		t.Fatalf("the document still states the real's text, so the read below proves nothing: %s", plain)
	}
	text, err := convert.Convert("model.json", plain, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("read api-json without sysx: %v", err)
	}
	for _, want := range []string{"attribute mass : ScalarValues::Real = 899.0;", "attribute wheels : ScalarValues::Integer = 6;"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("the model read back lacks %q:\n%s", want, text)
		}
	}
}
