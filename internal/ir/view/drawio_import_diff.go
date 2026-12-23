package view

import (
	"cmp"
	"context"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/ir/imagefile"
	"html"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
)

// DrawioTolerance is how far a coordinate may move in draw.io and still count
// as unchanged: half a pixel, below what the editor's grid lets a hand place.
const DrawioTolerance = 0.5

// DrawioEditKind is which DiagramLayout annotation a DrawioEdit writes.
type DrawioEditKind int

const (
	DrawioEditLayout DrawioEditKind = iota
	DrawioEditRoute
	DrawioEditStyle
	DrawioEditCanvas
	DrawioEditNote
	DrawioEditPicture
	DrawioEditRename
)

// String names the annotation the kind writes.
func (k DrawioEditKind) String() string {
	switch k {
	case DrawioEditLayout:
		return "Layout"
	case DrawioEditRoute:
		return "Route"
	case DrawioEditStyle:
		return "Style"
	case DrawioEditCanvas:
		return "Canvas"
	case DrawioEditNote:
		return "Note"
	case DrawioEditPicture:
		return "Picture"
	case DrawioEditRename:
		return "Rename"
	}
	return "Layout"
}

// DrawioCopy is one node drawn of an element drawn more than once, named as DrawioEdit names its
// own, with the nested view that drew it.
type DrawioCopy struct{ FQN, Declared, View string }

// DrawioEdit is one change read back from an edited draw.io file: the
// annotation to write for an element, located by its qualified name and
// declaration, with the value the file states. Exactly one of Layout, Route,
// Style, Canvas, Note and Picture applies to Kind; a nil Route or Style clears.
type DrawioEdit struct {
	Kind DrawioEditKind
	// Cell is the id of the file cell the edit was read from, Label its label.
	Cell, Label string
	// FQN is the element's qualified name as the writer stamped it, "" for an
	// edge or a note; Origin is where the element — or the annotation, for a
	// Note or Picture — was declared.
	FQN    string
	Origin Origin
	// Declared is the element's own qualified name where FQN names it through a container
	// the file does not draw, the name an annotation in the element's body is about; else "".
	Declared string
	// Copies are the nodes the baseline draws of the edited node's element, this one among them,
	// when it draws more than one: one annotation may be about several of them.
	Copies []DrawioCopy
	// Moved marks a Layout of a node the file shows elsewhere than the baseline drew it, not one
	// only pinned where it was because a node about it moved.
	Moved bool
	// Kept marks a Layout of a node the file left where a view placing nothing drew it, stated
	// for the view to keep it drawn once the file's change places another.
	Kept bool
	// For are the cells whose placing alone made the import state the Layout, of a node kept or pinned where
	// it was drawn: it is stated for as long as one of them is placed.
	For []string
	// Specialized marks a Layout of a member FQN names through a definition inheriting it, whose
	// body states a Layout of its own for it.
	Specialized bool
	// View is the view nested in the imported one that drew the cell's element, which reads
	// the annotations of that view's body; "" for an element the imported view drew itself.
	View string
	// Within are the qualified names of the nodes a swimlane's cell is drawn in, outermost
	// first, on the Layout of its performer: which of the performer's lanes the edit was read from.
	Within []string
	// Edge is set for an edit on an edge: the ends it joins and its kind.
	Edge *DrawioEdgeKey
	// Index is a note's or picture's position in the rendering's list.
	Index   int
	Layout  *semantics.Layout
	Route   *semantics.Route
	Style   *semantics.Style
	Canvas  *semantics.Canvas
	Note    *semantics.Note
	Picture *semantics.Picture
	// NewName is the name a Rename gives the element.
	NewName string
}

// DrawioEdgeKey identifies an edge across exports: the qualified names of its
// ends, its kind, and its ordinal among the edges sharing them in file order.
type DrawioEdgeKey struct {
	From, To string
	Kind     string
	Ordinal  int
}

func (k DrawioEdgeKey) String() string {
	s := fmt.Sprintf("%s %s → %s", k.Kind, k.From, k.To)
	if k.Ordinal > 0 {
		s += fmt.Sprintf(" (%d)", k.Ordinal+1)
	}
	return s
}

// DrawioImport is what an edited draw.io file says about a rendering: the edits
// that make the model state what the file draws, and what the file holds that
// no edit carries.
type DrawioImport struct {
	View string
	// Edits are in file order, one per annotation changed.
	Edits []DrawioEdit
	// Unmatched are semantic cells of the file matching no element of the
	// rendering: elements gone or renamed since the export.
	Unmatched []string
	// Unknown are cells the file holds that the export did not write and that
	// carry no element: shapes drawn in draw.io, which no edit creates.
	Unknown []DrawioCell
	// Deleted are elements of the rendering whose cells the file no longer
	// holds; nothing deletes them from the model.
	Deleted []string
	// Notices say what else the file changed that has no annotation to land in.
	Notices []string
	// Structure are the structural edits of an authoring import, in the order they apply; empty until Author opts in.
	Structure []DrawioStructure
	// Authored marks an import the file authors the model in (DrawioImporter.Author).
	Authored bool

	// What Author makes of the file's structure.
	// omitted marks a file whose missing cells cannot be told from elements its export left out: they stay reported.
	omitted bool
	// explained are the cells of library shapes a notice says are not imported, and why.
	explained []string
	// unplaced are the cells whose placing was dropped, by one refusal or several.
	unplaced map[string]bool
}

// AuthorDrawio is ImportDrawio with the file authoring the model, as DrawioImporter.Author reads it.
func (r *Rendering) AuthorDrawio(file *DrawioFile, options Options) (*DrawioImport, error) {
	return r.ImportDrawioContext(context.Background(), file, options, true)
}

// ImportDrawio reads an edited draw.io file of this rendering back as edits:
// the file the writer would emit now under options is the baseline, and only
// cells that differ from it are imported, so the writer's own geometry — grids,
// fitted sizes, computed routes — never becomes an annotation.
func (r *Rendering) ImportDrawio(file *DrawioFile, options Options) (*DrawioImport, error) {
	return r.ImportDrawioContext(context.Background(), file, options, false)
}

// ImportDrawioContext imports a file with cancellation for baseline layout.
func (r *Rendering) ImportDrawioContext(ctx context.Context, file *DrawioFile, options Options, author bool) (*DrawioImport, error) {
	importer, err := r.drawioImporter(ctx, options)
	if err != nil {
		return nil, err
	}
	return importer.read(ctx, file, author)
}

// DrawioImporter imports edited draw.io files of one rendering against a baseline
// prepared once; laying out and routing the rendering is the bulk of an import.
type DrawioImporter struct {
	norm  *Rendering
	drawn *Drawn
	w     *drawioWriter
	base  *DrawioFile
	nodes map[string]*Node
	// holders is the node each nested node is drawn in, by its id.
	holders    map[string]*Node
	ports      map[string]Port
	unpolished map[int][]Point
	// positioned is whether the rendering states a place for anything it draws.
	positioned bool
	// source and options are what the baseline was prepared from, for a file of another palette.
	source  *Rendering
	options Options
}

// DrawioImporter prepares the baseline that Import diffs edited files of this
// rendering against: the file the writer would emit now under options.
func (r *Rendering) DrawioImporter(options Options) (*DrawioImporter, error) {
	return r.drawioImporter(context.Background(), options)
}

func (r *Rendering) drawioImporter(ctx context.Context, options Options) (*DrawioImporter, error) {
	unpolished := make(map[int][]Point)
	norm, w, err := r.drawioPrepare(ctx, options, unpolished)
	if err != nil {
		return nil, err
	}
	pages, err := drawioPages([]byte(w.document(norm, options)))
	if err != nil {
		return nil, err
	}
	base, err := readDrawioModel(pages[0].model)
	if err != nil {
		return nil, err
	}
	importer := &DrawioImporter{source: r, options: options, norm: norm, drawn: r.drawn, w: w, base: base, positioned: placeRendering(r).positioned(), nodes: map[string]*Node{}, holders: map[string]*Node{}, ports: map[string]Port{}, unpolished: unpolished}
	for _, node := range drawioNodes(norm.Roots) {
		importer.nodes[node.ID] = node
		for _, port := range node.Ports {
			importer.ports[node.ID+":"+port.ID] = port
		}
	}
	// The normalization of a positioned rendering holds the placed nodes alone, off their containers.
	for _, node := range drawioNodes(r.Roots) {
		for _, child := range node.Children {
			importer.holders[child.ID] = node
		}
	}
	return importer, nil
}

