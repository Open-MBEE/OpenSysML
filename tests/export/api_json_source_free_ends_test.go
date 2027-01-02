package export_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

var bothIDForms = []export.IDForm{export.IDQualifiedName, export.IDUUID}

// qualifiedPastAFirst are successions with one end written by a qualified name that reaches an action
// of an outer body past a `first` of that name in their own body.
var qualifiedPastAFirst = []struct{ name, model string }{
	{"first b, first T::b then done", `package T { action b; action s { first b; first T::b then done; } }`},
	{"first T::b then done, first b", `package T { action b; action s { first T::b then done; first b; } }`},
	{"first b, succession first T::b then a", `package T { action a; action b; action s { first b; succession first T::b then a; } }`},
	{"first b, named succession then T::b", `package T { action a; action b; action s { first b; succession link first a then T::b; } }`},
	{"named succession first T::b, first b", `package T { action a; action b; action s { succession link first T::b then a; first b; } }`},
}

// The succession relates the outer action and states it as its source or target, which the name the
// `first` takes does not, so the end is written with the qualified name again.
func TestSuccessionEndQualifiedPastAFirstOfItsNameReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, tc := range qualifiedPastAFirst {
		for _, id := range bothIDForms {
			t.Run(fmt.Sprintf("%s with %v", tc.name, id), func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", tc.model)
			})
		}
	}
}

// Turtle states an end written with the name of a `first` as that name, so the same models, and the
// ones API JSON cannot tell apart, read back from it.
func TestSuccessionEndQualifiedPastAFirstOfItsNameReadsBackFromTurtle(t *testing.T) {
	t.Parallel()
	models := append(qualifiedPastAFirst[:len(qualifiedPastAFirst):len(qualifiedPastAFirst)], twoQualifiedPastFirsts...)
	for _, tc := range bothEndsQualifiedPastFirsts {
		models = append(models, struct{ name, model string }{tc.name, tc.model})
	}
	for _, tc := range models {
		for _, id := range bothIDForms {
			t.Run(fmt.Sprintf("%s with %v", tc.name, id), func(t *testing.T) {
				t.Parallel()
				options := convert.Options{Interchange: true, ID: id}
				doc, err := convert.ConvertWith("m.sysml", []byte(tc.model), convert.FormatSysML, convert.FormatTurtle, options)
				if err != nil {
					t.Fatalf("to the interchange form: %v", err)
				}
				back, language, err := convert.ModelNotation("m.ttl", doc, convert.FormatTurtle, nil)
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				again, err := convert.ConvertWith("m."+language, back, convert.FormatSysML, convert.FormatTurtle, options)
				if err != nil {
					t.Fatalf("the notation read back does not convert: %v\n%s", err, back)
				}
				if !bytes.Equal(doc, again) {
					t.Errorf("the notation read back states a different model\n%s", back)
				}
			})
		}
	}
}

// twoQualifiedPastFirsts are successions whose ends are written by qualified names reaching two actions
// of an outer body, each past a `first` of its name: each end owns a multiplicity only when written so.
var twoQualifiedPastFirsts = []struct{ name, model string }{
	{"two actions", `package T { action a; action b; action s { first a; first b; first T::a then T::b; } }`},
	{"two actions, named succession, firsts after", `package T { action a; action b; action s { succession link first T::b then T::a; first a; first b; } }`},
}

func TestSuccessionBetweenTwoQualifiedEndsPastFirstsReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, tc := range twoQualifiedPastFirsts {
		for _, id := range bothIDForms {
			t.Run(fmt.Sprintf("%s with %v", tc.name, id), func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", tc.model)
			})
		}
	}
}

