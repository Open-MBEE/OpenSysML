package export_test

import (
	"cmp"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A flow or an assignment reads back from the element form under either id form. The -interchange
// form records no spelling, so a flow reads back from it with the `from` its source may leave out.
func TestFlowAndAssignmentReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    part def Q { attribute v : ScalarValues::Integer; }
    part def A { out attribute v : ScalarValues::Integer; part q : Q; }
    part def B { in attribute v : ScalarValues::Integer; }
    part c {
        part a : A;
        part b : B;
        %FLOW%
    }
    action act {
        in n : ScalarValues::Integer;
        attribute x : ScalarValues::Integer;
        part a : A;
        %ASSIGN%
    }
}
`
	const body = " { attribute : ScalarValues::Integer; }"
	for _, row := range []struct{ name, flow, assign, direct, interchange string }{
		{name: "flow between features", flow: "flow a.v to b.v;", interchange: "flow from a.v to b.v;"},
		{name: "flow from a nested feature", flow: "flow a.q.v to b.v;", interchange: "flow from a.q.v to b.v;"},
		{name: "named flow", flow: "flow f from a.v to b.v;"},
		{name: "succession flow", flow: "succession flow a.v to b.v;", interchange: "succession flow from a.v to b.v;"},
		{name: "flow with a body", flow: "flow f from a.v to b.v" + body, direct: "flow f from a.v to b.v {", interchange: "flow f from a.v to b.v {"},
		{name: "flow of a payload with a body", flow: "flow f of Q from a.v to b.v" + body, direct: "flow f of Q from a.v to b.v {", interchange: "flow f of Q from a.v to b.v {"},
		{name: "flow of a named payload with a body", flow: "flow of p : Q from a.v to b.v" + body, direct: "flow of p : Q from a.v to b.v {", interchange: "flow of p : Q from a.v to b.v {"},
		{name: "assign a feature", assign: "assign x := n;"},
		{name: "assign a nested feature", assign: "assign a.q.v := n;"},
		{name: "assign an expression", assign: "assign a.q.v := n + 1;"},
		{name: "named assignment", assign: "action s assign x := n;"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			direct := cmp.Or(row.direct, row.flow+row.assign)
			interchange := cmp.Or(row.interchange, direct)
			src := []byte(strings.NewReplacer("%FLOW%", row.flow, "%ASSIGN%", row.assign).Replace(model))
			for name, form := range map[string]struct {
				options convert.Options
				want    string
			}{
				"default":                {want: direct},
				"default with uuids":     {options: convert.Options{ID: export.IDUUID}, want: direct},
				"interchange":            {options: convert.Options{Interchange: true}, want: interchange},
				"interchange with uuids": {options: convert.Options{Interchange: true, ID: export.IDUUID}, want: interchange},
			} {
				document, err := convert.ConvertWith("m.sysml", src, convert.FormatSysML, convert.FormatAPIJSON, form.options)
				if err != nil {
					t.Fatalf("%s: to api-json: %v", name, err)
				}
				back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
				if err != nil {
					t.Errorf("%s: read back: %v", name, err)
					continue
				}
				if !strings.Contains(string(back), form.want) {
					t.Errorf("%s: the notation read back should state %q\n%s", name, form.want, back)
				}
			}
		})
	}
}

// An assignment whose body declares an initialized parameter, owned through a ParameterMembership
// as another writer states it, reads back: the body parameter's value is no operand of the head.
func TestAssignmentWithAnInitializedBodyParameterReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    action act {
        in n : ScalarValues::Integer;
        attribute x : ScalarValues::Integer;
        action s assign x := n { in q : ScalarValues::Integer = 2; }
    }
}
`
	document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	restated := 0
	for _, element := range elements {
		owned, _ := element["ownedRelatedElement"].([]any)
		if element["@type"] != "FeatureMembership" || len(owned) != 1 {
			continue
		}
		if byID[owned[0].(map[string]any)["@id"].(string)]["declaredName"] == "q" {
			element["@type"] = "ParameterMembership"
			restated++
		}
	}
	if restated != 1 {
		t.Fatalf("%d memberships own the body parameter q, want 1", restated)
	}
	document, err = json.Marshal(elements)
	if err != nil {
		t.Fatal(err)
	}
	back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	for _, want := range []string{"action s assign x := n {", "q : ScalarValues::Integer = 2;"} {
		if !strings.Contains(string(back), want) {
			t.Errorf("the notation read back should state %q\n%s", want, back)
		}
	}
}

// An alias an assignment's body declares is a named Membership, not the feature the assignment
// writes: the head's operands read back from interchange, and only the alias is refused.
func TestAssignmentBodyAliasIsNoSecondTargetFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    action act {
        attribute x : ScalarValues::Integer;
        attribute z : ScalarValues::Integer;
        assign x := 1 { alias y for z; }
    }
}
`
	document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
	if err == nil {
		if !strings.Contains(string(back), "assign x := 1 {") {
			t.Errorf("the notation read back should state the assignment and its body\n%s", back)
		}
		return
	}
	if strings.Contains(err.Error(), "sysx:target") || !strings.Contains(err.Error(), "P::act::z") {
		t.Errorf("the assignment's operands should read back, leaving the alias's reference to refuse: %v", err)
	}
}