// renders reports whether the file's page is one of the rendering: it records that view, or none and was named for it.
func (i *DrawioImporter) renders(file *DrawioFile) bool {
	return file.View == "" || file.named || file.View == i.norm.View
}

// Import reads an edited draw.io file of the rendering back as the edits by
// which it differs from the baseline, as ImportDrawio does.
func (i *DrawioImporter) Import(file *DrawioFile) (*DrawioImport, error) {
	return i.read(context.Background(), file, false)
}

// Author is Import with the file authoring the model: the shapes and lines it drew and the cells it deleted
// become Structure edits and leave Unknown, Unmatched and Deleted; what declares nothing is a notice.
func (i *DrawioImporter) Author(file *DrawioFile) (*DrawioImport, error) {
	return i.read(context.Background(), file, true)
}

func (i *DrawioImporter) read(ctx context.Context, file *DrawioFile, author bool) (*DrawioImport, error) {
	if !i.renders(file) {
		return nil, &DrawioViewError{View: i.norm.View, Pages: []string{file.View}}
	}
	if filled, err := i.asExported(ctx, file); filled != nil || err != nil {
		if err != nil {
			return nil, err
		}
		return filled.read(ctx, file, author)
	}
	return i.importing(file, author), nil
}

// asExported is the importer whose baseline has the palette and the role drawing the file was written with, so its
// fills are no edits and the roles it drew as one node are that node's cells; nil when this importer already has both.
func (i *DrawioImporter) asExported(ctx context.Context, file *DrawioFile) (*DrawioImporter, error) {
	options := i.options
	if file.Palette != "" {
		options.Palette = file.Palette
	}
	if roles := file.roles(); roles != "" {
		options.Roles = roles
	}
	// A file the grid laid out is read against the grid, whatever layout this host places with.
	if laid, _ := drawioLayoutOf(file.laidOut()); laid == "" && i.w.layered != "" {
		options.placing = placingGrid
	} else if laid != "" {
		// A layered file is read against the layers of the direction it was asked to flow in.
		options.Direction = drawioDirectionOf(file.laidOut())
	}
	if options.Palette == i.options.Palette && (options.Roles == RolesShared) == (i.options.Roles == RolesShared) && options.placing == i.options.placing && options.Direction == i.options.Direction {
		return nil, nil
	}
	return i.source.drawioImporter(ctx, options)
}

// importing matches the file against the baseline; authoring also reads what the file drew and deleted as
// structural edits, which place what they add.
func (i *DrawioImporter) importing(file *DrawioFile, authoring bool) *DrawioImport {
	out := &DrawioImport{View: i.norm.View, Authored: authoring}
	m := &drawioMatcher{authoring: authoring, guard: i.norm.PictureGuard, norm: i.norm, drawn: i.drawn, w: i.w, base: i.base, file: file, out: out, nodes: i.nodes, holders: i.holders, ports: i.ports, unpolished: i.unpolished, positioned: i.positioned, framed: map[string]bool{}, unnamed: map[string]map[bool]bool{}, paired: map[string]*DrawioCell{}}
	m.match()
	if laid, _ := drawioLayoutOf(file.laidOut()); laid != i.w.layered && laid != "" {
		out.Notices = append(out.Notices, fmt.Sprintf("the file was laid out %s, which this import does not lay the view out with, so a node the model does not place is read as placed where the file shows it", drawioLayoutName(laid)))
	}
	out.Notices = append(out.Notices, m.crowdedStill()...)
	m.canvas()
	m.resolveRenames()
	if authoring {
		out.coverStructure()
	}
	return out
}

// drawioLayoutName says a recorded layout in words: by Graphviz at its version.
func drawioLayoutName(laid string) string {
	if version, ok := strings.CutPrefix(laid, drawioLayeredBy); ok {
		return "by Graphviz " + version
	}
	return "by " + strconv.Quote(laid)
}

// nestedView names the view nested in the imported one that drew a baseline cell's node, what is
// drawn on it or the node an edge leaves; a relationship the rendered view exposes is its own to draw.
func (m *drawioMatcher) nestedView(base *DrawioCell, origin Origin) string {
	if base.Edge {
		if m.drawn != nil && m.drawn.exposedEdges[origin] {
			return ""
		}
		if drew, ok := m.drawn.EdgeView(origin); ok {
			return drew // an association line reads the view that drew its def, not the one that drew its ends
		}
		base = m.base.Cell(base.Source)
	}
	for hops := 0; base != nil && hops < len(m.base.Cells); hops++ {
		if view := m.drawn.NestedView(base.ID); view != "" {
			return view
		}
		base = m.base.Cell(base.Parent)
	}
	return ""
}

// crowdedStill is what the baseline says of flows drawn over another's placed swimlane, when
// the file left its swimlanes and the frames of its flows where they were: it shows them so still.
func (m *drawioMatcher) crowdedStill() []string {
	for i := range m.base.Cells {
		base := &m.base.Cells[i]
		node := m.nodes[base.ID]
		if node == nil || sameBox(fullBox(m.editedOf(base)), fullBox(base)) {
			continue
		}
		if parent := m.base.Cell(base.Parent); node.Kind == swimlaneKind || parent == nil || !parent.Vertex {
			return nil
		}
	}
	return m.w.crowded
}

// drawioNodes lists every node of the trees rooted at roots, parents first.
func drawioNodes(roots []*Node) []*Node {
	var out []*Node
	for _, node := range roots {
		out = append(out, node)
		out = append(out, drawioNodes(node.Children)...)
	}
	return out
}

// drawioMatcher pairs the cells of the edited file with the baseline's and
// turns each difference into an edit.
type drawioMatcher struct {
	renames []drawioRename
	// guard refuses a replaced picture's file before it is read; nil refuses none.
	guard func(path string) error
	norm  *Rendering
	// drawn is the rendering's own record of what it drew; its normalization
	// for the writer, a clone, carries none.
	drawn      *Drawn
	w          *drawioWriter
	base, file *DrawioFile
	out        *DrawioImport
	nodes      map[string]*Node
	holders    map[string]*Node
	ports      map[string]Port
	unpolished map[int][]Point
	matched    map[string]bool
	// framed are the cells whose Layout pinning a container already wrote;
	// paired is the file's cell for each baseline cell matched so far.
	framed map[string]bool
	// unnamed are the frames holding a node with no name the import left unplaced, each noticed
	// once for the ones the view still draws (true) and once for the ones it leaves undrawn.
	unnamed map[string]map[bool]bool
	paired  map[string]*DrawioCell
	// positioned is whether the rendering states a place for anything it draws.
	positioned bool
	// authoring marks an import that reads structural edits off the file.
	authoring bool
	// restPlaced is set once the import places the roots the file left alone.
	restPlaced bool
}

// match pairs the file's semantic cells with the baseline's — by the exported
// id while it still denotes the same element, then by qualified name, or by ends
// and kind for an edge, among those left, in order —, notes and pictures by
// position, and diffs each pair.
func (m *drawioMatcher) match() {
	m.matched = map[string]bool{}
	baseKeys, fileKeys := m.edgesByKey(m.base), m.edgesByKey(m.file)
	byFQN, byKey := m.baselineIndex(baseKeys)
	var pending []*DrawioCell
	baseOf := map[*DrawioCell]*DrawioCell{}
	pair := func(cell, base *DrawioCell) {
		m.matched[base.ID] = true
		m.paired[base.ID] = cell
		baseOf[cell] = base
	}
	for i := range m.file.Cells {
		cell := &m.file.Cells[i]
		if cell.Kind == "" {
			continue
		}
		if base := m.base.Cell(cell.ID); base != nil && sameDrawioElement(cell, base, fileKeys, baseKeys) {
			pair(cell, base)
			continue
		}
		pending = append(pending, cell)
	}
	for _, cell := range pending {
		switch {
		case cell.Vertex && cell.FQN != "":
			if base := m.firstUnmatched(byFQN[cell.FQN]); base != nil {
				pair(cell, base)
			} else {
				m.out.Unmatched = append(m.out.Unmatched, cell.FQN)
			}
		case cell.Vertex:
			m.out.Unmatched = append(m.out.Unmatched, cell.Kind+" "+strconv.Quote(cell.Label))
		default:
			key, ok := fileKeys[cell.ID]
			if !ok {
				m.out.Unmatched = append(m.out.Unmatched, m.edgeLabel(cell, m.file))
				continue
			}
			if base := m.firstUnmatched(byKey[key.unordered()]); base != nil {
				pair(cell, base)
			} else {
				m.out.Unmatched = append(m.out.Unmatched, key.String())
			}
		}
	}
	// Every pair is known before any is diffed, so pinning a container reads
	// each child's edited cell whatever id the file gives it; the edits come
	// in the file's order.
	for i := range m.file.Cells {
		cell := &m.file.Cells[i]
		if cell.Kind == "" {
			m.plainCell(cell)
		} else if base := baseOf[cell]; base != nil {
			m.diff(cell, base, baseKeys)
		}
	}
	if m.authoring {
		m.readStructure()
	}
	m.placeRoots()
	m.deleted()
}

