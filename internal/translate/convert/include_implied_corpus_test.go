package convert

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// impliedCount is how many elements of graph state Relationship::isImplied true.
func impliedCount(graph *rdf.Graph) int {
	var n int
	for _, subject := range graph.Subjects() {
		if graph.BoolValue(subject, rdf.SysML+"isImplied") {
			n++
		}
	}
	return n
}

// Over tests/testdata the included output keeps each default element under its id, holds as many implied
// relationships in both id forms, flags each one's owner, and reads back as the default output does.
func TestIncludedOutputOverTestdata(t *testing.T) {
	root := filepath.Join("..", "..", "..", "tests", "testdata")
	var models, included int
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".sysml") && !strings.HasSuffix(path, ".kerml") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		inputs := []Input{{Name: path, Data: data}}
		plain, err := ModelGraph(inputs, Options{})
		if err != nil {
			// The conversion refuses the model in either mode.
			return nil
		}
		models++
		graph, err := ModelGraph(inputs, Options{IncludeImplied: true})
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		for _, subject := range plain.Subjects() {
			// The library elements a graph names follow its inherited memberships, which the implied redefinitions change.
			if !export.LibraryReference(plain, subject) && plain.Type(subject) != graph.Type(subject) {
				t.Errorf("%s: <%s> is a %s by default and a %s with the option", path, subject.Value, plain.Type(subject), graph.Type(subject))
			}
		}
		for _, subject := range graph.Subjects() {
			if !graph.BoolValue(subject, rdf.SysML+"isImplied") {
				continue
			}
			included++
			owner, ok := graph.Object(subject, rdf.SysML+"owningRelatedElement")
			if !ok {
				owner, ok = graph.Object(subject, rdf.SysML+"owningRelationship")
			}
			if !ok || graph.Type(owner) == "" || !graph.BoolValue(owner, rdf.SysML+"isImpliedIncluded") {
				t.Errorf("%s: the implied <%s> has no owner stating isImpliedIncluded", path, subject.Value)
			}
		}
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			plain, err := ModelGraph(inputs, Options{ID: id})
			if err != nil {
				continue
			}
			form, err := ModelGraph(inputs, Options{IncludeImplied: true, ID: id})
			if err != nil {
				t.Errorf("%s: id form %v: %v", path, id, err)
				continue
			}
			if got, want := impliedCount(form), impliedCount(graph); got != want {
				t.Errorf("%s: %d implied relationships in id form %v, %d with qualified ids", path, got, id, want)
			}
			want, err := FromGraph(withoutSourceText(plain), FormatSysML)
			if err != nil {
				// The default output does not read back without its source text; the included one is not held to more.
				continue
			}
			got, err := FromGraph(withoutSourceText(form), FormatSysML)
			if err != nil {
				t.Errorf("%s: reading the included output back in id form %v: %v", path, id, err)
			} else if !bytes.Equal(got, want) {
				t.Errorf("%s: the included output reads back as\n%s\nand the default output as\n%s", path, got, want)
			}
		}
		document, err := ConvertWith(path, data, FormatSysML, FormatAPIJSON, Options{IncludeImplied: true})
		if err != nil {
			t.Errorf("%s: api-json: %v", path, err)
			return nil
		}
		back, err := ConvertWith(path+".json", document, FormatAPIJSON, FormatSysML, Options{Warn: func(string) {}})
		if err != nil {
			t.Errorf("%s: reading the included api-json back: %v", path, err)
			return nil
		}
		again, err := ConvertWith(path, back, FormatSysML, FormatAPIJSON, Options{IncludeImplied: true})
		if err != nil || !bytes.Equal(again, document) {
			t.Errorf("%s: the api-json round trip moves the included output (%v)", path, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if models == 0 || included == 0 {
		t.Fatalf("%d models converted, %d implied relationships included", models, included)
	}
}
