package view

import (
	"encoding/json"
	"strings"
)

// DrawioLibraryShape is one entry of the draw.io shape library: the kind its cell is stamped with and
// the label a dropped shape starts with, whose last word is the name to retype.
type DrawioLibraryShape struct {
	Kind  string
	Label string
	// Line marks a kind drawn as a line between two elements; the others are boxes.
	Line bool
}

// drawioLibraryNodes and drawioLibraryLines are the kinds the library offers, in its order: the declarations
// and the connector-like usages an authoring import writes. A port is dropped inside the shape that owns it.
var (
	drawioLibraryNodes = []string{
		"package", "part def", "part", "port def", "port", "item def", "item", "attribute def", "attribute",
		"action def", "action", "state def", "state",
		"requirement def", "requirement", "constraint def", "use case def", "use case",
	}
	drawioLibraryLines = []struct {
		kind string
		edge EdgeKind
	}{
		{"connection", EdgeConnection}, {"interface", EdgeConnection}, {"flow", EdgeFlow}, {"binding", EdgeBinding},
		{"allocation", EdgeAllocate}, {"succession", EdgeSuccession}, {"transition", EdgeTransition},
	}
)

const (
	drawioLibraryWidth  = 140
	drawioLibraryHeight = 60
)

// drawioLibraryContainer lets draw.io parent a shape dropped inside a box to it: the import reads
// ownership from the parent, and draw.io leaves a drop on a plain shape on the page.
const drawioLibraryContainer = "container=1;collapsible=0;"

// DrawioLibraryShapes lists the library's entries in its order.
func DrawioLibraryShapes() []DrawioLibraryShape {
	var out []DrawioLibraryShape
	for _, kind := range drawioLibraryNodes {
		out = append(out, DrawioLibraryShape{Kind: kind, Label: "«" + kind + "»\n" + drawioLibraryName(kind)})
	}
	for _, line := range drawioLibraryLines {
		out = append(out, DrawioLibraryShape{Kind: line.kind, Line: true})
	}
	return out
}

// drawioLibraryName is the name a dropped shape of kind starts with: the kind in camel case and
// numbered, a definition's capitalized without its `def`.
func drawioLibraryName(kind string) string {
	words := strings.Fields(kind)
	definition := words[len(words)-1] == "def"
	if definition {
		words = words[:len(words)-1]
	}
	var b strings.Builder
	for i, word := range words {
		if i > 0 || definition {
			word = strings.ToUpper(word[:1]) + word[1:]
		}
		b.WriteString(word)
	}
	// The kind's own words are keywords, so the name is numbered.
	return b.String() + "1"
}

// DrawioLibrary is a draw.io custom shape library (File > Open Library) of the kinds an authoring import
// declares. Each shape is drawn as the drawio form draws its kind and is stamped with that kind alone, so
// the import reads the kind from the stamp however the label is retyped.
func DrawioLibrary() string {
	labels := labelsOf(nil, false, nil, Shown{})
	type entry struct {
		XML   string `json:"xml"`
		W     int    `json:"w"`
		H     int    `json:"h"`
		Title string `json:"title"`
	}
	var entries []entry
	for _, shape := range DrawioLibraryShapes() {
		w := &drawioWriter{arranger: newArranger(labels, portView{})}
		w.b.WriteString(`<mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/><object`)
		w.attr("id", "2")
		w.attr("label", shape.Label)
		w.attr("kind", shape.Kind)
		w.b.WriteString("><mxCell")
		width, height := drawioLibraryWidth, drawioLibraryHeight
		switch {
		case shape.Line:
			height = 0
			w.attr("style", drawioEdgeFullStyle(Edge{Kind: drawioLibraryEdge(shape.Kind)}, ""))
			w.b.WriteString(` edge="1" parent="1"><mxGeometry width="` + formatCoord(float64(width)) + `" relative="1" as="geometry">` +
				`<mxPoint as="sourcePoint"/><mxPoint x="` + formatCoord(float64(width)) + `" as="targetPoint"/></mxGeometry>`)
		case isPortKind(shape.Kind):
			width, height = drawioPortSize, drawioPortSize
			w.attr("style", drawioPortStyle(Port{}, PortInOut))
			w.b.WriteString(` vertex="1" parent="1"><mxGeometry width="` + formatCoord(drawioPortSize) + `" height="` + formatCoord(drawioPortSize) + `" as="geometry"/>`)
		default:
			w.attr("style", w.nodeStyle(&Node{Kind: shape.Kind}, 0, false)+drawioLibraryContainer)
			w.b.WriteString(` vertex="1" parent="1"><mxGeometry width="` + formatCoord(float64(width)) + `" height="` + formatCoord(float64(height)) + `" as="geometry"/>`)
		}
		w.b.WriteString("</mxCell></object></root></mxGraphModel>")
		entries = append(entries, entry{XML: w.b.String(), W: width, H: height, Title: shape.Kind})
	}
	// json.Marshal escapes <, > and &, so the list is XML text as it stands.
	list, err := json.MarshalIndent(entries, "", " ")
	if err != nil {
		panic(err) // strings and ints always marshal
	}
	return "<mxlibrary>" + string(list) + "</mxlibrary>\n"
}

// drawioLibraryEdge is the edge kind a line of the library is drawn as.
func drawioLibraryEdge(kind string) EdgeKind {
	for _, line := range drawioLibraryLines {
		if line.kind == kind {
			return line.edge
		}
	}
	return EdgeConnection
}