// baselineIndex lists the baseline's named vertices by qualified name and its
// semantic edges by their unordered ends and kind, each in the baseline's order.
func (m *drawioMatcher) baselineIndex(baseKeys map[string]DrawioEdgeKey) (map[string][]*DrawioCell, map[DrawioEdgeKey][]*DrawioCell) {
	byFQN := map[string][]*DrawioCell{}
	byKey := map[DrawioEdgeKey][]*DrawioCell{}
	for i := range m.base.Cells {
		c := &m.base.Cells[i]
		switch {
		case c.Vertex && c.FQN != "":
			byFQN[c.FQN] = append(byFQN[c.FQN], c)
		case c.Edge && c.Kind != "":
			if key, ok := baseKeys[c.ID]; ok {
				byKey[key.unordered()] = append(byKey[key.unordered()], c)
			}
		}
	}
	return byFQN, byKey
}

// sameDrawioElement reports whether the file's cell and the baseline's of the
// same id still stand for one element: the same qualified name and kind — the
// same kind and label for a node no name reaches —, or the same ends and kind.
func sameDrawioElement(cell, base *DrawioCell, fileKeys, baseKeys map[string]DrawioEdgeKey) bool {
	if cell.Vertex != base.Vertex || cell.Edge != base.Edge || cell.Kind != base.Kind {
		return false
	}
	if cell.Vertex {
		return cell.FQN == base.FQN && (cell.FQN != "" || cell.Label == base.Label)
	}
	fileKey, ok := fileKeys[cell.ID]
	baseKey, okBase := baseKeys[base.ID]
	return ok && okBase && fileKey.unordered() == baseKey.unordered()
}

// firstUnmatched is the first baseline cell of a group not yet paired, nil
// when every one is.
func (m *drawioMatcher) firstUnmatched(cells []*DrawioCell) *DrawioCell {
	for _, c := range cells {
		if !m.matched[c.ID] {
			return c
		}
	}
	return nil
}

// diff compares the file's cell with the baseline's it stands for.
func (m *drawioMatcher) diff(cell, base *DrawioCell, baseKeys map[string]DrawioEdgeKey) {
	if cell.Vertex {
		m.diffVertex(cell, base)
		return
	}
	m.diffEdge(cell, base, baseKeys[base.ID])
}

// lineOf is every segment of the split connection line edge i belongs to, in order (i alone
// for any other edge): a connection's one Route is the whole line's, so they import together.
func (m *drawioMatcher) lineOf(i int) []int {
	edge := m.norm.Edges[i]
	if edge.Kind != EdgeConnection || !m.itemBoxAt(edge.From) && !m.itemBoxAt(edge.To) {
		return []int{i}
	}
	segment := func(from, to string, not int) int {
		for j, e := range m.norm.Edges {
			if j != not && e.Kind == EdgeConnection && e.Origin == edge.Origin && (from == "" || e.From == from) && (to == "" || e.To == to) {
				return j
			}
		}
		return -1
	}
	first := i
	for n := 0; n < len(m.norm.Edges) && m.itemBoxAt(m.norm.Edges[first].From); n++ {
		prev := segment("", m.norm.Edges[first].From, first)
		if prev < 0 {
			break
		}
		first = prev
	}
	line := []int{first}
	for last := first; len(line) <= len(m.norm.Edges) && m.itemBoxAt(m.norm.Edges[last].To); last = line[len(line)-1] {
		next := segment(m.norm.Edges[last].To, "", last)
		if next < 0 {
			break
		}
		line = append(line, next)
	}
	return line
}

// itemBoxAt reports whether the node of the given id is an item box on a line.
func (m *drawioMatcher) itemBoxAt(id string) bool {
	node := m.nodes[id]
	return node != nil && itemBox(node)
}

// linePoints are a line's waypoints, every segment's in order: the file's cells'
// when edited, else the baseline's.
func (m *drawioMatcher) linePoints(line []int, edited bool) []Point {
	var points []Point
	for _, j := range line {
		cell := m.base.Cell("e" + strconv.Itoa(j))
		if cell == nil {
			continue
		}
		if edited {
			cell = m.editedOf(cell)
		}
		points = append(points, cell.Points...)
	}
	return points
}

// routed reports whether a Route of the model steers a segment of the line.
func (m *drawioMatcher) routed(line []int) bool {
	for _, j := range line {
		if e := m.norm.Edges[j]; m.w.steered[drawioSteered{e.Origin, e.InheritedBy, e.Kind}] {
			return true
		}
	}
	return false
}

// reroutedSegment is the first segment of a line whose waypoints the file moved,
// the cell a Route edit of the line is reported on; the first segment when none did.
func (m *drawioMatcher) reroutedSegment(line []int) int {
	for _, j := range line {
		if base := m.base.Cell("e" + strconv.Itoa(j)); base != nil && !sameWaypoints(m.editedOf(base).Points, base.Points) {
			return j
		}
	}
	return line[0]
}

// unordered is the key without its ordinal: what every edge between the same
// ends of one kind shares.
func (k DrawioEdgeKey) unordered() DrawioEdgeKey {
	k.Ordinal = 0
	return k
}

// edgesByKey keys every semantic edge of f by the names of its ends, its kind
// and its ordinal among those sharing them, in document order; an edge whose
// end is no cell of the file is left out.
func (m *drawioMatcher) edgesByKey(f *DrawioFile) map[string]DrawioEdgeKey {
	keys := map[string]DrawioEdgeKey{}
	ordinals := map[DrawioEdgeKey]int{}
	for i := range f.Cells {
		cell := &f.Cells[i]
		if !cell.Edge || cell.Kind == "" {
			continue
		}
		from, to := f.Cell(cell.Source), f.Cell(cell.Target)
		if from == nil || to == nil {
			continue
		}
		key := DrawioEdgeKey{From: drawioEndName(from), To: drawioEndName(to), Kind: cell.Kind}
		key.Ordinal = ordinals[key]
		ordinals[key]++
		keys[cell.ID] = key
	}
	return keys
}

// drawioEndName names an edge's end across exports: the element's qualified
// name, or for a cell without one — a pseudostate, an objective — its label.
func drawioEndName(cell *DrawioCell) string {
	if cell.FQN != "" {
		return cell.FQN
	}
	return strconv.Quote(cell.Label)
}

// edgeLabel describes an edge the matcher cannot key.
func (m *drawioMatcher) edgeLabel(cell *DrawioCell, f *DrawioFile) string {
	name := func(id string) string {
		if c := f.Cell(id); c != nil {
			return drawioEndName(c)
		}
		return "cell " + strconv.Quote(id)
	}
	return fmt.Sprintf("%s %s → %s", cell.Kind, name(cell.Source), name(cell.Target))
}

