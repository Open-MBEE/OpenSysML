package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A branch of `if` written as `action a { … }` is the ActionUsage the IfActionUsage owns through a
// ParameterMembership (SysML v2 § 8.2.2.17.7, ActionBodyParameterMember and ActionBodyParameter),
// and an `else if` is the IfActionUsage owned so (IfNodeParameterMember): neither sits inside an
// unnamed action standing for the branch.
func TestIfBranchParameterIsTheActionWritten(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, model string
		want        []string
	}{
		{
			name:  "named branches",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 action inc { perform q; } else action dec { } }\n}\n",
			want:  []string{"OperatorExpression ", "ActionUsage inc", "ActionUsage dec"},
		},
		{
			name:  "else if",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 { perform q; } else if x > 0 action low { } }\n}\n",
			want:  []string{"OperatorExpression ", "ActionUsage ", "IfActionUsage "},
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			for name, options := range map[string]convert.Options{
				"default":                {},
				"default with uuids":     {ID: export.IDUUID},
				"interchange":            {Interchange: true},
				"interchange with uuids": {Interchange: true, ID: export.IDUUID},
			} {
				document, err := convert.ConvertWith("m.sysml", []byte(row.model), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("%s: to api-json: %v", name, err)
				}
				var elements []map[string]json.RawMessage
				if err := json.Unmarshal(document, &elements); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				byID := map[string]map[string]json.RawMessage{}
				for _, element := range elements {
					byID[ifBranchString(element["@id"])] = element
				}
				var got []string
				for _, element := range elements {
					if ifBranchString(element["@type"]) != "IfActionUsage" || len(got) > 0 {
						continue
					}
					var relationships []map[string]string
					if err := json.Unmarshal(element["ownedRelationship"], &relationships); err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					for _, relationship := range relationships {
						membership := byID[relationship["@id"]]
						if metaclass := ifBranchString(membership["@type"]); metaclass != "ParameterMembership" {
							t.Errorf("%s: the if action owns a %s, and its parts are parameters", name, metaclass)
						}
						var parameter map[string]string
						if err := json.Unmarshal(membership["ownedMemberParameter"], &parameter); err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						owned := byID[parameter["@id"]]
						got = append(got, ifBranchString(owned["@type"])+" "+ifBranchString(owned["declaredName"]))
					}
				}
				if len(got) != len(row.want) {
					t.Errorf("%s: the if action's parameters are %q, want %q", name, got, row.want)
					continue
				}
				for i := range got {
					if got[i] != row.want[i] {
						t.Errorf("%s: the if action's parameters are %q, want %q", name, got, row.want)
						break
					}
				}
			}
		})
	}
}

func ifBranchString(raw json.RawMessage) string {
	var text string
	_ = json.Unmarshal(raw, &text)
	return text
}

// `( 'action' UsageDeclaration? )? '{' ActionBodyItem* '}'` (SysML v2 § 8.2.2.17.7) makes a branch
// written `action { … }` the element `{ … }` is: the default form reads back the keyword its
// recorded spelling holds, and -interchange, which records no spelling, reads back the braces.
func TestUnnamedActionBranchReadsBackAsItsBraces(t *testing.T) {
	t.Parallel()
	const model = "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 action { perform q; } }\n}\n"
	for name, row := range map[string]struct {
		options convert.Options
		want    string
	}{
		"default":                {convert.Options{}, "if x > 1 action {"},
		"interchange":            {convert.Options{Interchange: true}, "if x > 1 {"},
		"interchange with uuids": {convert.Options{Interchange: true, ID: export.IDUUID}, "if x > 1 {"},
	} {
		document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, row.options)
		if err != nil {
			t.Fatalf("%s: to api-json: %v", name, err)
		}
		back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
		if err != nil {
			t.Errorf("%s: read back: %v", name, err)
			continue
		}
		if !strings.Contains(string(back), row.want) {
			t.Errorf("%s: the notation read back should state %q\n%s", name, row.want, back)
		}
	}
}

// The `if` after `else` is the conditional's parameter (SysML v2 § 8.2.2.17.7,
// `IfNodeParameterMember : ParameterMembership = ownedRelatedElement += IfNode`), so it is an
// input held by reference like the written branches beside it, and the notation read back does
// not spell that direction out.
func TestElseIfIsAnInputParameter(t *testing.T) {
	t.Parallel()
	const model = "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 { perform q; } else if x > 0 action low { } }\n}\n"
	for name, options := range map[string]convert.Options{
		"default":                {},
		"default with uuids":     {ID: export.IDUUID},
		"interchange":            {Interchange: true},
		"interchange with uuids": {Interchange: true, ID: export.IDUUID},
	} {
		document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: to api-json: %v", name, err)
		}
		var elements []map[string]json.RawMessage
		if err := json.Unmarshal(document, &elements); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		nested := 0
		for _, element := range elements {
			if ifBranchString(element["@type"]) != "IfActionUsage" || !ifBranchOwnedByIf(elements, element) {
				continue
			}
			nested++
			if got := ifBranchString(element["direction"]); got != "in" {
				t.Errorf("%s: the `if` after `else` has direction %q, want in", name, got)
			}
			if got := string(element["isComposite"]); got != "false" {
				t.Errorf("%s: the `if` after `else` has isComposite %s, want false", name, got)
			}
			if got := string(element["isReference"]); got != "true" {
				t.Errorf("%s: the `if` after `else` has isReference %s, want true", name, got)
			}
			for _, property := range []string{"isVariable", "mayTimeVary"} {
				if got := string(element[property]); got != "true" {
					t.Errorf("%s: the `if` after `else` has %s %s, want true", name, property, got)
				}
			}
		}
		if nested != 1 {
			t.Errorf("%s: %d `if` actions are owned by another, want 1", name, nested)
		}
		back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
		if err != nil {
			t.Errorf("%s: read back: %v", name, err)
			continue
		}
		if !strings.Contains(string(back), "else if x > 0") {
			t.Errorf("%s: the notation read back should state `else if x > 0`\n%s", name, back)
		}
	}
}

// ifBranchOwnedByIf reports whether the element's owner is itself an IfActionUsage.
func ifBranchOwnedByIf(elements []map[string]json.RawMessage, element map[string]json.RawMessage) bool {
	var owner map[string]string
	if err := json.Unmarshal(element["owner"], &owner); err != nil {
		return false
	}
	for _, candidate := range elements {
		if ifBranchString(candidate["@id"]) == owner["@id"] {
			return ifBranchString(candidate["@type"]) == "IfActionUsage"
		}
	}
	return false
}
