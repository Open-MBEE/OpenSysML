package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A KerML feature's `chains a.b` clause reads back from the element form with and without
// -interchange, where its FeatureChainings are all that states it, and from the graph alone.
func TestChainsClauseReadsBackFromTheElementForm(t *testing.T) {
	t.Parallel()
	const src = `package K {
    classifier A {
        feature inner;
        feature a2 { feature leaf; }
        feature chained chains a2.leaf;
    }
    feature free : A;
    feature freeChain chains free.inner;
}
`
	wants := []string{"chained chains a2.leaf;", "freeChain chains free.inner;"}
	turtle, err := convert.Convert("c.kerml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	forms := map[string]func() ([]byte, error){
		"turtle": func() ([]byte, error) {
			return convert.Convert("c.ttl", graphAlone(t, turtle, true), convert.FormatTurtle, convert.FormatSysML)
		},
	}
	for name, options := range map[string]convert.Options{
		"default":     {},
		"interchange": {Interchange: true},
	} {
		forms[name] = func() ([]byte, error) {
			document, err := convert.ConvertWith("c.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				return nil, err
			}
			if got := strings.Count(string(document), `"@type": "FeatureChaining"`); got != 4 {
				t.Errorf("the element document holds %d FeatureChaining elements, want the 4 links of the two chains", got)
			}
			return convert.Convert("c.json", document, convert.FormatAPIJSON, convert.FormatSysML)
		}
	}
	for name, readBack := range forms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			back, err := readBack()
			if err != nil {
				t.Fatalf("read back: %v", err)
			}
			for _, want := range wants {
				if !strings.Contains(string(back), want) {
					t.Errorf("the notation read back should state %q\n%s", want, back)
				}
			}
		})
	}
}

// A `chains` clause naming a feature the model does not declare has no element for -interchange
// to refer to, so its read-back is refused rather than written without the clause.
func TestChainsClauseOfAnUndeclaredFeatureIsRefusedFromInterchange(t *testing.T) {
	t.Parallel()
	const src = "package K {\n    feature freeChain chains nowhere.inner;\n}\n"
	document, err := convert.ConvertWith(
		"c.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true},
	)
	if err != nil {
		t.Fatalf("to the element form: %v", err)
	}
	back, err := convert.Convert("c.json", document, convert.FormatAPIJSON, convert.FormatSysML)
	if err == nil {
		t.Fatalf("the read-back should be refused, got\n%s", back)
	}
	for _, want := range []string{"cannot convert the FeatureChaining", "it states no chainingFeature"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal should state %q, got %v", want, err)
		}
	}
}

// A later `chains` clause opens in the feature the one before it chains last (KerML 8.2.3.5.2),
// so `chains b chains f.a` links B::f, not the sibling f, and reads back as the chain b.f.a.
func TestLaterChainsClauseLinksAMemberOfThePreviousChainingFeature(t *testing.T) {
	t.Parallel()
	const src = `package K {
    classifier F { feature a; }
    feature f : F;
    classifier B { feature f : F; }
    feature b : B;
    feature bfa chains b chains f.a;
}
`
	document, err := convert.ConvertWith(
		"c.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true},
	)
	if err != nil {
		t.Fatalf("to the element form: %v", err)
	}
	var elements []struct {
		ID                   string          `json:"@id"`
		Type                 string          `json:"@type"`
		Name                 string          `json:"declaredName"`
		ChainingFeature      json.RawMessage `json:"chainingFeature"`
		OwningRelatedElement *struct {
			ID string `json:"@id"`
		} `json:"owningRelatedElement"`
		OwningNamespace *struct {
			ID string `json:"@id"`
		} `json:"owningNamespace"`
	}
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatalf("the element document: %v", err)
	}
	ids, names, owners := map[string]string{}, map[string]string{}, map[string]string{}
	for _, element := range elements {
		if element.Name != "" {
			ids[element.Name] = element.ID
			names[element.ID] = element.Name
		}
		if element.OwningNamespace != nil {
			owners[element.ID] = element.OwningNamespace.ID
		}
	}
	var links []string
	for _, element := range elements {
		if element.Type != "FeatureChaining" || element.OwningRelatedElement == nil || element.OwningRelatedElement.ID != ids["bfa"] {
			continue
		}
		var link struct {
			ID string `json:"@id"`
		}
		if err := json.Unmarshal(element.ChainingFeature, &link); err != nil {
			t.Fatalf("the chainingFeature of %s: %v", element.ID, err)
		}
		links = append(links, names[owners[link.ID]]+"::"+names[link.ID])
	}
	if got, want := strings.Join(links, " "), "K::b B::f F::a"; got != want {
		t.Errorf("bfa chains %q, want %q", got, want)
	}
	back, err := convert.Convert("c.json", document, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if want := "bfa chains b.f.a;"; !strings.Contains(string(back), want) {
		t.Errorf("the notation read back should state %q\n%s", want, back)
	}
}