// diffVertex imports a moved, resized, folded or restyled node; a port's
// position is drawn on its owner's border, so only its style is read.
func (m *drawioMatcher) diffVertex(cell, base *DrawioCell) {
	if performer, name, ok := m.placedLane(base.ID); ok {
		// Its label and colours are the performer's own, drawn elsewhere too: only its place is read.
		if layout := m.layoutDiff(cell, base); layout != nil {
			m.out.Edits = append(m.out.Edits, DrawioEdit{Kind: DrawioEditLayout, Cell: cell.ID, Label: cell.Label, FQN: name, Origin: performer, View: m.nestedView(base, performer), Within: m.laneHolders(performer), Layout: layout})
		}
		return
	}
	origin, isPort := m.originOf(base.ID)
	if !isPort && base.FQN == "" && cell.FQN == "" && !origin.Located() {
		return // a section of a node's box (a loop body), standing for no declaration
	}
	edit := DrawioEdit{Cell: cell.ID, Label: cell.Label, FQN: m.targetName(cell, base), Origin: origin, View: m.nestedView(base, origin)}
	edit.Declared = m.declaredName(cell, base, edit.FQN)
	if !isPort {
		edit.Copies = m.copies(base)
	}
	if isPort {
		owner, size := m.base.Cell(base.Parent), DrawioBox{}
		if owner != nil {
			size = owner.Geometry
		}
		switch fileOwner := m.file.Cell(cell.Parent); {
		case !sameOwner(fileOwner, owner):
			m.out.Notices = append(m.out.Notices, fmt.Sprintf("%s: a port was moved to another cell; it stays on its owner, so the move is not imported", cell.FQN))
		case !sameBox(portPlace(cell, fileOwner, size), portPlace(base, owner, size)):
			m.out.Notices = append(m.out.Notices, fmt.Sprintf("%s: a port is drawn on its owner's border; its position in the file is not imported", cell.FQN))
		}
	} else if layout := m.layoutDiff(cell, base); layout != nil {
		edit.Kind, edit.Layout, edit.Moved = DrawioEditLayout, layout, true
		m.out.Edits = append(m.out.Edits, edit)
	}
	if cell.Label != base.Label {
		renamed := edit
		if node := m.nodes[base.ID]; node != nil && node.InheritedBy.Located() {
			renamed.FQN = cell.FQN // the declaration is renamed, whichever owner's node shows it
		}
		m.diffLabel(cell, base, renamed)
	}
	var current *Style
	if node := m.nodes[base.ID]; node != nil {
		current = node.Style
	}
	pending := m.styleEdit(edit.FQN, edit.View)
	if pending != nil {
		current = pending.styleSoFar()
	}
	style, changed := styleDiff(cell.Style, base.Style, current, drawioVertexStyleKeys)
	if !changed {
		return
	}
	if isPort {
		m.out.Notices = append(m.out.Notices, fmt.Sprintf("%s: a port is drawn by its direction; its colours in the file are not imported", cell.FQN))
		return
	}
	if pending != nil {
		pending.Style = style
		return
	}
	edit.Kind, edit.Style, edit.Layout = DrawioEditStyle, style, nil
	m.out.Edits = append(m.out.Edits, edit)
}

// styleEdit is the Style edit already read for the element named fqn as view draws it, nil when
// none: a node and its edge share one Style, so the second cell's changes are added to the first's.
func (m *drawioMatcher) styleEdit(fqn, view string) *DrawioEdit {
	for i := range m.out.Edits {
		if e := &m.out.Edits[i]; e.Kind == DrawioEditStyle && fqn != "" && e.FQN == fqn && e.View == view {
			return e
		}
	}
	return nil
}

// styleSoFar is the Style a Style edit leaves the element with, nil for one clearing it.
func (e *DrawioEdit) styleSoFar() *Style {
	s := e.Style
	if s == nil {
		return nil
	}
	return styleFromSemantics(s)
}

// diffLabel imports an edited label as a rename when the only change is the
// declared name's token, replaced by one SysML name; any other change, and a
// cell whose label shows no name of its own, are reported and left alone.
func (m *drawioMatcher) diffLabel(cell, base *DrawioCell, edit DrawioEdit) {
	label := drawioLabelText(cell)
	if label == base.Label {
		return
	}
	cellName := edit.FQN
	if cellName == "" {
		cellName = cell.Kind + " " + strconv.Quote(base.Label)
	}
	name, ok := m.w.names[base.ID]
	if !ok || edit.FQN == "" {
		m.out.Notices = append(m.out.Notices, fmt.Sprintf("%s: its label was edited, but the cell shows no declared name of its own (its name is synthesized or the label carries other text), so nothing is renamed and the label is not imported", cellName))
		return
	}
	head, tail := base.Label[:name.Offset], base.Label[name.Offset+name.Len:]
	beyond := fmt.Sprintf("%s: its label changed beyond the name %q; a keyword, type, multiplicity, parameter or compartment edit is not imported", cellName, base.Label[name.Offset:name.Offset+name.Len])
	if len(label) < len(head)+len(tail) || !strings.HasPrefix(label, head) || !strings.HasSuffix(label, tail) {
		m.out.Notices = append(m.out.Notices, beyond)
		return
	}
	newName := label[len(head) : len(label)-len(tail)]
	if problem := lexer.NameProblem(newName); problem == lexer.NotASingleName {
		m.out.Notices = append(m.out.Notices, beyond)
		return
	} else if problem != "" {
		m.out.Notices = append(m.out.Notices, fmt.Sprintf("%s: renamed to %q, which %s, so the rename is not imported", cellName, newName, problem))
		return
	}
	edit.Kind, edit.Layout, edit.Style, edit.Route, edit.NewName, edit.Label = DrawioEditRename, nil, nil, nil, newName, label
	m.renames = append(m.renames, drawioRename{edit: edit, base: base.ID})
}

// drawioRename is a rename read from one cell, held back until every copy of
// the element the view draws has been read.
type drawioRename struct {
	edit DrawioEdit
	base string
}

// resolveRenames appends the renames last (the earlier edits still resolve by the old names), deepest
// path first (a member before its owner), one per element; copies that disagree are reported, not imported.
func (m *drawioMatcher) resolveRenames() {
	byCell, seen := map[string]drawioRename{}, map[string]bool{}
	for _, r := range m.renames {
		byCell[r.base] = r
	}
	var kept []DrawioEdit
	for _, r := range m.renames {
		if declared := m.base.Cell(r.base).FQN; seen[declared] {
			continue
		} else {
			seen[declared] = true
		}
		if other, differs := m.copyDisagrees(r, byCell); differs {
			m.out.Notices = append(m.out.Notices, fmt.Sprintf("%s: the view draws it twice and the copies disagree (%q and %q), so no rename is imported", r.edit.FQN, r.edit.NewName, other))
			continue
		}
		kept = append(kept, r.edit)
	}
	sort.SliceStable(kept, func(a, b int) bool {
		return strings.Count(kept[a].FQN, "::") > strings.Count(kept[b].FQN, "::")
	})
	m.out.Edits = append(m.out.Edits, kept...)
}

// copyDisagrees finds another drawn copy of a renamed element whose new name
// differs — a copy left as it was still shows the old name — and names it.
func (m *drawioMatcher) copyDisagrees(r drawioRename, byCell map[string]drawioRename) (string, bool) {
	base := m.base.Cell(r.base)
	for i := range m.base.Cells {
		other := &m.base.Cells[i]
		if other.ID == base.ID || other.FQN != base.FQN || other.Kind != base.Kind || m.paired[other.ID] == nil {
			continue
		}
		if copied, ok := byCell[other.ID]; ok {
			if copied.edit.NewName != r.edit.NewName {
				return copied.edit.NewName, true
			}
			continue
		}
		if name, ok := m.w.names[other.ID]; ok {
			return other.Label[name.Offset : name.Offset+name.Len], true
		}
		return other.Label, true
	}
	return "", false
}

// drawioLabelText is a cell's label as plain text: the label as written when
// the cell is plain text, as the writer leaves every cell; the HTML draw.io
// writes once a user turns formatted text on decoded back to the lines and
// characters the writer emitted.
func drawioLabelText(cell *DrawioCell) string {
	return drawioText(cell.Label, cell.Style)
}

// drawioText is the plain text of a cell's text, decoded when its style formats it.
func drawioText(text string, style map[string]string) string {
	if style["html"] != "1" {
		return text
	}
	return drawioHTMLText(text)
}

// drawioHTMLText decodes draw.io's formatted-text HTML to plain text: a
// `<br>` is a line break, a `<div>` or `<p>` opens a new line after the first,
// other tags are dropped, and entities read as the characters they name.
func drawioHTMLText(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); {
		if text[i] != '<' {
			b.WriteByte(text[i])
			i++
			continue
		}
		end := strings.IndexByte(text[i:], '>')
		if end < 0 {
			b.WriteString(text[i:])
			break
		}
		tag := strings.ToLower(text[i+1 : i+end])
		name, _, _ := strings.Cut(strings.Trim(tag, "/ "), " ")
		closing := strings.HasPrefix(tag, "/")
		if name == "br" || (name == "div" || name == "p") && !closing && b.Len() > 0 {
			b.WriteByte('\n')
		}
		i += end + 1
	}
	return strings.ReplaceAll(html.UnescapeString(b.String()), "\u00a0", " ")
}

// originOf is the declaration an edit of a baseline cell id is written to: a port's or a node's.
func (m *drawioMatcher) originOf(id string) (Origin, bool) {
	if port, ok := m.ports[id]; ok {
		return port.Origin, true
	}
	if node := m.nodes[id]; node != nil && node.Kind != swimlaneKind {
		return node.Origin, false
	}
	return Origin{}, false // a swimlane is no element: its link names the performer, which only its Layout reaches
}

// placedLane is the performer whose Layout places the swimlane of the baseline cell id, by
// origin and name: a lane a Layout places is the node the view draws for its performer.
func (m *drawioMatcher) placedLane(id string) (Origin, string, bool) {
	node := m.nodes[id]
	if node == nil || node.Kind != swimlaneKind || !node.Geometry.placed() {
		return Origin{}, "", false
	}
	return node.Origin, m.w.siteName(node.Origin), true
}

