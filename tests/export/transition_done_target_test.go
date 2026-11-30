package export_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A transition to `done` goes to the done its state inherits, States::StateAction::done, which redefines
// Action's (KerML 1.0 §8.3.3.1.10): its target and its succession's related features state it (SysML 2.0 §8.3.18.9).
func TestTransitionToDoneTargetsTheStatesDone(t *testing.T) {
	const src = `package P {
	state def Machine { state s2; transition first s2 then done; }
	state def Stated { state s2; succession first s2 then done; }
	action def Act { action a; succession first a then done; }
}
`
	out, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("decode: %v", err)
	}
	byID := map[string]map[string]any{}
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	ids := func(value any) []string {
		var out []string
		switch v := value.(type) {
		case map[string]any:
			out = append(out, fmt.Sprint(v["@id"]))
		case []any:
			for _, item := range v {
				out = append(out, fmt.Sprint(item.(map[string]any)["@id"]))
			}
		}
		return out
	}
	ownerName := func(element map[string]any) string {
		owner, _ := element["owner"].(map[string]any)
		name, _ := byID[fmt.Sprint(owner["@id"])]["name"].(string)
		return name
	}
	// The stated successions name the library features outright: the state's done and the action's.
	done := map[string]string{}
	var transition, owned map[string]any
	for _, element := range elements {
		switch element["@type"] {
		case "SuccessionAsUsage":
			if owner := ownerName(element); owner == "Stated" || owner == "Act" {
				if targets := ids(element["targetFeature"]); len(targets) == 1 {
					done[owner] = targets[0]
				}
			} else {
				owned = element
			}
		case "TransitionUsage":
			transition = element
		}
	}
	if done["Stated"] == "" || done["Act"] == "" || done["Stated"] == done["Act"] || byID[done["Stated"]] != nil {
		t.Fatalf("the stated successions target %q and %q, want the state's and the action's library done", done["Stated"], done["Act"])
	}
	if transition == nil || owned == nil {
		t.Fatalf("no transition with its succession in the export")
	}
	source := ids(owned["sourceFeature"])
	if len(source) != 1 || byID[source[0]]["name"] != "s2" {
		t.Fatalf("the transition's succession leaves %v, want s2", source)
	}
	want := map[string]string{
		"relatedFeature": fmt.Sprint([]string{source[0], done["Stated"]}),
		"relatedElement": fmt.Sprint([]string{source[0], done["Stated"]}),
		"targetFeature":  fmt.Sprint([]string{done["Stated"]}),
		"target":         fmt.Sprint([]string{done["Stated"]}),
	}
	for property, expected := range want {
		if got := fmt.Sprint(ids(owned[property])); got != expected {
			t.Errorf("succession %s = %s, want %s", property, got, expected)
		}
	}
	if got := fmt.Sprint(ids(transition["target"])); got != want["target"] {
		t.Errorf("transition target = %s, want %s", got, want["target"])
	}

	ttl, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to ttl: %v", err)
	}
	back, err := convert.Convert("m.ttl", ttl, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	if !strings.Contains(string(back), "transition first s2 then done;") {
		t.Errorf("the transition does not read back as written:\n%s", back)
	}
}

// A state body's `then done;` after a state is a TargetTransitionUsage whose end references `done` by name
// (SysML 2.0 §8.2.2.18.1): a transition to the done the state inherits, declaring no feature, unless the body declares one.
func TestStateBodyThenDoneIsATransitionToTheStatesDone(t *testing.T) {
	const src = `package P {
	state def M { state s2; then done; }
	state def Stated { state s2; succession first s2 then done; }
	state def Local { state done; state s3; then done; }
}
`
	out, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("decode: %v", err)
	}
	byID := map[string]map[string]any{}
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	ids := func(value any) []string {
		var out []string
		switch v := value.(type) {
		case map[string]any:
			out = append(out, fmt.Sprint(v["@id"]))
		case []any:
			for _, item := range v {
				out = append(out, fmt.Sprint(item.(map[string]any)["@id"]))
			}
		}
		return out
	}
	owner := func(element map[string]any) map[string]any {
		ref, _ := element["owner"].(map[string]any)
		return byID[fmt.Sprint(ref["@id"])]
	}
	var statesDone string
	transitions := map[string]map[string]any{}
	for _, element := range elements {
		name, _ := owner(element)["name"].(string)
		switch element["@type"] {
		case "SuccessionAsUsage":
			if name == "Stated" {
				statesDone = fmt.Sprint(ids(element["targetFeature"]))
			} else if name == "M" || name == "Local" {
				t.Errorf("%s owns a bare succession, want its transition to own it", name)
			}
		case "TransitionUsage":
			transitions[name] = element
		}
		if element["name"] == "done" && name == "M" {
			t.Errorf("M declares a %s named done, want none", element["@type"])
		}
	}
	if statesDone == "[]" || statesDone == "" {
		t.Fatalf("the stated succession targets no library done")
	}
	local := ""
	for _, element := range elements {
		if element["name"] == "done" && owner(element)["name"] == "Local" {
			local = fmt.Sprint([]string{fmt.Sprint(element["@id"])})
		}
	}
	for name, want := range map[string]string{"M": statesDone, "Local": local} {
		transition := transitions[name]
		if transition == nil {
			t.Errorf("%s owns no transition for its `then done;`", name)
			continue
		}
		if got := fmt.Sprint(ids(transition["target"])); got != want {
			t.Errorf("%s transition target = %s, want %s", name, got, want)
		}
		successions := ids(transition["succession"])
		if len(successions) != 1 {
			t.Errorf("%s transition owns successions %v, want one", name, successions)
			continue
		}
		succession := byID[successions[0]]
		if got := fmt.Sprint(ids(succession["targetFeature"])); got != want {
			t.Errorf("%s succession targetFeature = %s, want %s", name, got, want)
		}
		if related := ids(succession["relatedFeature"]); len(related) != 2 || fmt.Sprint(related[1:]) != want {
			t.Errorf("%s succession relatedFeature = %v, want its source and %s", name, related, want)
		}
	}

	ttl, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to ttl: %v", err)
	}
	back, err := convert.Convert("m.ttl", ttl, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	if !strings.Contains(string(back), "state def M { state s2; then done; }") {
		t.Errorf("the state body does not read back as written:\n%s", back)
	}
}

