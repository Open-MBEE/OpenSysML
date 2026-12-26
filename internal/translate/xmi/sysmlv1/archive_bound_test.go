package sysmlv1

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"
)

func entryOf(name string, size uint64) *zip.File {
	return &zip.File{FileHeader: zip.FileHeader{Name: name, UncompressedSize64: size}}
}

func TestSizeBudgetBoundsTheEntriesTogether(t *testing.T) {
	each := uint64(maxEntrySize)
	under := []*zip.File{entryOf("a", each), entryOf("b", each), entryOf("c", each), entryOf("d", each)}
	if err := new(sizeBudget).admit(under[:2], under[2:]); err != nil {
		t.Fatalf("entries of exactly the bound together: %v", err)
	}
	err := new(sizeBudget).admit(under, []*zip.File{entryOf("e", 1)})
	if err == nil || !strings.Contains(err.Error(), "together, at e") {
		t.Fatalf("err = %v, want the entry that passed the bound named", err)
	}
}

// streamArchive is a project archive whose model names one diagram per stream,
// each stream entry declaring size bytes over a few stored ones.
func streamArchive(t *testing.T, size uint64, streams ...string) []byte {
	t.Helper()
	var diagrams strings.Builder
	for _, name := range streams {
		diagrams.WriteString(`
        <ownedDiagram xmi:type="uml:Diagram" xmi:id="_d_` + name + `" name="` + name + `" ownerOfDiagram="_p">
          <xmi:Extension extender="Example UML Tool 1.0">
            <diagramRepresentation>
              <diagram:DiagramRepresentationObject xmi:id="_d_` + name + `_rep" type="SysML Block Definition Diagram" umlType="Class Diagram">
                <diagramContents xmi:id="_d_` + name + `_contents">
                  <binaryObject xsi:type="binary:StreamIdentityBinaryObject" streamContentID="` + name + `"/>
                </diagramContents>
              </diagram:DiagramRepresentationObject>
            </diagramRepresentation>
          </xmi:Extension>
        </ownedDiagram>`)
	}
	model := strings.Replace(string(diagramDocument(diagrams.String())),
		`xmlns:diagram=`, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:diagram=`, 1)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("com.nomagic.magicdraw.uml_model.model")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(model))
	for _, name := range streams {
		raw, err := zw.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Store, UncompressedSize64: size, CompressedSize64: 8})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = raw.Write([]byte("<stream>"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A diagram stream is held to the entry bound like a model entry: one declaring
// more fails the archive instead of leaving its diagram silently unread.
func TestParseArchiveRefusesOversizedDiagramStream(t *testing.T) {
	_, err := Parse(streamArchive(t, maxEntrySize+1, "BINARY-big"))
	if !errors.Is(err, errEntrySize) || !strings.Contains(err.Error(), "BINARY-big") {
		t.Fatalf("err = %v, want the oversized stream entry refused by name", err)
	}
	if _, err := Parse(streamArchive(t, maxEntrySize, "BINARY-big")); err != nil {
		t.Fatalf("a stream declaring exactly the entry bound failed the model: %v", err)
	}
}

// The diagram streams count against the archive's budget with its model entries,
// so streams each under the entry bound are refused once they pass it together.
func TestParseArchiveBoundsDiagramStreamsTogether(t *testing.T) {
	names := []string{"BINARY-a", "BINARY-b", "BINARY-c", "BINARY-d"}
	_, err := Parse(streamArchive(t, maxEntrySize, names...))
	if !errors.Is(err, errEntrySize) || !strings.Contains(err.Error(), "together, at BINARY-d") {
		t.Fatalf("err = %v, want the stream that passed the budget named", err)
	}
	if _, err := Parse(streamArchive(t, maxEntrySize, names[:3]...)); err != nil {
		t.Fatalf("streams under the budget together failed the model: %v", err)
	}
}