// laneHolders are the qualified names of the nodes the rendering draws the placed swimlane
// of performer in, outermost first and empty for a node with none, drawn in the file or not.
func (m *drawioMatcher) laneHolders(performer Origin) []string {
	if m.drawn == nil || len(m.drawn.lanes[performer]) == 0 {
		return nil
	}
	var names []string
	for _, holder := range m.drawn.lanes[performer][0].Holders {
		names = append(names, m.w.siteName(holder))
	}
	return names
}

// layoutDiff is the Layout a node needs for the file's box, nil when the box
// is the baseline's within tolerance and the fold is the same.
func (m *drawioMatcher) layoutDiff(cell, base *DrawioCell) *semantics.Layout {
	if m.framed[base.ID] {
		return nil
	}
	fileBox, baseBox := fullBox(cell), fullBox(base)
	moved := !near(fileBox.X, baseBox.X) || !near(fileBox.Y, baseBox.Y)
	resized := !near(fileBox.Width, baseBox.Width) || !near(fileBox.Height, baseBox.Height)
	folded := cell.Collapsed != base.Collapsed
	if !moved && !resized && !folded {
		return nil
	}
	shift := m.frameShift(base)
	node := m.nodes[base.ID]
	// A container the model does not place is pinned with its children once,
	// not placed here and pinned again when a child drawn in its frame moves.
	if node != nil && !node.Geometry.placed() && m.framesChildren(base.ID) {
		m.pin(base.ID)
	}
	if m.framed[base.ID] {
		return nil
	}
	layout := &semantics.Layout{X: fileBox.X - shift.X, Y: fileBox.Y - shift.Y, Collapsed: cell.Collapsed}
	if resized || (node != nil && node.Geometry != nil && node.Geometry.HasSize) {
		layout.Width, layout.Height, layout.HasSize = fileBox.Width, fileBox.Height, true
	}
	if node != nil && node.Geometry != nil {
		layout.Hidden = node.Geometry.Hidden
	}
	return layout
}

// framesChildren reports whether the writer drew vertex cells inside the
// baseline cell id's frame.
func (m *drawioMatcher) framesChildren(id string) bool {
	for i := range m.base.Cells {
		if child := &m.base.Cells[i]; child.Parent == id && child.Vertex && !child.Relative {
			return true
		}
	}
	return false
}

// frameShift is what the writer added to a node's Layout to draw it on the page: nothing for a root or in a
// container the model does not place, which is pinned first; in a placed one, what was added to the container's.
func (m *drawioMatcher) frameShift(base *DrawioCell) DrawioBox {
	frame := m.frameOf(base)
	parent := m.nodes[frame]
	if parent == nil {
		return DrawioBox{}
	}
	if bodySectionKind(parent.Kind) {
		// A body section is laid out by its node, never placed: its nodes are
		// placed in the section's frame as the file shows it, the node pinned.
		section := m.base.Cell(frame)
		if owner := m.nodes[section.Parent]; owner != nil && !owner.Geometry.placed() {
			m.pin(section.Parent)
		}
		box := fullBox(m.editedOf(section))
		shift := m.w.childShift(parent, drawioBox(box))
		return DrawioBox{X: shift.X, Y: shift.Y}
	}
	if !parent.Geometry.placed() {
		m.pin(frame)
		return DrawioBox{}
	}
	// A placed container's children are drawn as far from their Layouts as it is from its own.
	if container := m.base.Cell(frame); container != nil {
		return m.frameShift(container)
	}
	return DrawioBox{}
}

// frameOf is the id of the cell a baseline cell's Layout is stated in the frame of: its
// parent, or the flow a swimlane parent is drawn in — a lane is no element and frames none.
func (m *drawioMatcher) frameOf(base *DrawioCell) string {
	if lane := m.nodes[base.Parent]; lane != nil && lane.Kind == swimlaneKind {
		if cell := m.base.Cell(base.Parent); cell != nil {
			return cell.Parent
		}
	}
	return base.Parent
}

// pin places a container the model does not place, and every child drawn in its
// frame, the nodes of its swimlanes with them, at the box the file shows, a child
// container pinned in turn.
func (m *drawioMatcher) pin(id string) {
	if m.framed[id] {
		return
	}
	m.framed[id] = true
	container, base := m.nodes[id], m.base.Cell(id)
	if container == nil || base == nil {
		return
	}
	m.framePlace(m.editedOf(base), base, container, true)
	for i := range m.base.Cells {
		child := &m.base.Cells[i]
		node := m.nodes[child.ID]
		if m.frameOf(child) != id || !child.Vertex || child.Relative || node == nil || m.framed[child.ID] {
			continue
		}
		if !node.Geometry.placed() && m.framesChildren(child.ID) {
			m.pin(child.ID)
			continue
		}
		m.pinNode(child, node)
	}
}

// pinNode places a node drawn in a pinned frame at the box the file shows, and with it what
// the model places in it: those Layouts are stated in the frame the pin moved.
func (m *drawioMatcher) pinNode(base *DrawioCell, node *Node) {
	m.framed[base.ID] = true
	edited := m.editedOf(base)
	sized := !node.Geometry.placed() || node.Geometry.HasSize ||
		!near(fullBox(edited).Width, fullBox(base).Width) || !near(fullBox(edited).Height, fullBox(base).Height)
	m.framePlace(edited, base, node, sized)
	if !node.Geometry.placed() {
		return
	}
	for i := range m.base.Cells {
		child := &m.base.Cells[i]
		held := m.nodes[child.ID]
		if m.frameOf(child) == base.ID && child.Vertex && !child.Relative && held != nil && held.Geometry.placed() && !m.framed[child.ID] {
			m.pinNode(child, held)
		}
	}
}

// sparesUnnamed reports whether the import leaves a node with no name the file left alone
// unplaced: beside a swimlane placed or moved, and in a root placed only for the file showing it.
func (m *drawioMatcher) sparesUnnamed() bool {
	return !m.positioned && (m.restPlaced || m.laneMoved() || m.lanePlaced())
}

// placeRoots places every root of a view placing no node, once the file's change places one:
// a view placing some nodes leaves the rest undrawn, and the file shows all.
func (m *drawioMatcher) placeRoots() {
	if m.positioned {
		return
	}
	placed, stated := map[string]bool{}, map[layoutTarget]bool{}
	for _, e := range m.out.Edits {
		if e.Kind == DrawioEditLayout && !e.Layout.Unplaced {
			placed[e.Cell] = true
		}
		if e.Kind == DrawioEditLayout {
			stated[layoutTargetOf(e)] = true
		}
	}
	if len(placed) == 0 {
		return
	}
	moved, causes := len(m.out.Edits), slices.Sorted(maps.Keys(placed))
	m.restPlaced = true
	// A node drawn twice has one Layout, the file's own change first, then its declaring owner's;
	// a member has one for each owner inheriting it that it is drawn for.
	defer func() {
		rest := m.out.Edits[moved:]
		slices.SortStableFunc(rest, func(a, b DrawioEdit) int { return cmp.Compare(min(len(a.Declared), 1), min(len(b.Declared), 1)) })
		kept := m.out.Edits[:moved:moved]
		for _, e := range rest {
			if e.Kind == DrawioEditLayout {
				e.Kept, e.For = true, causes
				if stated[layoutTargetOf(e)] {
					continue
				}
				stated[layoutTargetOf(e)] = true
			}
			kept = append(kept, e)
		}
		m.out.Edits = kept
	}()
	for i := range m.base.Cells {
		root := &m.base.Cells[i]
		node, edited := m.nodes[root.ID], m.editedOf(root)
		if node == nil || !root.Vertex || root.Relative || m.nodes[m.frameOf(root)] != nil || m.framed[root.ID] || placed[edited.ID] {
			continue
		}
		if m.framesChildren(root.ID) {
			m.pin(root.ID)
			continue
		}
		m.framed[root.ID] = true
		m.framePlace(edited, root, node, !node.Geometry.placed() || node.Geometry.HasSize)
	}
}

// layoutTarget is what a Layout edit is about: the node as its owner names it, its declaration,
// the view nested that draws it and, for a swimlane, the nodes it is drawn in.
type layoutTarget struct {
	under, within, in string
	origin            Origin
}

// layoutTargetOf is the target of the Layout edit e.
func layoutTargetOf(e DrawioEdit) layoutTarget {
	return layoutTarget{under: e.FQN, within: strings.Join(e.Within, "\x00"), in: e.View, origin: e.Origin}
}

