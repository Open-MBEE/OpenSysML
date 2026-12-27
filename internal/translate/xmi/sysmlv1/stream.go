package sysmlv1

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/imagefile"
)

// Symbol is one symbol of a tool's own serialization of a diagram: what it
// stands for, where it is drawn, and how, as far as the stream says.
type Symbol struct {
	// ID is the symbol's own xmi:id; "" when the tool wrote none.
	ID string
	// Class is the tool's symbol class, such as "Class", "State", "Transition",
	// "Note", "NoteAnchor", "TextBox" or "ImageShape".
	Class string
	// ElementID names the model element the symbol stands for; "" for free
	// content standing for none, such as a pasted image or a text box.
	ElementID string
	// Parent is the symbol this one is drawn inside; nil at the top level.
	Parent *Symbol
	// Bounds is a shape's rectangle in diagram pixels, y down; nil for a path
	// or a shape whose geometry the tool did not write.
	Bounds *Bounds
	// Points are a path's bends, ends included, in drawing order; nil for a shape.
	Points []Point
	// Ends are the symbol ids at a path's first and second end; "" for a shape.
	Ends [2]string
	// Style holds the symbol's own colour and font choices, overriding the
	// tool's defaults for its class; zero when it made none.
	Style Style
	// Text is what a free text box or note says; "" when it says nothing itself.
	Text string
	// Attachment names the file a pasted image was taken from, when the tool
	// wrote one; "" otherwise.
	Attachment string
	// Image holds a pasted image's own bytes when the tool serialized them in
	// the stream; nil when it wrote only the file's name or they do not read.
	Image []byte
	// ImageError says why Image is nil though the tool wrote bytes; nil otherwise.
	ImageError *ImageError
	// Hidden reports a symbol the tool keeps but does not draw (visible false):
	// it takes no room on the diagram, and a hidden frame does not bound it.
	Hidden bool
	// Compartments are the symbol's SUPPRESS_* compartment properties by
	// property id, its own and then its symbol style's: true when suppressed.
	Compartments map[string]bool
	// StyleID names the symbol style the symbol is drawn in (symbolStyleID).
	StyleID string
}

// Bounds is a rectangle in diagram pixels: its top-left corner and size.
type Bounds struct {
	X, Y, Width, Height float64
}

// Point is a position in diagram pixels.
type Point struct {
	X, Y float64
}

// Style is a symbol's own presentation choices, each "" or nil when the symbol
// inherits the tool's default. Colours are written "#RRGGBB".
type Style struct {
	// Fill, Pen and Text are the fill, line and text colours.
	Fill, Pen, Text string
	// NoFill reports that the symbol is drawn without a fill (USE_FILL_COLOR false).
	NoFill bool
	// Font is the font of the symbol's text.
	Font *Font
}

// Font is a font choice: family, point size and weight/slant.
type Font struct {
	Name         string
	Size         float64
	Bold, Italic bool
}

// Free reports whether the symbol stands for no model element.
func (s *Symbol) Free() bool { return s.ElementID == "" }

// ImageType is the content type of the symbol's inline image bytes, "" when
// it carries none or they are of no image kind.
func (s *Symbol) ImageType() string { return imagefile.ContentType(s.Image) }

// ImageError reports a pasted image whose inline bytes do not read: the
// octet of its text that is not hexadecimal.
type ImageError struct {
	// Diagram and Symbol are the ids of the diagram and the symbol carrying it.
	Diagram, Symbol string
	// Offset is the position of the offending octet, counting from 0; Octet
	// is what stands there.
	Offset int
	Octet  string
}

func (e *ImageError) Error() string {
	return "the pasted image's bytes do not read: " + e.Reason()
}

// Reason says which octet does not read and why.
func (e *ImageError) Reason() string {
	return fmt.Sprintf("octet %d is %q, not a hexadecimal byte", e.Offset, e.Octet)
}

// IsPath reports whether the symbol is drawn as a line between two others.
func (s *Symbol) IsPath() bool {
	return s.Ends[0] != "" || s.Ends[1] != "" || len(s.Points) > 0 && s.Bounds == nil
}

// OnPath reports a shape nested in a path symbol: a line's end symbol (an
// association's Role, a connector's ConnectorEnd), which is no node of its own.
func (s *Symbol) OnPath() bool {
	for p := s.Parent; p != nil; p = p.Parent {
		if p.IsPath() {
			return true
		}
	}
	return false
}

