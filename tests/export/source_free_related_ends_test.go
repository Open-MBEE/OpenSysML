package export_test

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

var (
	turtleSubjectStart   = regexp.MustCompile(`\n(\S)`)
	turtleConnectorClass = regexp.MustCompile(`a sysml:(Succession|Flow)`)
	// turtleLayout matches where and how a declaration is written, and the document's own prefixes and comments.
	turtleLayout = regexp.MustCompile(`sysx:source(Text|Tail|Line|Column|End)|^@|^#`)
)

// turtleWithoutConnectorProperties writes model as Turtle and reads it back with no spelling and without
// the properties drop names of every succession and flow; it returns the graph written and the one read back.
func turtleWithoutConnectorProperties(t *testing.T, model, drop string) (whole, back []byte, err error) {
	t.Helper()
	turtle, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	subjects := strings.Split(turtleSubjectStart.ReplaceAllString(string(turtle), "\x00$1"), "\x00")
	for at, subject := range subjects {
		connector := turtleConnectorClass.MatchString(subject)
		var kept []string
		for _, line := range strings.Split(subject, "\n") {
			dropped := strings.Contains(line, "sysx:sourceText")
			for _, property := range strings.Fields(drop) {
				dropped = dropped || connector && (strings.Contains(line, "sysml:"+property+" ") || strings.Contains(line, "json:"+property+" "))
			}
			switch {
			case !dropped:
				kept = append(kept, line)
			case strings.HasSuffix(strings.TrimSpace(line), "."):
				kept[len(kept)-1] = strings.TrimRight(kept[len(kept)-1], " ;") + " ."
			}
		}
		subjects[at] = strings.Join(kept, "\n")
	}
	notation, language, err := convert.ModelNotation("m.ttl", []byte(strings.Join(subjects, "\n")), convert.FormatTurtle, nil)
	if err != nil {
		return turtle, nil, err
	}
	again, err := convert.ConvertWith("m."+language, notation, convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatalf("%s without %q: read back as %s, which does not convert: %v", model, drop, notation, err)
	}
	return turtle, again, nil
}

// turtleStatements holds the statements of a Turtle document but its layout, in one order.
func turtleStatements(turtle []byte) []string {
	var statements []string
	for _, line := range strings.Split(string(turtle), "\n") {
		if turtleLayout.MatchString(line) {
			continue
		}
		if line = strings.TrimRight(strings.TrimSpace(line), " ;."); line != "" {
			statements = append(statements, line)
		}
	}
	slices.Sort(statements)
	return statements
}

func turtleReadsBackWithout(t *testing.T, models, drops []string) {
	t.Helper()
	for _, model := range models {
		for _, drop := range drops {
			whole, back, err := turtleWithoutConnectorProperties(t, model, drop)
			switch {
			case err != nil:
				t.Errorf("%s without %q: refused: %v", model, drop, err)
			case !slices.Equal(turtleStatements(whole), turtleStatements(back)):
				t.Errorf("%s without %q: read back as another graph", model, drop)
			}
		}
	}
}

// This mapping's own graph names an end that relates no element by a literal, so an end naming an element
// relates it whatever shares its name: nothing but the spelling left out, the succession reads back.
func TestEndPastNamesakeReadsBackFromTurtle(t *testing.T) {
	t.Parallel()
	turtleReadsBackWithout(t, []string{
		`package T { action def Base { action a; action b; part b; } action s : Base { first a then b; } }`,
		`package T { action def Base { action a; part b; action b; } action s : Base { succession l first a then b; } }`,
		`package T { action def Base { action a; action b; action <b> d; } action s : Base { first a; then b; } }`,
		`package T { action b; attribute b; action a; action s { first a then b; } }`,
	}, []string{""})
	// Its related lists left out change nothing: the literal is what names an end that relates no element.
	turtleReadsBackWithout(t, []string{
		`package T { action b; part def b; action s { action c; succession l first c then b; } }`,
		`package T { action def Base { action a; part b; action b; } action s : Base { succession l first a then b; } }`,
	}, []string{"relatedFeature relatedElement", "relatedFeature relatedElement source target"})
}

