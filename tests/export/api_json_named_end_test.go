package export_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// referencesOf are the ids the property key of the one element of metaclass in document refers to,
// whether it holds one reference or a list of them.
func referencesOf(t *testing.T, document []byte, metaclass, key string) []string {
	t.Helper()
	var elements []map[string]json.RawMessage
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	type reference struct {
		ID string `json:"@id"`
	}
	for _, element := range elements {
		var is string
		if json.Unmarshal(element["@type"], &is) != nil || is != metaclass {
			continue
		}
		var one reference
		if json.Unmarshal(element[key], &one) == nil && one.ID != "" {
			return []string{one.ID}
		}
		var many []reference
		_ = json.Unmarshal(element[key], &many)
		out := make([]string, len(many))
		for i, each := range many {
			out[i] = each.ID
		}
		return out
	}
	t.Fatalf("the document holds no %s", metaclass)
	return nil
}

// A membership import imports a membership, so one a graph states by the name of the member is the
// membership that owns that member, as it is where the graph states the membership itself.
func TestNamedMembershipImportIsTheMembershipOfTheMember(t *testing.T) {
	t.Parallel()
	const model = `package P {
    private import ScalarValues::Real;
}
`
	turtle, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, interchange := range []bool{false, true} {
		options := export.APIJSONOptions{Interchange: interchange}
		graph, err := rdf.ParseTurtle(turtle)
		if err != nil {
			t.Fatal(err)
		}
		stated, err := export.WriteAPIJSONWithOptions(graph, options)
		if err != nil {
			t.Fatal(err)
		}
		want := referencesOf(t, stated, "MembershipImport", "importedMembership")
		if len(want) != 1 || want[0] == realID {
			t.Fatalf("the import states the membership %v, want one that is not Real itself", want)
		}
		named := 0
		graph.RewriteTriples(func(triple *rdf.Triple) bool {
			if graph.Type(triple.Subject) != rdf.SysML+"MembershipImport" {
				return true
			}
			switch triple.Predicate.Value {
			case rdf.SysML + "importedMembership":
				triple.Object = rdf.String("ScalarValues::Real")
				named++
			case rdf.SysML + "target", rdf.SysML + "relatedElement", rdf.AnnotationJSON + "relatedElement":
				return false
			}
			return true
		})
		if named != 1 {
			t.Fatalf("the graph states %d imported memberships, want one", named)
		}
		document, err := export.WriteAPIJSONWithOptions(graph, options)
		if err != nil {
			t.Fatal(err)
		}
		if got := referencesOf(t, document, "MembershipImport", "importedMembership"); !slices.Equal(got, want) {
			t.Errorf("interchange %t: the import named by its member imports %v, want the membership %v", interchange, got, want)
		}
	}
}

// Only what a membership import imports is a membership: the namespace it imports into, stated by
// name, is that namespace.
func TestNamedMembershipImportSourceIsTheNamespace(t *testing.T) {
	t.Parallel()
	const model = `package P {
    package Q {
        part def A;
    }
    package R {
        private import Q::A;
    }
}
`
	turtle, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, interchange := range []bool{false, true} {
		options := export.APIJSONOptions{Interchange: interchange}
		graph, err := rdf.ParseTurtle(turtle)
		if err != nil {
			t.Fatal(err)
		}
		stated, err := export.WriteAPIJSONWithOptions(graph, options)
		if err != nil {
			t.Fatal(err)
		}
		named := 0
		graph.RewriteTriples(func(triple *rdf.Triple) bool {
			if graph.Type(triple.Subject) != rdf.SysML+"MembershipImport" {
				return true
			}
			switch triple.Predicate.Value {
			case rdf.SysML + "source", rdf.SysML + "importOwningNamespace", rdf.SysML + "owningRelatedElement":
				triple.Object = rdf.String("P::R")
				named++
			case rdf.SysML + "relatedElement", rdf.AnnotationJSON + "relatedElement":
				return false
			}
			return true
		})
		if named == 0 {
			t.Fatal("the graph states no namespace the import imports into")
		}
		document, err := export.WriteAPIJSONWithOptions(graph, options)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"source", "importOwningNamespace", "owningRelatedElement", "importedMembership"} {
			want := referencesOf(t, stated, "MembershipImport", key)
			if got := referencesOf(t, document, "MembershipImport", key); len(want) > 0 && !slices.Equal(got, want) {
				t.Errorf("interchange %t: %s of the import whose namespace is named is %v, want %v", interchange, key, got, want)
			}
		}
		if interchange {
			if _, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil); err != nil {
				t.Errorf("the interchange form does not read back: %v", err)
			}
		}
	}
}

// The triples of a graph keep no order, so the ends a dependency relates follow the order its
// collection annotations record, as its clients and suppliers do.
func TestMixedDependencyEndsFollowTheRecordedOrder(t *testing.T) {
	t.Parallel()
	const model = `package P {
    part a;
    part b;
    part c;
    dependency m from a, Missing, c to Gone, b;
}
`
	turtle, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	// The same triples, the client and supplier ones last and each list reversed.
	var kept, ends []rdf.Triple
	for _, triple := range graph.Triples() {
		if triple.Predicate.Value == rdf.SysML+"client" || triple.Predicate.Value == rdf.SysML+"supplier" {
			ends = append(ends, triple)
			continue
		}
		kept = append(kept, triple)
	}
	if len(ends) != 5 {
		t.Fatalf("the graph states %d dependency ends, want five", len(ends))
	}
	slices.Reverse(ends)
	document, err := export.WriteAPIJSONWithOptions(rdf.NewGraphOf(append(kept, ends...), graph.Prefixes), export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(key string) []string { return referencesOf(t, document, "Dependency", key) }
	client, supplier := ids("client"), ids("supplier")
	if len(client) != 3 || len(supplier) != 2 {
		t.Fatalf("the dependency has clients %v and suppliers %v, want three and two", client, supplier)
	}
	if source := ids("source"); !slices.Equal(source, client) {
		t.Errorf("source is %v, want the clients in their order %v", source, client)
	}
	if target := ids("target"); !slices.Equal(target, supplier) {
		t.Errorf("target is %v, want the suppliers in their order %v", target, supplier)
	}
	if related, want := ids("relatedElement"), slices.Concat(client, supplier); !slices.Equal(related, want) {
		t.Errorf("relatedElement is %v, want %v", related, want)
	}
	back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "dependency m from a, Missing, c to Gone, b;"; !bytes.Contains(back, []byte(want)) {
		t.Errorf("the notation read back lacks %q\n%s", want, back)
	}
}
