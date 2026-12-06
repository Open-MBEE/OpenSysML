package export_test

import (
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// TestAPIJSONStatesACaseObjectiveRequirement: a case's objectiveRequirement is the requirement
// usage its ObjectiveMembership owns (SysML 8.3.22.2 deriveCaseDefinitionObjectiveRequirement,
// 8.3.22.3 deriveCaseUsageObjectiveRequirement), whether the objective redefines the library's or not.
// An objective redefines the objective of every case its owner specializes (SysML 8.3.21.9
// checkRequirementUsageObjectiveRedefinition), so one naming only A's still replaces B's.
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
		"Left": "ol", "Right": "or", "Diamond": "od"}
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
			if len(raw) != 0 && string(raw) != "null" {
				t.Errorf("%s objectiveRequirement = %s, want none", name, raw)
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