// bothEndsQualifiedPastFirsts are successions whose two ends are written by a qualified name reaching
// one action of an outer body past a `first` of that name, each beside the form with one end plain.
var bothEndsQualifiedPastFirsts = []struct{ name, model, mixed string }{
	{
		"one action at both ends",
		`package T { action a; action s { first a; first T::a then T::a; } }`,
		`package T { action a; action s { first a; first T::a then a; } }`,
	},
	{
		"one action at both ends, first after",
		`package T { action a; action s { succession first T::a then T::a; first a; } }`,
		`package T { action a; action s { succession first T::a then a; first a; } }`,
	},
}

// An API JSON document states the same elements and values of a succession from an outer action to
// itself with both ends qualified and with one end plain, so both read back as the one graph they state.
func TestSuccessionWithBothEndsBesideFirstsOfTheirNamesReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	parsed := func(t *testing.T, document []byte) any {
		t.Helper()
		var value any
		if err := json.Unmarshal(document, &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, tc := range bothEndsQualifiedPastFirsts {
		for _, id := range bothIDForms {
			t.Run(fmt.Sprintf("%s with %v", tc.name, id), func(t *testing.T) {
				t.Parallel()
				options := convert.Options{Interchange: true, ID: id}
				doc, err := convert.ConvertWith("m.sysml", []byte(tc.model), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("to the interchange form: %v", err)
				}
				mixed, err := convert.ConvertWith("m.sysml", []byte(tc.mixed), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("the form with one end plain, to the interchange form: %v", err)
				}
				stated := parsed(t, doc)
				if !reflect.DeepEqual(stated, parsed(t, mixed)) {
					t.Fatalf("the two spellings no longer state the same document")
				}
				for _, document := range [][]byte{doc, mixed} {
					back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
					if err != nil {
						t.Fatalf("refused: %v", err)
					}
					again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
					if err != nil {
						t.Fatalf("the notation read back does not convert: %v\n%s", err, back)
					}
					if !reflect.DeepEqual(stated, parsed(t, again)) {
						t.Errorf("the notation read back states a different model\n%s", back)
					}
				}
			})
		}
	}
}

// A typing, subsetting, redefinition or subclassification the head states is no member of the body,
// so it takes no place among the members that tell `done;` from `first done;` ahead of `then done;`.
func TestDoneAheadOfThenDoneInABodyWithAStatedHeadReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for head, model := range map[string]string{
		"typing":               `package T { action def Base; action s : Base { %s action c; then done; } }`,
		"two typings":          `package T { action def Base; action def Other; action s : Base, Other { %s action c; then done; } }`,
		"subsetting":           `package T { action base; action s :> base { %s action c; then done; } }`,
		"redefinition":         `package T { action base; action s :>> base { %s action c; then done; } }`,
		"typing and subset":    `package T { action def Base; action base; action s : Base :> base { %s action c; then done; } }`,
		"subclassification":    `package T { action def Base; action def S :> Base { %s action c; then done; } }`,
		"typing, multiplicity": `package T { action def Base; action s : Base [2] { %s action c; then done; } }`,
	} {
		for _, member := range []string{"done;", "first done;"} {
			for _, id := range bothIDForms {
				t.Run(fmt.Sprintf("%s, %s with %v", head, member, id), func(t *testing.T) {
					t.Parallel()
					sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", fmt.Sprintf(model, member))
				})
			}
		}
	}
}

// A `then done;` names a final node that takes a place and is no element of the graph, so an unnamed
// member written after it is named by the place its id derives from, one past its place in the graph.
func TestUnnamedMemberAfterThenDoneReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for name, model := range map[string]string{
		"first start after then done":            `package T { action a; action s { perform a; then done; first start; } }`,
		"first start after then done, typed":     `package T { action def Base; action a; action s : Base { perform a; then done; first start; } }`,
		"first start after then done, subset":    `package T { action base; action s :> base { action a; fork b; then done; first start; } }`,
		"first of a fork after then done":        `package T { action def Base; action s : Base { first start; then done; fork c; first c; } }`,
		"first start after an import, then done": `package T { package Q { part def X; } action def Base; action s : Base { private import Q::*; perform c; then done; first start; } }`,
	} {
		for _, id := range bothIDForms {
			t.Run(fmt.Sprintf("%s with %v", name, id), func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", model)
			})
		}
	}
}