// lanePlaced reports whether a Layout places a swimlane of the rendering.
func (m *drawioMatcher) lanePlaced() bool {
	for _, node := range m.nodes {
		if node.Kind == swimlaneKind && node.Geometry.placed() {
			return true
		}
	}
	return false
}

// laneMoved reports whether the file has a swimlane at another box than the baseline's.
func (m *drawioMatcher) laneMoved() bool {
	for i := range m.base.Cells {
		base := &m.base.Cells[i]
		if node := m.nodes[base.ID]; node != nil && node.Kind == swimlaneKind && !sameBox(fullBox(m.editedOf(base)), fullBox(base)) {
			return true
		}
	}
	return false
}

// editedOf is the file's cell paired with a baseline cell, the baseline's own
// when the file dropped it.
func (m *drawioMatcher) editedOf(base *DrawioCell) *DrawioCell {
	if cell := m.paired[base.ID]; cell != nil {
		return cell
	}
	return base
}

// framePlace writes a Layout putting node at its page box, as the file has it.
func (m *drawioMatcher) framePlace(cell, base *DrawioCell, node *Node, sized bool) {
	origin, _ := m.originOf(base.ID)
	name := m.targetName(cell, base)
	declared := m.declaredName(cell, base, name)
	var within []string
	if performer, performerName, ok := m.placedLane(base.ID); ok {
		origin, name, declared, within = performer, performerName, "", m.laneHolders(performer)
	}
	if base.FQN == "" && cell.FQN == "" && !origin.Located() {
		return // a section of a node's box, standing for no declaration
	}
	if name == "" && m.sparesUnnamed() && m.leftAlone(cell, base) {
		// Only a Layout on its declaration places a node with no name, in every view; the file left
		// it alone, and it is placed here only because the import places every root.
		frame, drawn := m.frameOf(base), m.placedByNeighbours(base, node)
		if m.unnamed[frame] == nil {
			m.unnamed[frame] = map[bool]bool{}
		}
		if !m.unnamed[frame][drawn] {
			m.unnamed[frame][drawn] = true
			holder, outcome := "the view", "so it is not placed and the view leaves it undrawn"
			for parent := m.base.Cell(frame); parent != nil; parent = m.base.Cell(m.frameOf(parent)) {
				if parent.FQN != "" {
					holder = parent.FQN
					break
				}
			}
			if drawn {
				outcome = "so no Layout is written and the view draws it by the placed nodes round it"
			}
			m.out.Notices = append(m.out.Notices, fmt.Sprintf("%s: holds a node with no name, which only a Layout on its declaration places, in every view; the file left it alone, %s", holder, outcome))
		}
		return
	}
	box := fullBox(cell)
	layout := &semantics.Layout{X: box.X - m.frameShift(base).X, Y: box.Y - m.frameShift(base).Y, Collapsed: cell.Collapsed}
	if sized {
		layout.Width, layout.Height, layout.HasSize = box.Width, box.Height, true
	}
	if node.Geometry != nil {
		layout.Hidden = node.Geometry.Hidden
	}
	edit := DrawioEdit{Kind: DrawioEditLayout, Cell: cell.ID, Label: cell.Label, FQN: name, Declared: declared, Origin: origin, View: m.nestedView(base, origin), Within: within, Layout: layout, Moved: !m.leftAlone(cell, base)}
	if owner := m.nodes[m.frameOf(base)]; declared != "" && owner != nil && isDefinitionKind(owner.Kind) {
		edit.Specialized = true
	}
	if within == nil {
		edit.Copies = m.copies(base)
	}
	m.out.Edits = append(m.out.Edits, edit)
}

// placedByNeighbours reports whether the view draws the node of base, which the import leaves
// unplaced, by the nodes round it: a step with no name beside a node the import places (derivedStep).
func (m *drawioMatcher) placedByNeighbours(base *DrawioCell, node *Node) bool {
	if !derivedStep(node) {
		return false
	}
	frame := m.frameOf(base)
	for i := range m.base.Cells {
		beside := &m.base.Cells[i]
		other := m.nodes[beside.ID]
		if beside == base || other == nil || !beside.Vertex || beside.Relative || m.frameOf(beside) != frame {
			continue
		}
		edited := m.editedOf(beside)
		if other.Geometry.placed() || m.targetName(edited, beside) != "" || !m.leftAlone(edited, beside) {
			return true
		}
	}
	return false
}

// leftAlone reports whether the file shows the cell as the baseline drew it, folded or not, at
// the same place in its parent, which the file may have moved.
func (m *drawioMatcher) leftAlone(cell, base *DrawioCell) bool {
	was, is := fullBox(base), fullBox(cell)
	if parent := m.base.Cell(base.Parent); parent != nil && parent.Vertex {
		from, to := fullBox(parent), fullBox(m.editedOf(parent))
		was.X, was.Y = was.X+to.X-from.X, was.Y+to.Y-from.Y
	}
	return cell.Collapsed == base.Collapsed && sameBox(was, is)
}

// targetName is the name an annotation about the cell's element states: its
// qualified name, or, for a member the rendering drew as its container's own —
// an inherited state, a part of the usage's type — that container's name and
// its own, the path a Layout about it resolves through (MemberLayoutOf). An
// element a nested view exposes keeps its own name: the view is no owner.
func (m *drawioMatcher) targetName(cell, base *DrawioCell) string {
	parent, name := m.base.Cell(m.frameOf(base)), symbols.LastSegment(cell.FQN)
	if cell.FQN == "" {
		return cell.FQN
	}
	if parent == nil || parent.FQN == "" || !parent.Vertex {
		if node := m.nodes[base.ID]; node != nil {
			// A member drawn outside the owner inheriting it, a case's role, is named as that owner's.
			if owner := m.w.siteName(node.InheritedBy); owner != "" {
				return owner + "::" + name
			}
		}
		return m.heldName(cell, base, name)
	}
	if owner, isPort := m.originOf(parent.ID); !isPort && m.drawn.Inherits(owner, name) {
		if node := m.nodes[parent.ID]; node != nil {
			return m.usagePath(node) + "::" + name
		}
		return parent.FQN + "::" + name
	}
	return m.declaredUnder(cell, base)
}

// heldName is targetName for a cell in no element's frame: a positioned rendering draws a
// placed member on the canvas, off the undrawn container inheriting it, which the rendering names.
func (m *drawioMatcher) heldName(cell, base *DrawioCell, name string) string {
	holder := m.holders[base.ID]
	if m.nodes[base.ID] == nil || holder == nil || holder.Kind == swimlaneKind || m.base.Cell(holder.ID) != nil || !m.drawn.Inherits(holder.Origin, name) {
		return m.declaredUnder(cell, base)
	}
	if owner := m.usagePath(holder); owner != "" {
		return owner + "::" + name
	}
	return cell.FQN
}

// declaredUnder names a cell of a member the node it is drawn in declares: through that node's
// usage where the node is itself drawn as an inherited member, else by the cell's own name.
func (m *drawioMatcher) declaredUnder(cell, base *DrawioCell) string {
	if node := m.nodes[base.ID]; node != nil {
		if path, ok := m.throughHolder(node); ok {
			return path
		}
	}
	return cell.FQN
}

// throughHolder is node's name through the usage path of the node declaring it, when that differs.
func (m *drawioMatcher) throughHolder(node *Node) (string, bool) {
	own, holder := m.w.siteName(node.Origin), m.holders[node.ID]
	if own == "" || holder == nil || holder.Kind == swimlaneKind {
		return "", false
	}
	declaring, owner := m.w.siteName(holder.Origin), m.usagePath(holder)
	if declaring == "" || owner == declaring || own != declaring+"::"+symbols.LastSegment(own) {
		return "", false
	}
	return owner + "::" + symbols.LastSegment(own), true
}

// usagePath names node as an annotation about it does: by its own name, or, where the node it is
// drawn in inherits it or is itself inherited, through that node, itself so named.
func (m *drawioMatcher) usagePath(node *Node) string {
	own := m.w.siteName(node.Origin)
	holder := m.holders[node.ID]
	if own == "" || holder == nil || holder.Kind == swimlaneKind {
		return own
	}
	name := symbols.LastSegment(own)
	if owner := m.usagePath(holder); owner != "" && m.drawn.Inherits(holder.Origin, name) {
		return owner + "::" + name
	}
	if path, ok := m.throughHolder(node); ok {
		return path
	}
	return own
}

