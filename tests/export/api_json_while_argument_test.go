package export_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A `loop` owns an empty ReferenceUsage as its first parameter (SysML v2 § 8.2.2.17.7, WhileLoopNode
// and EmptyParameterMember), so deriveWhileLoopActionUsageWhileArgument (§ 8.3.17.19) gives null, and
// a `while` gives the Expression written. The normative SysML.json refuses the null (§ 8.3.17.19
// declares the property with multiplicity 1), which the schema baseline records.
func TestWhileArgumentOfLoopAndWhileForms(t *testing.T) {
	t.Parallel()
	for fixture, want := range map[string][]string{
		"irregular_layout.sysml":   {"while OperatorExpression until null"},
		"loop_scopes.sysml":        {"while null until FeatureChainExpression", "while FeatureChainExpression until FeatureChainExpression", "while null until FeatureChainExpression"},
		"loops_conditionals.sysml": {"while OperatorExpression until null", "while null until null", "while null until OperatorExpression"},
	} {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join("testdata", "convert", fixture)
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			document, err := convert.ConvertWith(path, source, convert.FormatSysML, convert.FormatAPIJSON,
				convert.Options{Interchange: true, ID: export.IDUUID})
			if err != nil {
				t.Fatal(err)
			}
			var elements []map[string]json.RawMessage
			if err := json.Unmarshal(document, &elements); err != nil {
				t.Fatal(err)
			}
			metaclassByID := map[string]string{}
			for _, element := range elements {
				var id, metaclass string
				if err := json.Unmarshal(element["@id"], &id); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(element["@type"], &metaclass); err != nil {
					t.Fatal(err)
				}
				metaclassByID[id] = metaclass
			}
			argument := func(element map[string]json.RawMessage, property string) string {
				value, stated := element[property]
				if !stated {
					return "absent"
				}
				var reference *struct {
					ID string `json:"@id"`
				}
				if err := json.Unmarshal(value, &reference); err != nil {
					t.Fatalf("%s: %v", property, err)
				}
				if reference == nil {
					return "null"
				}
				return metaclassByID[reference.ID]
			}
			var got []string
			for _, element := range elements {
				if string(element["@type"]) != `"WhileLoopActionUsage"` {
					continue
				}
				got = append(got, "while "+argument(element, "whileArgument")+" until "+argument(element, "untilArgument"))
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("the loops in source order state\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}