// A `then` written after a `then done;` sequences from `done`, not from the member written before both.
func TestThenAfterThenDoneSequencesFromDoneFromInterchange(t *testing.T) {
	t.Parallel()
	models := []struct{ name, model string }{
		{"after an action", `package T { action c; action s { action b; then done; then a; } }`},
		{"after first start", `package T { action s { first start; then done; then b; } }`},
	}
	t.Run("past a succession written with both ends", func(t *testing.T) {
		t.Parallel()
		sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: bothIDForms[0]}, "m.sysml", "same",
			`package T { action s { action c; then done; first a then done; then a; } }`)
	})
	for _, tc := range models {
		for _, id := range bothIDForms {
			t.Run(fmt.Sprintf("%s with %v", tc.name, id), func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", tc.model)
			})
		}
	}
}

// sourceFreeSameValues reads the interchange form of model back and returns the notation, which has to
// state the values of the document read; the place of a key inside an object is no part of them.
func sourceFreeSameValues(t *testing.T, id export.IDForm, model string) string {
	t.Helper()
	options := convert.Options{Interchange: true, ID: id}
	doc, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	back, _, err := convert.ModelNotation("m.json", doc, convert.FormatAPIJSON, nil)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
	if err != nil {
		t.Fatalf("the notation read back does not convert: %v\n%s", err, back)
	}
	var stated, read any
	if err := json.Unmarshal(doc, &stated); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(again, &read); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stated, read) {
		t.Errorf("the notation read back states a different model\n%s", back)
	}
	return string(back)
}

// A succession written with `succession` and plain names beside `first`s of those names states what the
// qualified spelling states, and reads back as that spelling.
func TestSuccessionKeywordBesideFirstsReadsBackQualifiedFromInterchange(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"first a; first b; succession first a then b;",
		"first a; first b; succession link first a then b;",
	} {
		for _, id := range bothIDForms {
			t.Run(fmt.Sprintf("%s with %v", body, id), func(t *testing.T) {
				t.Parallel()
				back := sourceFreeSameValues(t, id, "package T { action a; action b; action s { "+body+" } }")
				if !strings.Contains(back, "first T::a then T::b;") {
					t.Errorf("not read back with qualified ends:\n%s", back)
				}
			})
		}
	}
}

// A `done;` restates the final node and declares no member, so a `then done;` after it takes a place
// of its own and the `then` after that one sequences from it.
func TestThenAfterThenDoneBehindDoneReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, head := range []string{"action s", "action s : Base"} {
		for _, body := range []string{
			"done; action a; then done; then action c;",
			"done; action a; then done; action c; then c;",
			"done; done; action a; then done; then action c; then done;",
			"action z; done; action a; then done; then done; then action c;",
			"done; first start; action a; then done; then action c; then action d;",
		} {
			for _, id := range bothIDForms {
				t.Run(fmt.Sprintf("%s { %s } with %v", head, body, id), func(t *testing.T) {
					t.Parallel()
					sourceFreeSameValues(t, id, "package T { action def Base; action "+strings.TrimPrefix(head, "action ")+" { "+body+" } }")
				})
			}
		}
	}
}

// After a `then done;` naming a `first done;` written ahead, a succession leaving the member it reaches
// has no `then` form: it is refused, never written as the `then` from the member before.
func TestSuccessionLeavingItsTargetAfterNamedDoneIsRefusedFromInterchange(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"first done; action a; then done; action c; then c;",
		"first done; then done; action c; then c;",
	} {
		for _, id := range bothIDForms {
			t.Run(fmt.Sprintf("%s with %v", body, id), func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "notDifferent", "package T { action s { "+body+" } }")
			})
		}
	}
}