// symbols is what a stream draws: its symbols in serialized order, the model
// elements they stand for, and the top-level symbols standing for none by class.
type symbols struct {
	list   []*Symbol
	frame  *Bounds
	shown  []string
	hidden []string // listed elements the stream hides everywhere it names them
	listed []*listing
	free   map[string]int
}

// listing is an element a stream names, in stream order: the one a symbol stands
// for or one listed under it (a nested part, a region, a compartment row).
type listing struct {
	id     string
	sym    *Symbol // the symbol standing for or listing the element
	hidden bool    // a listed entry marked not visible
}

// hiddenOnDiagram reports whether the listing is off the diagram: it is hidden
// itself, or its symbol or one enclosing that is.
func (l *listing) hiddenOnDiagram() bool {
	if l.hidden {
		return true
	}
	for s := l.sym; s != nil; s = s.Parent {
		if s.Hidden {
			return true
		}
	}
	return false
}

// errNotSymbols reports a stream that is not a serialized diagram.
var errNotSymbols = errors.New("the stream is not a serialized diagram: expected an mdOwnedViews root")

// errTornSymbols reports a serialized diagram that ends before its symbols close.
var errTornSymbols = errors.New("the serialized diagram is cut short: its symbols are not all closed")

// attachmentTags are the child tags a pasted image symbol may name its file in;
// its image tag holds the bytes themselves, not a name.
var attachmentTags = map[string]bool{
	"imagePath": true, "imageFile": true, "fileName": true,
	"file": true, "path": true, "url": true, "attachedFile": true, "attachment": true,
}

// symbolContainers are the tags whose mdElement children are symbols: a symbol's
// own mdOwnedViews, and the parts and regions MagicDraw lists inside a part or
// state shape instead. Any other mdElement is a property of the open symbol.
var symbolContainers = map[string]bool{"mdOwnedViews": true, "parts": true, "regions": true}

// readSymbols reads a MagicDraw diagram stream: each mdElement symbol under an
// mdOwnedViews, or under the parts or regions of a shape, nested to any depth,
// names in its elementID the element it stands for, in its geometry where it is drawn, in its linkFirstEndID and
// linkSecondEndID what a path joins, and in its properties the colours and font
// it is drawn with, and in its image the bytes of a pasted picture. A top-level
// symbol naming no element is free content, a pasted image or text box,
// counted by class; the frame symbol names the diagram itself and is neither.
// A symbol marked not visible is read but hidden, as is whatever it encloses or
// lists: hidden symbols stand for nothing shown, and a hidden frame is no frame.
// A stream that ends with a symbol open is torn, and what it drew is unknown;
// an image whose bytes do not read is noted and the symbol read without them.
func readSymbols(data []byte, diagramID string) (*symbols, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	r := &symbolReader{syms: &symbols{free: map[string]int{}}, diagramID: diagramID, styles: map[string]*symbolStyle{}}
	for {
		tok, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if err := r.start(t); err != nil {
				return nil, err
			}
		case xml.CharData:
			if len(r.stack) > 0 {
				r.stack[len(r.stack)-1].text.Write(t)
			}
		case xml.EndElement:
			if err := r.end(t); err != nil {
				return nil, err
			}
		}
	}
	if !r.rooted {
		return nil, errNotSymbols
	}
	if len(r.stack) > 0 {
		return nil, errTornSymbols
	}
	r.inherit()
	r.syms.settle(diagramID)
	return r.syms, nil
}

// symbolFrame is one open element of a symbol stream.
type symbolFrame struct {
	tag    string
	sym    *Symbol      // the symbol this mdElement is, nil for anything else
	prop   *property    // the property this mdElement is, nil for anything else
	style  *symbolStyle // the style manager this mdElement is, nil for anything else
	listed *listing     // the element this mdElement names, nil when it names none
	hidden bool         // marked not visible, kept for a listing its elementID has yet to open
	text   strings.Builder
	valued bool // whether a value child appeared
}

// symbolReader reads a symbol stream's elements as they open and close.
type symbolReader struct {
	syms       *symbols
	diagramID  string
	stack      []*symbolFrame
	rooted     bool
	symbolPath []*Symbol
	styles     map[string]*symbolStyle
}