// copies names every node the baseline draws of base's element, nil when base's is the only one.
func (m *drawioMatcher) copies(base *DrawioCell) []DrawioCopy {
	var out []DrawioCopy
	for i := range m.base.Cells {
		other := &m.base.Cells[i]
		if other.FQN == "" || other.FQN != base.FQN || m.nodes[other.ID] == nil {
			continue
		}
		name := m.targetName(other, other)
		out = append(out, DrawioCopy{FQN: name, Declared: m.declaredName(other, other, name), View: m.nestedView(other, Origin{})})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// declaredName is the cell's own qualified name where name, its targetName, is heldName's.
func (m *drawioMatcher) declaredName(cell, base *DrawioCell, name string) string {
	if name == cell.FQN {
		return ""
	}
	return cell.FQN
}

// diffEdge imports an edge's moved waypoints and changed colours or font.
func (m *drawioMatcher) diffEdge(cell, base *DrawioCell, key DrawioEdgeKey) {
	i, err := strconv.Atoi(strings.TrimPrefix(base.ID, "e"))
	if err != nil || i < 0 || i >= len(m.norm.Edges) {
		return
	}
	edge := m.norm.Edges[i]
	out := DrawioEdit{Cell: cell.ID, Label: cell.Label, FQN: m.w.siteName(edge.Origin), Origin: edge.Origin, View: m.nestedView(base, edge.Origin), Edge: &key}
	if owner := m.w.siteName(edge.InheritedBy); owner != "" && out.FQN != "" {
		// The edge of a member drawn for an owner inheriting it is steered and styled as that owner's.
		out.FQN = owner + "::" + symbols.LastSegment(out.FQN)
	}
	about := out.FQN
	// A rendering built without a record of what it draws leaves the refusal
	// of an edge no Route steers to the edit applying the import.
	steered := m.drawn == nil || m.drawn.Steers(edge.Origin, edge.Kind)
	line := m.lineOf(i)
	points, basePoints := m.linePoints(line, true), m.linePoints(line, false)
	stated := m.routed(line)
	rerouted := !sameWaypoints(points, basePoints) &&
		(stated || !m.carried(points, basePoints) && !m.matchesUnpolishedLine(line, points))
	if rerouted && !steered {
		if i == line[0] {
			m.out.Notices = append(m.out.Notices, fmt.Sprintf("edge %s re-routed: no Route steers a %s edge yet, so its waypoints are not imported", key.String(), edge.Kind))
		}
	} else if len(points) == 0 && !stated {
		// The baseline's bends are the router's own: a file without them states no Route to clear.
	} else if rerouted && i == m.reroutedSegment(line) {
		out.Kind = DrawioEditRoute
		if len(points) > 0 {
			out.Route = &semantics.Route{}
			for _, p := range points {
				out.Route.Points = append(out.Route.Points, semantics.Waypoint{X: p.X, Y: p.Y})
			}
		}
		m.out.Edits = append(m.out.Edits, out)
	}
	current, pending := edge.Style, m.styleEdit(about, out.View)
	if pending != nil {
		current = pending.styleSoFar()
	}
	if style, changed := styleDiff(cell.Style, base.Style, current, drawioEdgeStyleKeys); changed && pending != nil {
		pending.Style = style
	} else if changed {
		out.Kind, out.Route, out.Style, out.FQN = DrawioEditStyle, nil, style, about
		m.out.Edits = append(m.out.Edits, out)
	}
	if cell.Label != base.Label {
		out.FQN = base.FQN
		m.diffLabel(cell, base, out)
	}
}

// matchesUnpolishedLine recognizes the automatic waypoints emitted by older exports.
func (m *drawioMatcher) matchesUnpolishedLine(line []int, points []Point) bool {
	var previous []Point
	captured := false
	for _, j := range line {
		base := m.base.Cell("e" + strconv.Itoa(j))
		if base == nil {
			continue
		}
		if waypoints, ok := m.unpolished[j]; ok {
			captured = true
			for _, p := range waypoints {
				previous = append(previous, Point{X: p.X + m.base.frameAt.X, Y: p.Y + m.base.frameAt.Y})
			}
		} else {
			previous = append(previous, base.Points...)
		}
	}
	return captured && (sameWaypoints(points, previous) || m.carried(points, previous))
}

// carried reports whether the file's waypoints are the baseline's moved as far as the file moved the view frame.
func (m *drawioMatcher) carried(points, basePoints []Point) bool {
	at := m.file.frameAt
	if at == (Point{}) {
		return false
	}
	moved := make([]Point, len(basePoints))
	for i, p := range basePoints {
		moved[i] = Point{X: p.X + at.X, Y: p.Y + at.Y}
	}
	return sameWaypoints(points, moved)
}

// plainCell handles a cell without an element: a note, a picture, an end label
// or a compartment row the export wrote, or a shape drawn in draw.io.
func (m *drawioMatcher) plainCell(cell *DrawioCell) {
	base := m.base.Cell(cell.ID)
	if base == nil || base.Kind != "" {
		m.out.Unknown = append(m.out.Unknown, *cell)
		return
	}
	m.matched[cell.ID] = true
	switch {
	case strings.HasPrefix(cell.ID, "note") && cell.Edge:
		if cell.Source != base.Source || cell.Target != base.Target {
			m.out.Notices = append(m.out.Notices, fmt.Sprintf("note %s re-anchored: a Note is about the element its annotation names; the attachment in the file is not imported", strconv.Quote(m.noteText(cell))))
		}
	case strings.HasPrefix(cell.ID, "note") && cell.Vertex:
		m.diffNote(cell, base)
	case strings.HasPrefix(cell.ID, "picture") && cell.Vertex:
		m.diffPicture(cell, base)
	case cell.Vertex && cell.Relative && base.Relative:
		if !near(cell.Geometry.X, base.Geometry.X) || !near(cell.Geometry.Y, base.Geometry.Y) {
			m.out.Notices = append(m.out.Notices, fmt.Sprintf("label %s moved: a Route places a line, not its label; label positions have no annotation yet and are not imported", strconv.Quote(cell.Value)))
		}
	}
}

// noteText is the text of the note an anchor edge joins.
func (m *drawioMatcher) noteText(anchor *DrawioCell) string {
	if note := m.file.Cell(anchor.Source); note != nil {
		return note.Value
	}
	return anchor.Source
}

// diffNote imports a moved, resized or reworded note box; a note emptied of
// its text is reported, as a Note with no text is not a Note.
func (m *drawioMatcher) diffNote(cell, base *DrawioCell) {
	i, err := strconv.Atoi(strings.TrimPrefix(cell.ID, "note"))
	if err != nil || i < 0 || i >= len(m.norm.Notes) {
		return
	}
	text, box := drawioText(cell.Value, cell.Style), boxOf(cell)
	if sameBox(box, boxOf(base)) && text == base.Value {
		return
	}
	note := m.norm.Notes[i]
	if strings.TrimSpace(text) == "" {
		m.out.Notices = append(m.out.Notices, fmt.Sprintf("note %s (%s) was emptied; a Note with no text is not a Note, so the note is left as it was", cell.ID, strconv.Quote(firstLine(base.Value))))
		return
	}
	m.out.Edits = append(m.out.Edits, DrawioEdit{Kind: DrawioEditNote, Cell: cell.ID, Label: text, Origin: note.Origin, View: m.nestedView(base, note.Origin), Index: i,
		Note: &semantics.Note{Text: text, X: box.X, Y: box.Y, Width: box.Width, Height: box.Height, HasSize: true}})
}

// diffPicture imports a moved or resized picture, or one whose image was changed
// to a file the model can locate; embedded data or a URL is reported, since no
// Picture location names them, and the picture keeps its file.
func (m *drawioMatcher) diffPicture(cell, base *DrawioCell) {
	i, err := strconv.Atoi(strings.TrimPrefix(cell.ID, "picture"))
	if err != nil || i < 0 || i >= len(m.norm.Pictures) {
		return
	}
	picture, box := m.norm.Pictures[i], boxOf(cell)
	location, changed := picture.Location, cell.Style["image"] != base.Style["image"]
	if changed {
		if replaced, problem := drawioPictureLocation(cell.Style["image"], picture.Dir, m.guard); problem != "" {
			m.out.Notices = append(m.out.Notices, fmt.Sprintf("picture %s (%s): its image was changed to %s, so the picture keeps its file", cell.ID, picture.Location, problem))
			changed = false
		} else {
			location = replaced
		}
	}
	if !changed && sameBox(box, boxOf(base)) && cell.Value == base.Value {
		return
	}
	m.out.Edits = append(m.out.Edits, DrawioEdit{Kind: DrawioEditPicture, Cell: cell.ID, Label: cell.Value, Origin: picture.Origin, View: m.nestedView(base, picture.Origin), Index: i,
		Picture: &semantics.Picture{Location: location, X: box.X, Y: box.Y, Width: box.Width, Height: box.Height, Alt: cell.Value, Above: picture.Above}})
}

// drawioPictureWithin is location relative to the view's directory dir, or false for a file outside
// dir (an absolute path, a `..`, a symlink out of it, or any absolute path when there is no dir).
func drawioPictureWithin(location, dir string) (string, bool) {
	if dir == "" {
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(location)))
		return location, !filepath.IsAbs(location) && clean != ".." && !strings.HasPrefix(clean, "../")
	}
	base, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	path, err := filepath.Abs(Picture{Location: location, Dir: dir}.Path())
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || drawioOutside(rel) {
		return "", false
	}
	// The file a symlink reaches must be under dir too; the location kept is the link the user named.
	if realBase, err := filepath.EvalSymlinks(base); err == nil {
		if realPath, err := filepath.EvalSymlinks(path); err == nil {
			if realRel, err := filepath.Rel(realBase, realPath); err != nil || drawioOutside(realRel) {
				return "", false
			}
		}
	}
	return filepath.ToSlash(rel), true
}

