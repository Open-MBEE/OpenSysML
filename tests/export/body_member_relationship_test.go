package export_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A relationship element an expression body's member owns is checked against the member's
// collapsed properties as a plain member's is: a graph in which the two disagree is refused.
func TestBodyMemberRelationshipDisagreementIsRefused(t *testing.T) {
	t.Parallel()
	const src = "package R {\n    attribute def T;\n    attribute def U;\n    attribute s : T;\n    attribute r : T;\n" +
		"    calc def F {\n        in g;\n        return : ScalarValues::Integer;\n    }\n" +
		"    action def A {\n        attribute x : ScalarValues::Integer;\n        attribute p : T subsets s redefines r;\n" +
		"        assign x := F({ attribute a : T subsets s redefines r = 1; a });\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	graph := string(withoutLayout(t, turtle))
	if back, err := convert.Convert("m.ttl", []byte(graph), convert.FormatTurtle, convert.FormatSysML); err != nil || string(back) != src {
		t.Fatalf("the unedited graph: %v\n%s", err, back)
	}
	body := regexp.MustCompile(`(?m)^(expr:\S*_pm0)$`).FindString(graph)
	if body == "" {
		t.Fatalf("the graph states no body member:\n%s", graph)
	}
	relationships := map[string]struct{ target, source string }{
		"ft0": {"R__T", "typedFeature"}, "ss0": {"R__s", "subsettingFeature"}, "rd0": {"R__r", "redefiningFeature"},
	}
	// edit rewrites the statements of one subject, which end at the first " .\n" after it.
	edit := func(t *testing.T, subject string, rewrite func(block string) string) string {
		start := strings.Index(graph, "\n"+subject+"\n")
		if start < 0 {
			t.Fatalf("the graph does not state %s", subject)
		}
		end := start + strings.Index(graph[start:], " .\n")
		edited := rewrite(graph[start:end])
		if edited == graph[start:end] {
			t.Fatalf("the edit leaves %s as it was:\n%s", subject, edited)
		}
		return graph[:start] + edited + graph[end:]
	}
	cells := []struct {
		name string
		edit func(t *testing.T, member string) string
	}{
		{"type list names another type", func(t *testing.T, member string) string {
			return edit(t, member, func(b string) string {
				return strings.Replace(b, "sysml:type elmt:R__T ;", "sysml:type elmt:R__U ;", 1)
			})
		}},
	}
	for _, rel := range []string{"ft0", "ss0", "rd0"} {
		r := relationships[rel]
		toPackage := func(t *testing.T, member string) string {
			return edit(t, member+"_"+rel, func(b string) string {
				b = strings.ReplaceAll(b, "elmt:"+r.target+" ", "elmt:R ")
				return strings.ReplaceAll(b, `\"@id\":\"`+r.target+`\"`, `\"@id\":\"R\"`)
			})
		}
		missing := func(t *testing.T, member string) string {
			return edit(t, member+"_"+rel, func(b string) string {
				b = regexp.MustCompile(`(?m)^    sysml:\w+ elmt:`+r.target+" ;\n").ReplaceAllString(b, "")
				b = strings.ReplaceAll(b, ", elmt:"+r.target, "")
				return strings.ReplaceAll(b, `,{\"@id\":\"`+r.target+`\"}`, "")
			})
		}
		wrongSource := func(t *testing.T, member string) string {
			return edit(t, member+"_"+rel, func(b string) string {
				return strings.Replace(b, "sysml:"+r.source+" "+member+" ;", "sysml:"+r.source+" elmt:R__A__x ;", 1)
			})
		}
		cells = append(cells, []struct {
			name string
			edit func(t *testing.T, member string) string
		}{{rel + " target is a package", toPackage}, {rel + " source end is another element", wrongSource}}...)
		if rel != "ft0" {
			cells = append(cells, struct {
				name string
				edit func(t *testing.T, member string) string
			}{rel + " target is missing", missing})
		}
	}
	for _, cell := range cells {
		for _, member := range []struct{ name, subject string }{{"plain", "elmt:R__A__p"}, {"body", body}} {
			t.Run(member.name+" "+cell.name, func(t *testing.T) {
				edited := []byte(cell.edit(t, member.subject))
				if back, err := convert.Convert("m.ttl", edited, convert.FormatTurtle, convert.FormatSysML); err == nil {
					t.Errorf("turtle: converted a graph whose relationship disagrees with its member:\n%s", back)
				}
				elements, err := convert.Convert("m.ttl", edited, convert.FormatTurtle, convert.FormatAPIJSON)
				if err != nil {
					return
				}
				if back, err := convert.Convert("m.json", elements, convert.FormatAPIJSON, convert.FormatSysML); err == nil {
					t.Errorf("api-json: converted a graph whose relationship disagrees with its member:\n%s", back)
				}
			})
		}
	}
}
