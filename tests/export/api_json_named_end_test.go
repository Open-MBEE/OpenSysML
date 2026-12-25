package export_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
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

// Each property of a membership import a graph states by name is what that property holds: the
// member as the imported element, its membership as what is imported, and the namespace imported into
// as every end that owns the import. The elements it relates are that namespace and that membership.
// One owning end stays a reference each time, since a name is resolved from where the import is owned.
func TestMembershipImportStatedByNamesAlone(t *testing.T) {
	t.Parallel()
	const model = `package P {
    package R {
        private import ScalarValues::Real;
    }
}
`
	turtle, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{
		"importedMembership", "importedElement", "target", "source", "importOwningNamespace",
		"owningRelatedElement", "owningNamespace", "owner", "relatedElement",
	}
	type form struct {
		interchange bool
		referenced  string
	}
	for _, form := range []form{
		{false, "owningNamespace"}, {true, "owningNamespace"}, {false, "owningRelatedElement"}, {true, "owningRelatedElement"},
	} {
		interchange := form.interchange
		options := export.APIJSONOptions{Interchange: interchange}
		graph, err := rdf.ParseTurtle(turtle)
		if err != nil {
			t.Fatal(err)
		}
		stated, err := export.WriteAPIJSONWithOptions(graph, options)
		if err != nil {
			t.Fatal(err)
		}
		named := map[string]int{}
		graph.RewriteTriples(func(triple *rdf.Triple) bool {
			if graph.Type(triple.Subject) != rdf.SysML+"MembershipImport" {
				return true
			}
			key, isProperty := strings.CutPrefix(triple.Predicate.Value, rdf.SysML)
			switch {
			case triple.Predicate.Value == rdf.AnnotationJSON+"relatedElement":
				return false
			case !isProperty || !slices.Contains(keys, key) || key == form.referenced || !triple.Object.IsIRI():
				return true
			case strings.HasSuffix(triple.Object.Value, "R"):
				triple.Object = rdf.String("P::R")
			default:
				triple.Object = rdf.String("ScalarValues::Real")
			}
			named[key]++
			return true
		})
		for key, want := range map[string]int{"importedMembership": 1, "source": 1} {
			if named[key] != want {
				t.Fatalf("the graph names %d values of %s, want %d", named[key], key, want)
			}
		}
		// The converter's own graph leaves out what the rest derives; another tool's states it.
		triples := graph.Triples()
		for _, triple := range triples {
			if triple.Predicate.Value != rdf.SysML+"importedMembership" {
				continue
			}
			for _, also := range [][2]string{{"importedElement", "ScalarValues::Real"}, {"owner", "P::R"}, {"relatedElement", "P::R"}, {"relatedElement", "ScalarValues::Real"}} {
				triples = append(triples, rdf.Triple{Subject: triple.Subject, Predicate: rdf.IRI(rdf.SysML + also[0]), Object: rdf.String(also[1])})
				named[also[0]]++
			}
			break
		}
		document, err := export.WriteAPIJSONWithOptions(rdf.NewGraphOf(triples, graph.Prefixes), options)
		if err != nil {
			t.Fatal(err)
		}
		membership := referencesOf(t, stated, "MembershipImport", "importedMembership")
		if len(membership) != 1 || membership[0] == realID {
			t.Fatalf("the import the converter states imports %v, want the membership of Real", membership)
		}
		namespace := []string{"P__R"}
		for key, want := range map[string][]string{
			"importedMembership": membership, "target": membership,
			"source": namespace, "importOwningNamespace": namespace, "owningRelatedElement": namespace,
			"owningNamespace": namespace, "owner": namespace,
			"relatedElement": {"P__R", membership[0]},
		} {
			if got := referencesOf(t, document, "MembershipImport", key); !slices.Equal(got, want) {
				t.Errorf("interchange %t, %s a reference: %s of the import stated by names is %v, want %v", interchange, form.referenced, key, got, want)
			}
		}
		if got := referencesOf(t, document, "MembershipImport", "importedElement"); !slices.Equal(got, []string{realID}) {
			t.Errorf("interchange %t: the imported element is %v, want Real", interchange, got)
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

// A graph another tool wrote may state the membership that owns a member on the membership alone,
// as its ownedMemberElement, and leave the member's owningMembership out. The membership an import
// imports is found there too, whether the import states it as a reference or by the member's name.
func TestMembershipImportFindsTheMembershipStatedOnTheMembership(t *testing.T) {
	t.Parallel()
	const model = `package P {
    part x;
    package R {
        private import P::x;
    }
}
`
	turtle, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"importedMembership": {"P__x_om"}, "target": {"P__x_om"}, "relatedElement": {"P__R", "P__x_om"},
	}
	for _, named := range []bool{false, true} {
		for _, interchange := range []bool{false, true} {
			graph, err := rdf.ParseTurtle(turtle)
			if err != nil {
				t.Fatal(err)
			}
			var imports rdf.Term
			dropped := 0
			graph.RewriteTriples(func(triple *rdf.Triple) bool {
				key, _ := strings.CutPrefix(triple.Predicate.Value, rdf.SysML)
				switch {
				case key == "owningMembership" && strings.HasSuffix(triple.Subject.Value, "P__x"):
					dropped++
					return false
				case graph.Type(triple.Subject) != rdf.SysML+"MembershipImport":
				case triple.Predicate.Value == rdf.AnnotationJSON+"relatedElement":
					return false
				case key == "importedMembership" || key == "target":
					imports = triple.Subject
					if named {
						triple.Object = rdf.String("P::x")
					}
				}
				return true
			})
			if dropped != 1 || imports.Value == "" {
				t.Fatalf("the graph drops %d owning memberships of x for the import %q, want 1 of an import", dropped, imports.Value)
			}
			triples := graph.Triples()
			for _, related := range []rdf.Term{rdf.IRI(rdf.Element + "P__R"), rdf.String("P::x")} {
				triples = append(triples, rdf.Triple{Subject: imports, Predicate: rdf.IRI(rdf.SysML + "relatedElement"), Object: related})
			}
			document, err := export.WriteAPIJSONWithOptions(rdf.NewGraphOf(triples, graph.Prefixes), export.APIJSONOptions{Interchange: interchange})
			if err != nil {
				t.Fatal(err)
			}
			for key, want := range want {
				if got := referencesOf(t, document, "MembershipImport", key); !slices.Equal(got, want) {
					t.Errorf("named %t, interchange %t: %s of the import is %v, want %v", named, interchange, key, got, want)
				}
			}
			if interchange {
				if _, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil); err != nil {
					t.Errorf("named %t: the interchange form does not read back: %v", named, err)
				}
			}
		}
	}
}

// An import a graph states by the name of an alias imports the alias membership, which gives the
// member that name, and not the membership the member is owned through, which gives it its own.
func TestNamedMembershipImportOfAnAliasIsTheAliasMembership(t *testing.T) {
	t.Parallel()
	const model = `package P {
    part x;
    alias <z> y for x;
    package R {
        private import P::y;
    }
}
`
	turtle, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"P::y", "z", "P::x"} {
		membership := "P__y"
		if name == "P::x" {
			membership = "P__x_om"
		}
		want := map[string][]string{
			"importedMembership": {membership}, "target": {membership}, "relatedElement": {"P__R", membership},
		}
		for _, interchange := range []bool{false, true} {
			graph, err := rdf.ParseTurtle(turtle)
			if err != nil {
				t.Fatal(err)
			}
			var imports rdf.Term
			graph.RewriteTriples(func(triple *rdf.Triple) bool {
				key, _ := strings.CutPrefix(triple.Predicate.Value, rdf.SysML)
				switch {
				case graph.Type(triple.Subject) != rdf.SysML+"MembershipImport":
				case triple.Predicate.Value == rdf.AnnotationJSON+"relatedElement":
					return false
				case key == "importedMembership" || key == "target":
					imports = triple.Subject
					triple.Object = rdf.String(name)
				}
				return true
			})
			if imports.Value == "" {
				t.Fatal("the graph states no membership import")
			}
			triples := graph.Triples()
			for _, related := range []rdf.Term{rdf.IRI(rdf.Element + "P__R"), rdf.String(name)} {
				triples = append(triples, rdf.Triple{Subject: imports, Predicate: rdf.IRI(rdf.SysML + "relatedElement"), Object: related})
			}
			document, err := export.WriteAPIJSONWithOptions(rdf.NewGraphOf(triples, graph.Prefixes), export.APIJSONOptions{Interchange: interchange})
			if err != nil {
				t.Fatal(err)
			}
			for key, want := range want {
				if got := referencesOf(t, document, "MembershipImport", key); !slices.Equal(got, want) {
					t.Errorf("%s, interchange %t: %s of the import is %v, want %v", name, interchange, key, got, want)
				}
			}
			// The reader refuses an import of an alias in the interchange form, stated by name or not.
			if interchange && name == "P::x" {
				if _, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil); err != nil {
					t.Errorf("%s: the interchange form does not read back: %v", name, err)
				}
			}
		}
	}
}