// After `entry`, `do` or `exit`, a state body's `then done;` is a succession the state owns whose target end, an unnamed
// ReferenceUsage, references the done the state inherits (KerML 1.0 §8.3.4.5.3); it adds no `done` member to the body.
func TestStateSubactionThenDoneTargetsTheStatesDone(t *testing.T) {
	bodies := map[string]string{
		"entry":        "entry; then done;",
		"entry action": "entry action e; then done;",
		"do":           "do action d; then done;",
		"exit":         "exit action x; then done;",
	}
	for form, body := range bodies {
		t.Run(form, func(t *testing.T) {
			src := "package P {\n\tstate def M { " + body + " }\n\tstate def Stated { state s2; succession first s2 then done; }\n" +
				"\tstate def Local { state done; " + body + " }\n}\n"
			out, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
			if err != nil {
				t.Fatalf("to api-json: %v", err)
			}
			var elements []map[string]any
			if err := json.Unmarshal(out, &elements); err != nil {
				t.Fatalf("decode: %v", err)
			}
			byID := map[string]map[string]any{}
			for _, element := range elements {
				byID[element["@id"].(string)] = element
			}
			ids := func(value any) []string {
				var out []string
				switch v := value.(type) {
				case map[string]any:
					out = append(out, fmt.Sprint(v["@id"]))
				case []any:
					for _, item := range v {
						out = append(out, fmt.Sprint(item.(map[string]any)["@id"]))
					}
				}
				return out
			}
			ownerName := func(element map[string]any) string {
				ref, _ := element["owner"].(map[string]any)
				name, _ := byID[fmt.Sprint(ref["@id"])]["name"].(string)
				return name
			}
			want := map[string]string{}
			successions := map[string]map[string]any{}
			for _, element := range elements {
				owner := ownerName(element)
				switch {
				case element["@type"] == "SuccessionAsUsage" && owner == "Stated":
					if targets := ids(element["targetFeature"]); len(targets) == 1 && byID[targets[0]] == nil {
						want["M"] = targets[0]
					}
				case element["@type"] == "SuccessionAsUsage":
					successions[owner] = element
				case element["name"] == "done" && owner == "M":
					t.Errorf("M declares a %s named done, want none", element["@type"])
				case element["name"] == "done" && owner == "Local":
					want["Local"] = fmt.Sprint(element["@id"])
				}
			}
			if want["M"] == "" || want["Local"] == "" {
				t.Fatalf("no library done stated (%q) or no declared done (%q)", want["M"], want["Local"])
			}
			for _, state := range []string{"M", "Local"} {
				succession := successions[state]
				if succession == nil {
					t.Errorf("%s owns no succession for its `then done;`", state)
					continue
				}
				done := fmt.Sprint([]string{want[state]})
				related := ids(succession["relatedFeature"])
				if len(related) != 2 || fmt.Sprint(related[1:]) != done || fmt.Sprint(ids(succession["targetFeature"])) != done {
					t.Errorf("%s succession relates %v and targets %v, want its source and %s", state, related, ids(succession["targetFeature"]), done)
				}
				ends := ids(succession["connectorEnd"])
				if len(ends) != 2 {
					t.Errorf("%s succession has ends %v, want two", state, ends)
					continue
				}
				end := byID[ends[1]]
				if end["@type"] != "ReferenceUsage" || end["declaredName"] != nil {
					t.Errorf("%s target end is a %v named %v, want an unnamed ReferenceUsage", state, end["@type"], end["declaredName"])
				}
				var referenced []string
				for _, id := range ids(end["ownedRelationship"]) {
					if rel := byID[id]; rel["@type"] == "ReferenceSubsetting" {
						referenced = append(referenced, ids(rel["referencedFeature"])...)
					}
				}
				if fmt.Sprint(referenced) != done {
					t.Errorf("%s target end references %v, want %s", state, referenced, done)
				}
			}
			ttl, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to ttl: %v", err)
			}
			back, err := convert.Convert("m.ttl", ttl, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			if !strings.Contains(string(back), "state def M { "+body+" }") {
				t.Errorf("the state body does not read back as written:\n%s", back)
			}
		})
	}
}