// symbolStyle is one property manager of the stream's symbolStyles: the
// SUPPRESS_* settings the symbols drawn in it inherit, and the manager it extends.
type symbolStyle struct {
	id, parent   string
	compartments map[string]bool
}

// openStyle is the nearest open style manager, nil when none is.
func (r *symbolReader) openStyle() *symbolStyle {
	for i := len(r.stack) - 1; i >= 0; i-- {
		if r.stack[i].style != nil {
			return r.stack[i].style
		}
	}
	return nil
}

// inStyles reports whether the open element is a style of the symbolStyles list.
func (r *symbolReader) inStyles() bool {
	return len(r.stack) >= 2 && r.stack[len(r.stack)-2].tag == "symbolStyles"
}

// inherit gives each symbol the compartment settings of its style chain that
// its own properties do not state.
func (r *symbolReader) inherit() {
	for _, sym := range r.syms.list {
		seen := map[string]bool{}
		for id := sym.StyleID; id != "" && !seen[id]; {
			seen[id] = true
			st := r.styles[id]
			if st == nil {
				break
			}
			for prop, suppressed := range st.compartments {
				if _, own := sym.Compartments[prop]; !own {
					if sym.Compartments == nil {
						sym.Compartments = map[string]bool{}
					}
					sym.Compartments[prop] = suppressed
				}
			}
			id = st.parent
		}
	}
}

// enclosing is the nearest open symbol, the one a tag belongs to.
func (r *symbolReader) enclosing() *Symbol {
	if len(r.symbolPath) == 0 {
		return nil
	}
	return r.symbolPath[len(r.symbolPath)-1]
}

// openProperty is the nearest open property, nil when none is.
func (r *symbolReader) openProperty() *property {
	for i := len(r.stack) - 1; i >= 0; i-- {
		if r.stack[i].prop != nil {
			return r.stack[i].prop
		}
		if r.stack[i].sym != nil {
			return nil
		}
	}
	return nil
}

func (r *symbolReader) start(t xml.StartElement) error {
	if !r.rooted {
		if t.Name.Local != "mdOwnedViews" {
			return errNotSymbols
		}
		r.rooted = true
	}
	f := &symbolFrame{tag: t.Name.Local}
	parentTag := ""
	if len(r.stack) > 0 {
		parentTag = r.stack[len(r.stack)-1].tag
	}
	switch {
	case t.Name.Local == "mdElement" && symbolContainers[parentTag]:
		f.sym = &Symbol{ID: attr(t, "id"), Class: attr(t, "elementClass"), Parent: r.enclosing()}
		r.syms.list = append(r.syms.list, f.sym)
		r.symbolPath = append(r.symbolPath, f.sym)
	case t.Name.Local == "mdElement" && parentTag == "mdElement" && r.inStyles():
		f.style = &symbolStyle{compartments: map[string]bool{}}
	case t.Name.Local == "mdElement" && (r.enclosing() != nil || r.openStyle() != nil):
		f.prop = &property{class: attr(t, "elementClass")}
	case parentTag == "mdElement":
		r.startField(t)
	}
	r.stack = append(r.stack, f)
	return nil
}

// startField reads a field of the open mdElement from the element opening it.
func (r *symbolReader) startField(t xml.StartElement) {
	owner := r.stack[len(r.stack)-1]
	switch t.Name.Local {
	case "visible":
		if attr(t, "value") != "false" {
			return
		}
		owner.hidden = true
		if owner.sym != nil {
			owner.sym.Hidden = true
		} else if owner.listed != nil {
			owner.listed.hidden = true
		}
	case "elementID":
		id := refOf(t)
		if id == "" {
			return
		}
		if owner.sym != nil {
			owner.sym.ElementID = id
		}
		if id != r.diagramID {
			owner.listed = &listing{id: id, sym: r.enclosing(), hidden: owner.hidden}
			r.syms.listed = append(r.syms.listed, owner.listed)
		}
	case "linkFirstEndID", "linkSecondEndID":
		if sym := r.enclosing(); sym != nil {
			i := 0
			if t.Name.Local == "linkSecondEndID" {
				i = 1
			}
			sym.Ends[i] = refOf(t)
		}
	case "value":
		if p := r.openProperty(); p != nil {
			p.value = attr(t, "value")
			owner.valued = true
		}
	case "size", "style":
		if p := r.openProperty(); p != nil {
			p.set(t.Name.Local, attr(t, "value"))
		}
	}
}

