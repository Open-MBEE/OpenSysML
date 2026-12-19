package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

const actionNodeKeywordModel = "package R {\n    metadata def M;\n    part x;\n    action def A {\n" +
	"        attribute v = 0;\n%s    }\n}\n"

// A user keyword before an action node is a metadata usage the node owns, as before any member
// (SysML.xtext ActionNodePrefix): the API form exports it and the graph alone writes it back.
func TestActionNodeUserKeywordIsExported(t *testing.T) {
	t.Parallel()
	for _, member := range []string{
		"#M fork f;", "#M join j;", "#M merge m;", "#M decide d;", "#M send x;", "#M assign v := 1;",
		"#M terminate;", "#M if true {\n        }", "#M while true {\n        }",
		"#M for i in (1, 2) {\n        }", "#M loop {\n        }",
		// In the body a succession's target carries, read as the bare node is.
		"action a;\n        action b;\n        first a then b {\n            #M send x;\n        }",
		"action a;\n        action b;\n        first a then b {\n            #M if true {\n            }\n        }",
	} {
		t.Run(member, func(t *testing.T) {
			src := strings.Replace(actionNodeKeywordModel, "%s", "        "+member+"\n", 1)
			document, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
			if err != nil {
				t.Fatalf("to api-json: %v", err)
			}
			var elements []map[string]json.RawMessage
			if err := json.Unmarshal(document, &elements); err != nil {
				t.Fatalf("api-json: %v", err)
			}
			var usages int
			for _, element := range elements {
				if string(element["@type"]) == `"MetadataUsage"` {
					usages++
				}
			}
			if usages != 1 {
				t.Errorf("MetadataUsage elements: %d, want 1", usages)
			}
			sourceTextFreeRoundTrip(t, src)
		})
	}
}

// `#M package R { }` in a definition body states its authored text from the keyword on.
func TestUserKeywordNestedPackageStatesItsSourceText(t *testing.T) {
	t.Parallel()
	const src = "package R {\n    metadata def M;\n    part def D {\n        #M package Q { }\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if !strings.Contains(string(turtle), `sysx:sourceText "        #M package Q { }\n"`) {
		t.Errorf("no sysx:sourceText states the nested package:\n%s", turtle)
	}
}