// The same holds with derived ends left out, also beside a `first` of the end's name and an undeclared end.
func TestEndBesideStartReadsBackFromTurtleWithoutDerivedEnds(t *testing.T) {
	t.Parallel()
	turtleReadsBackWithout(t, []string{
		`package T { action b; action s { first b; action c; first T::b then c; } }`,
		`package T { action b; action s { first b; first T::b then x; } }`,
		`package T { action b; action s { first b; first x then T::b; } }`,
		`package T { action <b> bb; action s { first b; first bb then x; } }`,
	}, []string{"source", "target", "relatedFeature", "source relatedFeature", "source target sourceFeature", "relatedFeature relatedElement"})
}

// A `then` after a `first` of a name that reaches nothing states the member it sequences from, so it reads
// back without the source feature that names nothing.
func TestThenAfterUnresolvedStartReadsBackFromTurtleWithoutSourceFeature(t *testing.T) {
	t.Parallel()
	turtleReadsBackWithout(t, []string{
		`package T { action b; action s { first b; then T::b; first T::b then done; } }`,
	}, []string{"sourceFeature", "source sourceFeature", "sourceFeature targetFeature", "relatedElement sourceFeature"})
}

// A flow or message end written with a qualified name past a `first` of that name reads back from Turtle,
// which keeps the `source` and `target` the API JSON reader drops, with the end's element and both lists left out.
func TestFlowEndPastStartReadsBackFromTurtleWithoutDerivedEnds(t *testing.T) {
	t.Parallel()
	turtleReadsBackWithout(t, []string{
		`package T { item def I; action c { in y; } action s { action b { out x; } message of I from b to T::c; first c; } }`,
		`package T { item def I; action c { in y; } action s { first c; action b { out x; } message m of I from b to T::c; } }`,
		`package T { item def I; part q { action c; action s { action b; message of I from b to q::c; first c; } } }`,
	}, []string{"target relatedFeature relatedElement", "target relatedFeature relatedElement sourceFeature targetFeature"})
	turtleReadsBackWithout(t, []string{
		`package T { item def I; action c { out y; } action s { action b { in x; } message of I from T::c to b; first c; } }`,
	}, []string{"source relatedFeature relatedElement", "source relatedFeature relatedElement sourceFeature targetFeature"})
}

// An end whose name the first of two members of another body takes is related by the document that states it,
// so it reads back with both related lists left out, and beside an undeclared end while a list still names it.
func TestEndPastNamesakeReadsBackFromInterchangeWithoutRelatedLists(t *testing.T) {
	t.Parallel()
	readsBackWithout(t, []string{
		`package T { action b; part b; action c; action s { first b then c; } }`,
		`package T { action b; package b; action s { action c; first b then c; then done; } }`,
	}, "Succession", []string{
		"relatedFeature relatedElement", "relatedFeature relatedElement source", "relatedFeature relatedElement target sourceFeature",
		"relatedFeature relatedElement source target sourceFeature targetFeature",
	})
	readsBackWithout(t, []string{
		`package T { action b; part b; action s { first b then x; } }`,
		`package T { action def Base { action b; part b; } action s : Base { first b then x; } }`,
		`package T { action <k> b; part k; action s { first k; first b then x; } }`,
	}, "Succession", []string{
		"source", "source relatedFeature", "source relatedElement", "source sourceFeature targetFeature",
		"relatedFeature relatedElement", "relatedFeature relatedElement target sourceFeature",
	})
	// As the source it reads back with every derived end but its target feature left out too: written with a
	// qualified name reaching both members, its ends would own a multiplicity.
	readsBackWithout(t, []string{
		`package T { action b; part b; action s { first b then x; } }`,
		`package T { action def Base { action b; part b; } action s : Base { first b then x; } }`,
	}, "Succession", []string{"source target sourceFeature relatedFeature relatedElement"})
}

