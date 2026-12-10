package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// chainDeclarationRows is the `chains` declaration surface: named and nameless, one link and many,
// a link qualified at each position, in one clause and across clauses (KerML 8.2.3.5.2).
var chainDeclarationRows = []struct {
	name, declaration string
	// links are the features -interchange writes as chainingFeature, each under its owner's name.
	links string
	// readBack is the declaration the -interchange form reads back as.
	readBack string
}{
	{name: "one link", declaration: "feature c chains b;", links: "K::b", readBack: "feature c chains b;"},
	{name: "two links", declaration: "feature c chains b.f;", links: "K::b B::f", readBack: "feature c chains b.f;"},
	{name: "three links", declaration: "feature c chains b.f.a;", links: "K::b B::f F::a", readBack: "feature c chains b.f.a;"},
	{name: "first link qualified", declaration: "feature c chains P::x.a;", links: "P::x F::a", readBack: "feature c chains P::x.a;"},
	{name: "middle link qualified", declaration: "feature c chains b.B::f.a;", links: "K::b B::f F::a", readBack: "feature c chains b.f.a;"},
	{name: "last link qualified", declaration: "feature c chains b.f.F::a;", links: "K::b B::f F::a", readBack: "feature c chains b.f.a;"},
	{name: "every link qualified", declaration: "feature c chains K::b.B::f.F::a;", links: "K::b B::f F::a", readBack: "feature c chains b.f.a;"},
	{name: "later clause", declaration: "feature c chains b chains f.a;", links: "K::b B::f F::a", readBack: "feature c chains b.f.a;"},
	{name: "later clause, last link qualified", declaration: "feature c chains b chains f.F::a;", links: "K::b B::f F::a", readBack: "feature c chains b.f.a;"},
	{name: "later clause, middle link qualified", declaration: "feature c chains b chains f.F::a.z;", links: "K::b B::f F::a G::z", readBack: "feature c chains b.f.a.z;"},
	{name: "three clauses", declaration: "feature c chains b chains f chains a;", links: "K::b B::f F::a", readBack: "feature c chains b.f.a;"},
	{name: "nameless, one link", declaration: "feature chains b;", links: "K::b", readBack: "feature chains b;"},
	{name: "nameless, two links", declaration: "feature chains b.f;", links: "K::b B::f", readBack: "feature chains b.f;"},
	{name: "nameless, last link qualified", declaration: "feature chains b.f.F::a;", links: "K::b B::f F::a", readBack: "feature chains b.f.a;"},
	{name: "nameless, later clause", declaration: "feature chains b chains f.F::a;", links: "K::b B::f F::a", readBack: "feature chains b.f.a;"},
}

// Every `chains` declaration writes its links as FeatureChainings under -interchange and reads back as
// the chain they spell; a nameless one, KerML only, is read as KerML though the form records no grammar.
func TestChainsDeclarationsWriteAndReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, row := range chainDeclarationRows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			src := `package K {
    classifier G { feature z; }
    classifier F { feature a : G; }
    classifier B { feature f : F; }
    feature b : B;
    package P { feature x : F; }
    classifier C {
        feature x;
        ` + row.declaration + `
    }
}
`
			document, err := convert.ConvertWith(
				"c.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true},
			)
			if err != nil {
				t.Fatalf("to the element form: %v", err)
			}
			if got := chainingLinks(t, document); got != row.links {
				t.Errorf("-interchange chains %q, want %q", got, row.links)
			}
			back, err := convert.Convert("c.json", document, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil || !strings.Contains(string(back), row.readBack) {
				t.Errorf("the read-back should state %q, got %v\n%s", row.readBack, err, back)
			}
			// The graph with its source text dropped spells the clause from its links too.
			turtle, err := convert.Convert("c.kerml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			if back, err := convert.Convert("c.ttl", graphAlone(t, turtle, true), convert.FormatTurtle, convert.FormatSysML); err != nil || !strings.Contains(string(back), row.readBack) {
				t.Errorf("the graph alone should read back %q, got %v\n%s", row.readBack, err, back)
			}
			// The default form records the grammar and the text, so it reads every row back as written.
			document, err = convert.Convert("c.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
			if err != nil {
				t.Fatalf("to the default element form: %v", err)
			}
			if back, err := convert.Convert("c.json", document, convert.FormatAPIJSON, convert.FormatSysML); err != nil || !strings.Contains(string(back), row.declaration) {
				t.Errorf("the default form should read back %q, got %v\n%s", row.declaration, err, back)
			}
		})
	}
}

// chainingLinks is the chainingFeature list of the one feature of an element document that states
// one, each link written as its owner's name and its own.
func chainingLinks(t *testing.T, document []byte) string {
	t.Helper()
	type reference struct {
		ID string `json:"@id"`
	}
	var elements []struct {
		reference
		Name            string          `json:"declaredName"`
		ChainingFeature json.RawMessage `json:"chainingFeature"`
		OwningNamespace *reference      `json:"owningNamespace"`
		Chainings       []reference     `json:"ownedFeatureChaining"`
	}
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatalf("the element document: %v", err)
	}
	names, owners := map[string]string{}, map[string]string{}
	for _, element := range elements {
		names[element.ID] = element.Name
		if element.OwningNamespace != nil {
			owners[element.ID] = element.OwningNamespace.ID
		}
	}
	var links []string
	for _, element := range elements {
		if len(element.Chainings) == 0 {
			continue
		}
		if links != nil {
			t.Fatalf("more than one feature of the document owns FeatureChainings")
		}
		var chained []reference
		if err := json.Unmarshal(element.ChainingFeature, &chained); err != nil {
			t.Fatalf("the chainingFeature of %s: %v", element.ID, err)
		}
		for _, link := range chained {
			links = append(links, names[owners[link.ID]]+"::"+names[link.ID])
		}
	}
	return strings.Join(links, " ")
}