func (r *symbolReader) end(t xml.EndElement) error {
	if len(r.stack) == 0 || r.stack[len(r.stack)-1].tag != t.Name.Local {
		return errTornSymbols
	}
	f := r.stack[len(r.stack)-1]
	r.stack = r.stack[:len(r.stack)-1]
	text := strings.TrimSpace(f.text.String())
	var parent *symbolFrame
	if len(r.stack) > 0 {
		parent = r.stack[len(r.stack)-1]
	}
	switch {
	case f.sym != nil:
		r.symbolPath = r.symbolPath[:len(r.symbolPath)-1]
	case f.style != nil:
		if f.style.id != "" {
			r.styles[f.style.id] = f.style
		}
	case f.prop != nil:
		if sym := r.enclosing(); sym != nil {
			f.prop.apply(sym)
		} else if st := r.openStyle(); st != nil {
			if id, suppressed, ok := f.prop.compartmentSwitch(); ok {
				st.compartments[id] = suppressed
			}
		}
	case parent != nil && parent.style != nil:
		switch f.tag {
		case "propertyManagerID":
			parent.style.id = text
		case "parentPropertyManager":
			parent.style.parent = text
		}
	case parent != nil && parent.sym != nil:
		readSymbolField(parent.sym, f.tag, text, r.diagramID)
	case parent != nil && parent.prop != nil:
		switch {
		case f.tag == "value" && !f.valued && parent.prop.value == "":
			parent.prop.value = text
		case text != "":
			parent.prop.set(f.tag, text)
		}
	}
	return nil
}

// settle draws the conclusions a whole stream allows: a symbol inside a hidden one
// is hidden, hidden symbols bound nothing and stand for nothing shown, the elements
// shown are the visible listings' in stream order, each once, and the rest listed are hidden.
func (syms *symbols) settle(diagramID string) {
	for _, s := range syms.list {
		if s.Parent != nil && s.Parent.Hidden {
			s.Hidden = true
		}
		if s.Hidden {
			continue
		}
		if s.Parent == nil && s.Free() {
			syms.free[s.Class]++
		}
		if s.Class == "DiagramFrame" && s.Bounds != nil && syms.frame == nil {
			syms.frame = s.Bounds
		}
	}
	seen := map[string]bool{diagramID: true}
	for _, l := range syms.listed {
		if !seen[l.id] && !l.hiddenOnDiagram() {
			seen[l.id] = true
			syms.shown = append(syms.shown, l.id)
		}
	}
	for _, l := range syms.listed {
		if !seen[l.id] {
			seen[l.id] = true
			syms.hidden = append(syms.hidden, l.id)
		}
	}
}

// readSymbolField reads a symbol's own child element: its geometry, the text of
// a text box, the bytes of a pasted image or the file it was pasted from.
func readSymbolField(sym *Symbol, tag, text, diagramID string) {
	switch {
	case tag == "geometry":
		sym.Bounds, sym.Points = parseGeometry(text)
	case tag == "text":
		sym.Text = text
	case tag == "symbolStyleID":
		sym.StyleID = text
	case tag == "image" && text != "":
		data, offset, octet := decodeOctets(text)
		if octet != "" {
			sym.ImageError = &ImageError{Diagram: diagramID, Symbol: sym.ID, Offset: offset, Octet: octet}
			return
		}
		sym.Image = data
	case attachmentTags[tag] && text != "" && sym.Attachment == "":
		sym.Attachment = text
	}
}

// decodeOctets reads whitespace-separated hexadecimal octets of one or two digits,
// as MagicDraw writes them ("d a" for 0x0D 0x0A); the first bad token is returned.
func decodeOctets(text string) (data []byte, offset int, octet string) {
	data = make([]byte, 0, len(text)/3+1)
	for i := 0; i < len(text); {
		if isSpace(text[i]) {
			i++
			continue
		}
		j := i
		for j < len(text) && !isSpace(text[j]) {
			j++
		}
		b, ok := hexOctet(text[i:j])
		if !ok {
			return nil, len(data), text[i:j]
		}
		data = append(data, b)
		i = j
	}
	return data, 0, ""
}

// isSpace reports XML white space.
func isSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' }