// After a source naming nothing declared no end owns a multiplicity, so with the target and both lists left out
// the document of `first x then b;` is the one of `first x then T::b;`, whose name reaches both members: refused.
func TestEndAfterUndeclaredSourceIsRefusedFromInterchangeWithoutRelatedLists(t *testing.T) {
	t.Parallel()
	const drop = "target targetFeature relatedFeature relatedElement"
	for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
		related, _ := withoutSuccessionProperties(t, id, `package T { action b; part b; action s { first x then b; } }`, drop)
		unrelated, _ := withoutSuccessionProperties(t, id, `package T { action b; part b; action s { first x then T::b; } }`, drop)
		var left, right any
		if err := json.Unmarshal(related, &left); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(unrelated, &right); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(left, right) {
			t.Errorf("first x then b (%v) without %q is not the document of first x then T::b", id, drop)
		}
		_, _, err := convert.ModelNotation("m.json", related, convert.FormatAPIJSON, nil)
		if err == nil || !strings.Contains(err.Error(), "does not show whether one of its ends relates an element") {
			t.Errorf("first x then b (%v) without %q: want the refusal of a document that does not show the end, got %v", id, drop, err)
		}
	}
}

// A flow or message end named as a `first` of its body names its member relates no element: written with
// the declared name of an outer action it would relate one, so it is refused, with UUID ids as with qualified names.
func TestFlowEndNamedAsStartIsRefusedFromInterchange(t *testing.T) {
	t.Parallel()
	for _, model := range []string{
		`package T { item def I; action <c> cc; action s { action b; message of I from b to c; first c; } }`,
		`package T { item def I; action <c> cc; action s { action b; message of I from c to b; first c; } }`,
		`package T { item def I; part q { action <c> cc; action s { action b; message of I from b to c; first c; } } }`,
		`package T { item def I; action <c> cc { in y; } action s { action b { out x; } flow of I from b.x to c.y; first c; } }`,
		`package T { item def I; action c { in y; } action s { action b { out x; } message of I from b to c; first c; } }`,
	} {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			for _, drop := range []string{"", "relatedFeature", "relatedFeature source target", "relatedFeature sourceFeature targetFeature"} {
				document := interchangeWithout(t, id, model, "Flow", drop)
				if notation, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil); err == nil {
					t.Errorf("%s (%v) without %q: written, where the document relates no element by the end:\n%s", model, id, drop, notation)
				}
			}
		}
	}
}

func interchangeWithout(t *testing.T, id export.IDForm, model, prefix, drop string) []byte {
	t.Helper()
	full, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(full, &elements); err != nil {
		t.Fatal(err)
	}
	for _, element := range elements {
		if metaclass, _ := element["@type"].(string); strings.HasPrefix(metaclass, prefix) {
			for _, property := range strings.Fields(drop) {
				delete(element, property)
			}
		}
	}
	document, err := json.Marshal(elements)
	if err != nil {
		t.Fatal(err)
	}
	return document
}

// The limit of TestEndBesideStartAndUndeclaredEndIsRefusedFromInterchangeWithoutSource holds for every
// spelling of an end beside a `first` of its name and an undeclared end: the API JSON document that leaves
// the end's element out is the complete document of a spelling that relates none, and is refused with the reason.
func TestEndBesideStartAndUndeclaredEndIsRefusedFromInterchangeWithoutItsElement(t *testing.T) {
	t.Parallel()
	for model, end := range map[string]string{
		`package T { action b; action s { first b; first x then T::b; } }`:              "target",
		`package T { action b; action s { first x then T::b; first b; } }`:              "target",
		`package T { action b; action s { first b; first [1] T::b then x; } }`:          "source",
		`package T { action b; action s { first b; succession first T::b then x; } }`:   "source",
		`package T { action b; action s { first b; succession l first T::b then x; } }`: "source",
		`package T { action <b> bb; action s { first b; first bb then x; } }`:           "source",
		`package T { action <b> bb; action s { first bb; first x then b; } }`:           "target",
	} {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			for _, drop := range []string{end, end + " relatedFeature", end + " relatedElement", "source target"} {
				document, _ := withoutSuccessionProperties(t, id, model, drop)
				_, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
				if err == nil || !strings.Contains(err.Error(), "does not show whether one of its ends relates an element") {
					t.Errorf("%s (%v) without %q: want the refusal of a document that does not show the end, got %v", model, id, drop, err)
				}
			}
			// The end's element stated, the document shows it and reads back.
			document, whole := withoutSuccessionProperties(t, id, model, "relatedFeature")
			notation, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
			if err != nil {
				t.Errorf("%s (%v) without relatedFeature: refused: %v", model, id, err)
				continue
			}
			again, err := convert.ConvertWith("m.sysml", notation, convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true, ID: id})
			if err != nil {
				t.Fatal(err)
			}
			var back any
			if err := json.Unmarshal(again, &back); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(whole, back) {
				t.Errorf("%s (%v) without relatedFeature: read back as another graph:\n%s", model, id, notation)
			}
		}
	}
}

