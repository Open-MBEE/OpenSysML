package convert

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModelSourceConvertsAPIJSONAndReturnsWarnings(t *testing.T) {
	path := filepath.Join("..", "..", "..", "tests", "export", "testdata", "interchange", "library_identity.toolkit.full.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var warnings []string
	text, language, err := ModelSource(path, data, func(message string) {
		warnings = append(warnings, message)
	})
	if err != nil {
		t.Fatal(err)
	}
	if language != "sysml" {
		t.Fatalf("API JSON was read as %q notation, want sysml", language)
	}
	if !strings.Contains(string(text), "library package DocumentLibrary") {
		t.Fatalf("converted source does not contain the document-defined library package:\n%s", text)
	}
	if len(warnings) == 0 {
		t.Fatal("expected a warning for the stale library identity")
	}
}

func TestModelSourceLeavesOtherFormatsUnchanged(t *testing.T) {
	data := []byte("not a model")
	for _, name := range []string{"model.sysml", "model.kerml", "model.xmi", "model", "notes.txt"} {
		text, language, err := ModelSource(name, data, nil)
		if err != nil {
			t.Fatal(err)
		}
		if language != "" || string(text) != string(data) {
			t.Fatalf("ModelSource(%s) returned %q as %q; want the original bytes and no language", name, text, language)
		}
	}
}

// graphOf writes a model in the notation as one of the graph formats.
func graphOf(t *testing.T, name, notation string, to Format) []byte {
	t.Helper()
	data, err := Convert(name, []byte(notation), FormatSysML, to)
	if err != nil {
		t.Fatalf("%s to %s: %v", name, to, err)
	}
	return data
}

func TestModelSourceConvertsTurtleByEitherExtension(t *testing.T) {
	turtle := graphOf(t, "m.sysml", "package P { part def A; part a : A; }\n", FormatTurtle)
	for _, name := range []string{"m.ttl", "m.turtle", "M.TTL"} {
		text, language, err := ModelSource(name, turtle, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if language != "sysml" || !strings.Contains(string(text), "part a : A;") {
			t.Fatalf("%s read as %q:\n%s", name, language, text)
		}
	}
}

func TestModelNotationNamesTheGrammarOfAKerMLGraph(t *testing.T) {
	const kerml = "package P { class C; feature f : C; }\n"
	for _, to := range []Format{FormatTurtle, FormatAPIJSON} {
		text, language, err := ModelNotation("m", graphOf(t, "m.kerml", kerml, to), to, nil)
		if err != nil {
			t.Fatalf("%s: %v", to, err)
		}
		if language != "kerml" || !strings.Contains(string(text), "feature f : C;") {
			t.Fatalf("%s read as %q:\n%s", to, language, text)
		}
	}
}

func TestModelNotationReportsAMalformedGraphAsASyntaxError(t *testing.T) {
	for from, data := range map[Format]string{
		FormatAPIJSON: `[{"@type": "Package"`,
		FormatTurtle:  "@prefix sysml: <https://example.org/> .\n<urn:a> sysml:b",
	} {
		_, _, err := ModelNotation("m", []byte(data), from, nil)
		var syntax *SyntaxError
		if !errors.As(err, &syntax) || syntax.Name != "m" {
			t.Fatalf("%s: error = %v, want a SyntaxError naming m", from, err)
		}
	}
}

func TestModelNotationRefusesAFormatThatIsNotAGraph(t *testing.T) {
	for _, from := range []Format{FormatSysML, FormatXMI, FormatFMU} {
		if _, _, err := ModelNotation("m", []byte("package P;"), from, nil); err == nil {
			t.Fatalf("%s was read as a graph", from)
		}
	}
}