// hexOctet reads one or two hexadecimal digits as a byte.
func hexOctet(tok string) (byte, bool) {
	if len(tok) == 0 || len(tok) > 2 {
		return 0, false
	}
	var b byte
	for i := 0; i < len(tok); i++ {
		var d byte
		switch c := tok[i]; {
		case '0' <= c && c <= '9':
			d = c - '0'
		case 'a' <= c && c <= 'f':
			d = c - 'a' + 10
		case 'A' <= c && c <= 'F':
			d = c - 'A' + 10
		default:
			return 0, false
		}
		b = b<<4 | d
	}
	return b, true
}

// property is one presentation property serialized under a symbol: a colour,
// a font or a flag, applied to the symbol once its element closes.
type property struct {
	class, id, value string
	fontName         string
	fontSize         string
	fontStyle        string
}

// compartmentSwitch reads p as a SUPPRESS_* compartment property: its id and
// whether the compartment is suppressed; a property with no value is Cameo's
// default, shown.
func (p *property) compartmentSwitch() (id string, suppressed, ok bool) {
	if p.class != "BooleanProperty" || !strings.HasPrefix(p.id, "SUPPRESS_") {
		return "", false, false
	}
	return p.id, p.value == "true", true
}

// set records a property's child by tag.
func (p *property) set(tag, text string) {
	switch tag {
	case "propertyID":
		p.id = text
	case "fontName":
		p.fontName = text
	case "size":
		p.fontSize = text
	case "style":
		p.fontStyle = text
	}
}

// apply writes the property onto the symbol's style, by what it is a property of.
func (p *property) apply(sym *Symbol) {
	switch {
	case p.class == "ColorProperty":
		color, ok := javaColor(p.value)
		if !ok {
			return
		}
		switch p.id {
		case "FILL_COLOR":
			sym.Style.Fill = color
		case "PEN_COLOR":
			sym.Style.Pen = color
		case "TEXT_COLOR":
			sym.Style.Text = color
		}
	case p.class == "FontProperty" && p.id == "FONT":
		font := &Font{Name: p.fontName}
		if size, ok := finiteNumber(p.fontSize); ok {
			font.Size = size
		}
		if style, err := strconv.Atoi(p.fontStyle); err == nil {
			font.Bold, font.Italic = style&1 != 0, style&2 != 0
		}
		if font.Name != "" || font.Size != 0 {
			sym.Style.Font = font
		}
	case p.class == "BooleanProperty" && strings.HasPrefix(p.id, "SUPPRESS_"):
		id, suppressed, _ := p.compartmentSwitch()
		if sym.Compartments == nil {
			sym.Compartments = map[string]bool{}
		}
		sym.Compartments[id] = suppressed
	case p.class == "BooleanProperty" && p.id == "USE_FILL_COLOR":
		sym.Style.NoFill = p.value == "false"
	case (p.class == "FileProperty" || p.class == "StringProperty") && p.value != "" && sym.Attachment == "":
		if strings.Contains(p.id, "IMAGE") || strings.Contains(p.id, "FILE") || strings.Contains(p.id, "PATH") {
			sym.Attachment = p.value
		}
	}
}

// javaColor writes a Java ARGB colour integer as "#RRGGBB"; a value that is not
// one, or is fully transparent, is no colour.
func javaColor(value string) (string, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || n < -1<<31 || n > 1<<32-1 {
		return "", false
	}
	if n < 0 {
		n += 1 << 32
	}
	if n>>24 == 0 {
		return "", false
	}
	return fmt.Sprintf("#%06X", n&0xFFFFFF), true
}

// parseGeometry reads a MagicDraw geometry: "x, y, width, height" for a shape,
// or "x, y; x, y; ..." for a path's points. Anything else is no geometry.
func parseGeometry(text string) (*Bounds, []Point) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	if strings.Contains(text, ";") {
		var points []Point
		for _, pair := range strings.Split(text, ";") {
			if strings.TrimSpace(pair) == "" {
				continue
			}
			nums, ok := numbers(pair)
			if !ok || len(nums) != 2 {
				return nil, nil
			}
			points = append(points, Point{nums[0], nums[1]})
		}
		return nil, points
	}
	nums, ok := numbers(text)
	if !ok || len(nums) != 4 {
		return nil, nil
	}
	return &Bounds{nums[0], nums[1], nums[2], nums[3]}, nil
}

