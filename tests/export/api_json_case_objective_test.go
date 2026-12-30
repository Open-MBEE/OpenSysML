package export_test

import (
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A case's objectiveRequirement is the requirement usage its ObjectiveMembership owns (SysML 8.3.22.2,
// 8.3.22.3); an objective naming one general's in a clause still replaces every general's (8.3.21.9).
func TestAPIJSONStatesACaseObjectiveRequirement(t *testing.T) {
	t.Parallel()
	const source = `package P {
    requirement def R;
    case def CD { objective declared : R; }
    case redefining specializes Cases::cases {
        subject subj redefines Cases::Case::subj;
        objective obj redefines Cases::Case::obj;
    }
    case bare;
    case def A { objective oa; }
    case def B { objective ob; }
    case def Mixed specializes A, B { objective oc redefines A::oa; }
    case def Left specializes A { objective ol redefines A::oa; }
    case def Right specializes A { objective or redefines A::oa; }
    case def Diamond specializes Left, Right { objective od redefines Left::ol; }
    case mixedUsage : A, B { objective ou redefines A::oa; }
}
`
	_, elements := interchangeElementsOf(t, source, export.APIJSONOptions{})
	text := func(element map[string]json.RawMessage, key string) string {
		var value string
		_ = json.Unmarshal(element[key], &value)
		return value
	}
	requirementID := map[string]string{}
	for _, element := range elements {
		if text(element, "@type") == "RequirementUsage" {
			requirementID[text(element, "declaredName")] = text(element, "@id")
		}
	}
	want := map[string]string{"CD": "declared", "redefining": "obj", "bare": "", "A": "oa", "B": "ob", "Mixed": "oc",
		"Left": "ol", "Right": "or", "Diamond": "od", "mixedUsage": "ou"}
	seen := 0
	for _, element := range elements {
		objective, isCase := want[text(element, "declaredName")]
		if metaclass := text(element, "@type"); !isCase || (metaclass != "CaseUsage" && metaclass != "CaseDefinition") {
			continue
		}
		seen++
		name := text(element, "declaredName")
		var got struct {
			ID string `json:"@id"`
		}
		raw := element["objectiveRequirement"]
		if objective == "" {
			// A case declaring no objective inherits the library's (SysML 9.2.14.2.2 Cases::Case::obj).
			if err := json.Unmarshal(raw, &got); err != nil || got.ID != libraryID(t, "Cases::Case::obj") {
				t.Errorf("%s objectiveRequirement = %s, want the id of Cases::Case::obj", name, raw)
			}
			continue
		}
		if err := json.Unmarshal(raw, &got); err != nil || got.ID == "" || got.ID != requirementID[objective] {
			t.Errorf("%s objectiveRequirement = %s, want the id of %s (%s)", name, raw, objective, requirementID[objective])
		}
	}
	if seen != len(want) {
		t.Fatalf("found %d of the %d cases", seen, len(want))
	}
}