// drawioOutside is whether a relative path leaves the directory it is relative to.
func drawioOutside(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// drawioPictureLocation is the Picture location (a path relative to the view's directory dir) a draw.io
// image source names; embedded data, a URL, a file outside dir or a non-image is a problem, worded for a notice.
func drawioPictureLocation(src, dir string, guard func(path string) error) (location, problem string) {
	src = strings.TrimSpace(src)
	switch {
	case src == "":
		return "", "no image"
	case strings.HasPrefix(strings.ToLower(src), "data:"):
		return "", "embedded image data, which no Picture location names (a Picture names a file)"
	case strings.HasPrefix(strings.ToLower(src), "file:"):
		u, err := url.Parse(src)
		if err != nil || u.Path == "" || (u.Host != "" && u.Host != "localhost") {
			return "", fmt.Sprintf("%s, a file URL naming no local file", src)
		}
		location = filepath.FromSlash(u.Path)
	case RemotePictureLocation(src):
		return "", fmt.Sprintf("%s, a URL no drawing tool reads", src)
	default:
		location = src
	}
	// The guard is asked before the file system is: a refused file is not so much as looked for.
	if guard != nil && guard(Picture{Location: location, Dir: dir}.Path()) != nil {
		return "", fmt.Sprintf("%s, a file the import may not read", src)
	}
	within, ok := drawioPictureWithin(location, dir)
	if !ok {
		return "", fmt.Sprintf("%s, a file outside the view's directory, which the import does not read", src)
	}
	location = within
	data, err := os.ReadFile(Picture{Location: location, Dir: dir}.Path()) // #nosec G304 -- the user named the file in the diagram.
	if err != nil {
		return "", fmt.Sprintf("%q, a file that does not read", location)
	}
	if imagefile.ContentType(data) == "" {
		return "", fmt.Sprintf("%q, which is not an image", location)
	}
	if err := CheckPicture(location, data); err != nil {
		return "", fmt.Sprintf("%q, which is not drawn: %v", location, err)
	}
	return location, ""
}

// firstLine is the first line of text, for a notice naming a note.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

// canvas imports a changed page size as the view's Canvas.
func (m *drawioMatcher) canvas() {
	if near(m.file.PageWidth, m.base.PageWidth) && near(m.file.PageHeight, m.base.PageHeight) {
		return
	}
	unit := m.file.Unit
	if unit == "" && m.norm.Canvas != nil {
		unit = m.norm.Canvas.Unit
	}
	m.out.Edits = append(m.out.Edits, DrawioEdit{Kind: DrawioEditCanvas, Cell: "page", FQN: m.norm.View,
		Canvas: &semantics.Canvas{Unit: unit, Width: m.file.PageWidth, Height: m.file.PageHeight, HasSize: true}})
}

// deleted lists the baseline's semantic cells the file no longer holds.
func (m *drawioMatcher) deleted() {
	var gone []string
	for i := range m.base.Cells {
		cell := &m.base.Cells[i]
		if m.matched[cell.ID] {
			continue
		}
		switch {
		case cell.FQN != "":
			gone = append(gone, cell.FQN)
		case cell.Edge && cell.Kind != "":
			gone = append(gone, m.edgeLabel(cell, m.base))
		}
	}
	sort.Strings(gone)
	m.out.Deleted = gone
}

// The draw.io style keys a Style annotation states, for a node and for an edge.
var (
	drawioVertexStyleKeys = []string{"fillColor", "strokeColor", "strokeWidth", "fontColor", "fontFamily", "fontSize", "fontStyle"}
	drawioEdgeStyleKeys   = []string{"strokeColor", "strokeWidth", "fontColor", "fontFamily", "fontSize", "fontStyle"}
)

// styleDiff is the Style the element needs for the file's colours, line width and font:
// the current one, each key the file changed overriding it. The second result
// is false when nothing changed; a nil Style with true clears the current one.
func styleDiff(file, base map[string]string, current *Style, keys []string) (*semantics.Style, bool) {
	out := semantics.Style{}
	if current != nil {
		out = semantics.Style{Fill: current.Fill, Line: current.Line, LineWidth: current.LineWidth, Text: current.Text, Font: current.Font, FontSize: current.FontSize, Bold: current.Bold, Italic: current.Italic}
	}
	changed := false
	for _, key := range keys {
		fv, bv := file[key], base[key]
		if fv == bv {
			continue
		}
		changed = true
		switch key {
		case "fillColor":
			out.Fill = drawioColour(fv)
		case "strokeColor":
			out.Line = drawioColour(fv)
		case "strokeWidth":
			out.LineWidth = drawioLineWidth(fv)
		case "fontColor":
			out.Text = drawioColour(fv)
		case "fontFamily":
			out.Font = fv
		case "fontSize":
			out.FontSize, _ = strconv.ParseFloat(fv, 64)
		case "fontStyle":
			bits, _ := strconv.Atoi(fv)
			out.Bold, out.Italic = bits&1 != 0, bits&2 != 0
		}
	}
	if !changed {
		return nil, false
	}
	if out.Empty() {
		return nil, current != nil
	}
	return &out, true
}

// drawioColour is a draw.io colour as a Style states it: `#RRGGBB`, or ""
// for `none`, `default` and anything that is no hexadecimal colour.
func drawioColour(v string) string {
	if len(v) == 7 && v[0] == '#' {
		if _, err := strconv.ParseUint(v[1:], 16, 32); err == nil {
			return strings.ToUpper(v)
		}
	}
	return ""
}

// boxOf is a cell's box; fullBox the box it expands to when collapsed.
func boxOf(cell *DrawioCell) DrawioBox { return cell.Geometry }

// sameOwner tells whether two cells, one of each file, are the same owner: the
// same element when both are semantic, else the same cell.
func sameOwner(a, b *DrawioCell) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.FQN != "" || b.FQN != "" {
		return a.FQN == b.FQN
	}
	return a.ID == b.ID
}

// portPlace is where a port sits on an owner of size: a relative port's fraction
// of it plus its offset, an absolute port's box against its own owner's corner.
func portPlace(cell, owner *DrawioCell, size DrawioBox) DrawioBox {
	box := cell.Geometry
	if cell.Relative {
		box.X = cell.Fraction.X*size.Width + cell.Offset.X
		box.Y = cell.Fraction.Y*size.Height + cell.Offset.Y
	} else if owner != nil && owner.Vertex && owner.HasGeometry {
		box.X -= owner.Geometry.X
		box.Y -= owner.Geometry.Y
	}
	return box
}

func fullBox(cell *DrawioCell) DrawioBox {
	box := cell.Geometry
	if cell.Collapsed && cell.Alternate != nil {
		box.Width, box.Height = cell.Alternate.Width, cell.Alternate.Height
	}
	return box
}

func near(a, b float64) bool { return math.Abs(a-b) <= DrawioTolerance }

func sameBox(a, b DrawioBox) bool {
	return near(a.X, b.X) && near(a.Y, b.Y) && near(a.Width, b.Width) && near(a.Height, b.Height)
}

func sameWaypoints(a, b []Point) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !near(a[i].X, b[i].X) || !near(a[i].Y, b[i].Y) {
			return false
		}
	}
	return true
}

// drawioLineWidth is a strokeWidth value as a line width; one that is no
// positive finite number states none, as a cleared key does.
func drawioLineWidth(value string) float64 {
	width, err := strconv.ParseFloat(value, 64)
	if err != nil || width <= 0 || math.IsInf(width, 0) || math.IsNaN(width) {
		return 0
	}
	return width
}
