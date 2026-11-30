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

// A nameless `feature chains a.b;` is KerML only: read as SysML, `chains` is its name. The graph and
// the default element form record the grammar and keep it; -interchange records none, so its
// read-back is refused rather than written as a feature named `chains`.
func TestNamelessChainsClauseIsKeptOrRefused(t *testing.T) {
	t.Parallel()
	const src = `package K {
    classifier A { feature b; }
    classifier C {
        feature a : A;
        feature chains a.b;
    }
}
`
	const want = "feature chains a.b;"
	turtle, err := convert.Convert("c.kerml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("c.ttl", graphAlone(t, turtle, true), convert.FormatTurtle, convert.FormatSysML)
	if err != nil || !strings.Contains(string(back), want) {
		t.Errorf("the graph alone should read back %q, got %v\n%s", want, err, back)
	}
	for name, interchange := range map[string]bool{"default": false, "interchange": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			document, err := convert.ConvertWith(
				"c.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: interchange},
			)
			if err != nil {
				t.Fatalf("to the element form: %v", err)
			}
			if got := strings.Count(string(document), `"@type": "FeatureChaining"`); got != 2 {
				t.Errorf("the element document holds %d FeatureChaining elements, want the 2 links of the chain", got)
			}
			back, err := convert.Convert("c.json", document, convert.FormatAPIJSON, convert.FormatSysML)
			switch {
			case !interchange && (err != nil || !strings.Contains(string(back), want)):
				t.Errorf("the read-back should state %q, got %v\n%s", want, err, back)
			case interchange && err == nil:
				t.Errorf("the read-back should be refused, got\n%s", back)
			case interchange && !strings.Contains(err.Error(), "cannot convert the references the graph links"):
				t.Errorf("the refusal should name the references the graph links, got %v", err)
			}
		})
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

// The element form states a `chains` clause as FeatureChainings alone, so the clause read back is
// spelled from the features they link: qualified past a nearer feature of the same name, once for
// the chain several clauses spell, where the head stated it, and with no `featured by` of its own.
func TestChainsClauseIsSpelledFromItsLinksFromInterchange(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ src, want, absent string }{
		"a first link a nearer feature shadows": {
			src: `package K {
    package P { classifier A { feature inner; } feature x : A; }
    classifier C {
        feature x;
        feature c chains P::x.inner;
    }
}
`,
			want: "c chains P::x.inner;",
		},
		"a later clause naming its link by qualified name": {
			src: `package K {
    classifier F { feature a; }
    classifier B { feature f : F; }
    feature b : B;
    feature c chains b chains f.F::a;
}
`,
			want: "c chains b.f.a;",
		},
		"an inherited first link": {
			src: `package K {
    classifier X { feature x; }
    classifier A { feature inner : X; }
    classifier C specializes A { feature c chains inner.x; }
}
`,
			want:   "c chains inner.x;",
			absent: "featured by",
		},
		"a clause ahead of inverse of": {
			src: `package K {
    classifier A { feature inner; feature back; }
    feature free : A;
    feature c chains free.inner inverse of A::back;
}
`,
			want: "c chains free.inner inverse of A::back;",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			document, err := convert.ConvertWith(
				"c.kerml", []byte(c.src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true},
			)
			if err != nil {
				t.Fatalf("to the element form: %v", err)
			}
			back, err := convert.Convert("c.json", document, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatalf("read back: %v", err)
			}
			if !strings.Contains(string(back), c.want) {
				t.Errorf("the notation read back should state %q\n%s", c.want, back)
			}
			if c.absent != "" && strings.Contains(string(back), c.absent) {
				t.Errorf("the notation read back should state no %q\n%s", c.absent, back)
			}
			turtle, err := convert.Convert("c.kerml", []byte(c.src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to Turtle: %v", err)
			}
			graph, err := convert.Convert("c.ttl", graphAlone(t, turtle, true), convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("read back from the graph alone: %v", err)
			}
			if !strings.Contains(string(graph), c.want) {
				t.Errorf("the notation read back from the graph alone should state %q\n%s", c.want, graph)
			}
		})
	}
}