// numbers reads a comma-separated list of finite numbers.
func numbers(text string) ([]float64, bool) {
	var out []float64
	for _, field := range strings.Split(text, ",") {
		n, ok := finiteNumber(field)
		if !ok {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// finiteNumber reads one coordinate or size. NaN and the infinities, which
// ParseFloat accepts by name, are no position or size on a diagram.
func finiteNumber(text string) (float64, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}

// refOf is the element an idref or href attribute names.
func refOf(t xml.StartElement) string {
	id := attr(t, "idref")
	if href := attr(t, "href"); href != "" {
		id = strings.TrimPrefix(href, "#")
	}
	return id
}

// attr is the value of the attribute named local, whatever its prefix.
func attr(t xml.StartElement, local string) string {
	for _, a := range t.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// readStreams lists what each diagram's symbols display; an unreadable stream
// leaves the list, and one over the entry bound or the archive's budget fails the read.
func (m *Model) readStreams(entries map[string]*zip.File, budget *sizeBudget) error {
	for i := range m.Diagrams {
		d := &m.Diagrams[i]
		f := entries[d.Stream]
		if d.Stream == "" || f == nil {
			continue
		}
		if err := budget.admit([]*zip.File{f}); err != nil {
			return err
		}
		data, err := readEntry(f)
		if errors.Is(err, errEntrySize) {
			return err
		}
		if err != nil {
			continue
		}
		syms, err := readSymbols(data, d.ID)
		if err != nil {
			continue
		}
		d.Drawn = true
		d.Free = syms.free
		d.Symbols = syms.list
		d.Frame = syms.frame
		d.Shown = m.shownRefs(d, syms)
	}
	return nil
}

// shownRefs lists the elements a drawn diagram shows: those of its list a
// visible symbol stands for or displays, then those the symbols stand for.
// A listed element the stream hides is off the diagram, whatever its owner shows.
func (m *Model) shownRefs(d *Diagram, syms *symbols) []ElementRef {
	stood := m.resolved(syms.shown, nil)
	own := m.standingSymbols(syms.list)
	hiddenIDs := map[string]bool{}
	hidden := m.resolved(syms.hidden, hiddenIDs)
	// Two spellings name one element when they resolve to it; ones resolving
	// to none are the same only when spelled alike.
	elements := map[*Element]bool{}
	dangling := map[string]bool{}
	var shown []ElementRef
	add := func(id string) {
		e := m.shown(id)
		if e != nil {
			if elements[e] {
				return
			}
			elements[e] = true
		} else {
			if dangling[id] {
				return
			}
			dangling[id] = true
		}
		shown = append(shown, ElementRef{ID: id, Listed: e != nil && !stood[e], OnPath: e != nil && stood[e] && !own[e]})
	}
	for _, ref := range d.Shown {
		e := m.shown(ref.ID)
		if hidden[e] || (e == nil && hiddenIDs[ref.ID]) {
			continue
		}
		if displayed(e, stood) {
			add(ref.ID)
		}
	}
	for _, id := range syms.shown {
		add(id)
	}
	return shown
}

// resolved marks the elements the ids name; an id naming none is recorded in
// unresolved when that is non-nil.
func (m *Model) resolved(ids []string, unresolved map[string]bool) map[*Element]bool {
	elements := map[*Element]bool{}
	for _, id := range ids {
		if e := m.shown(id); e != nil {
			elements[e] = true
		} else if unresolved != nil {
			unresolved[id] = true
		}
	}
	return elements
}

// standingSymbols marks the elements a visible symbol off every path stands for.
func (m *Model) standingSymbols(list []*Symbol) map[*Element]bool {
	own := map[*Element]bool{}
	for _, s := range list {
		if s.Hidden || s.OnPath() {
			continue
		}
		if e := m.shown(s.ElementID); e != nil {
			own[e] = true
		}
	}
	return own
}

// displayed reports whether a symbol stands for e or an ancestor of it, which
// shows e in a compartment or on a path.
func displayed(e *Element, stood map[*Element]bool) bool {
	for ; e != nil; e = e.Parent {
		if stood[e] {
			return true
		}
	}
	return false
}

// fragment is the element id an href or id names: a list and the symbols may
// spell one element's href by module file or by project resource.
func fragment(id string) string {
	return id[strings.LastIndexByte(id, '#')+1:]
}