// A limit: with both related lists left out, a document no longer shows that an end relates no element: a
// message end named as a `first` of its body names its member, refused while either list is stated, is then
// written with the name of the outer action.
func TestUnrelatedEndIsWrittenRelatedFromInterchangeWithoutRelatedLists(t *testing.T) {
	t.Parallel()
	for _, limit := range []struct {
		model, prefix string
		ids           []export.IDForm
	}{
		{`package T { item def I; action <c> cc; action s { action b; message of I from b to c; first c; } }`, "Flow", []export.IDForm{export.IDUUID}},
		{`package T { item def I; action c { in y; } action s { action b { out x; } message of I from b to c; first c; } }`, "Flow", []export.IDForm{export.IDUUID}},
	} {
		for _, id := range limit.ids {
			for _, drop := range []string{"", "relatedFeature", "relatedElement", "relatedFeature sourceFeature targetFeature"} {
				document := interchangeWithout(t, id, limit.model, limit.prefix, drop)
				if notation, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil); err == nil {
					t.Errorf("%s (%v) without %q: written, where the document relates no element by the end:\n%s", limit.model, id, drop, notation)
				}
			}
			for _, drop := range []string{"relatedFeature relatedElement", "relatedFeature relatedElement source target"} {
				document := interchangeWithout(t, id, limit.model, limit.prefix, drop)
				if _, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil); err != nil {
					t.Errorf("%s (%v) without %q: want the end written as one that relates its element, got %v", limit.model, id, drop, err)
				}
			}
		}
	}
}

// A limit: an end written with a qualified name that reaches two elements relates none, and with both
// related lists left out its document is the one of a succession whose end relates the first of them, where
// that is written `succession` or with a qualified name too. The reader refuses both and says why; the end
// written with the plain name, whose ends own no multiplicity, reads back.
func TestEndPastNamesakeIsRefusedFromInterchangeWithoutRelatedListsWhereQualified(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{
		{`package T { action b; part def b; action s { action c; succession l first c then b; } }`, `package T { action b; part def b; action s { action c; succession l first c then T::b; } }`},
		{`package T { action b; part b; action s { action c; succession first b then c; } }`, `package T { action b; part b; action s { action c; first T::b then c; } }`},
	} {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			for _, drop := range []string{"relatedFeature relatedElement", "relatedFeature relatedElement source target sourceFeature targetFeature"} {
				related, _ := withoutSuccessionProperties(t, id, pair[0], drop)
				unrelated, _ := withoutSuccessionProperties(t, id, pair[1], drop)
				var left, right any
				if err := json.Unmarshal(related, &left); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(unrelated, &right); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(left, right) {
					t.Errorf("%s (%v) without %q is not the document of %s", pair[0], id, drop, pair[1])
				}
				_, _, err := convert.ModelNotation("m.json", related, convert.FormatAPIJSON, nil)
				if err == nil || !strings.Contains(err.Error(), "does not show whether one of its ends relates an element") {
					t.Errorf("%s (%v) without %q: want the refusal of a document that does not show the end, got %v", pair[0], id, drop, err)
				}
			}
			// Either list stated, the document shows which it is.
			stated, _ := withoutSuccessionProperties(t, id, pair[0], "relatedFeature")
			if _, _, err := convert.ModelNotation("m.json", stated, convert.FormatAPIJSON, nil); err != nil {
				t.Errorf("%s (%v) without relatedFeature: refused: %v", pair[0], id, err)
			}
			stated, _ = withoutSuccessionProperties(t, id, pair[1], "relatedFeature")
			if _, _, err := convert.ModelNotation("m.json", stated, convert.FormatAPIJSON, nil); err == nil {
				t.Errorf("%s (%v) without relatedFeature: written, where the document relates no element by the end", pair[1], id)
			}
		}
	}
}
