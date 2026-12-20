package view

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// DrawioStructureKind says what a structural edit does to the model.
type DrawioStructureKind int

const (
	// DrawioAddMember declares the element a shape drawn in draw.io names.
	DrawioAddMember DrawioStructureKind = iota
	// DrawioAddConnection declares the connector-like usage a line drawn in draw.io joins two elements with.
	DrawioAddConnection
	// DrawioDelete removes the declaration of an element whose cells the file no longer holds.
	DrawioDelete
)

func (k DrawioStructureKind) String() string {
	switch k {
	case DrawioAddMember:
		return "add"
	case DrawioAddConnection:
		return "connect"
	case DrawioDelete:
		return "delete"
	}
	return "structure"
}

// DrawioStructure is one structural edit of an authoring import: a declaration added for a
// shape or line the export did not write, or one removed with the cells the file dropped.
type DrawioStructure struct {
	Kind DrawioStructureKind
	// Cell is the file's cell for an addition, the baseline's for a deletion.
	Cell string
	// Owner is the namespace an addition is declared in, "" for the document's root.
	Owner string
	// MemberKind is the keyword an addition is declared with: `part def`, `connection`, `transition`.
	MemberKind string
	// Name is the declared name of an addition, which a line may leave empty.
	Name string
	// From and To are a line's ends as its owner's body names them.
	From, To string
	// Target is the element a deletion removes, by qualified name; Origin is its declaration.
	Target string
	Origin Origin

	// What the layout-only import reports this edit as, withdrawn once it is authored.
	unknown, deleted, unmatched string
	// uses are the cells of the added shapes this edit is drawn in or attached to: it is not made without them.
	uses []string
}

// String describes the edit as a report lists it.
func (s DrawioStructure) String() string {
	switch s.Kind {
	case DrawioAddMember:
		return fmt.Sprintf("add %s %s to %s", s.MemberKind, s.Name, drawioNamespace(s.Owner))
	case DrawioAddConnection:
		name := s.MemberKind
		if s.Name != "" {
			name += " " + s.Name
		}
		return fmt.Sprintf("add %s from %s to %s in %s", name, s.From, s.To, drawioNamespace(s.Owner))
	default:
		return "delete " + s.Target
	}
}

func drawioNamespace(owner string) string {
	return cmp.Or(owner, "the root namespace")
}

// coverStructure drops from an authoring import's reports what its structural edits cover.
func (imp *DrawioImport) coverStructure() {
	gone := map[string]bool{}
	imp.Unknown = slices.DeleteFunc(imp.Unknown, func(c DrawioCell) bool { return slices.Contains(imp.explained, c.ID) })
	for _, s := range imp.Structure {
		if s.unknown != "" {
			// The label draw.io keeps as a child of a line is read with the line.
			line := s.Kind == DrawioAddConnection
			imp.Unknown = slices.DeleteFunc(imp.Unknown, func(c DrawioCell) bool { return c.ID == s.unknown || line && c.Parent == s.unknown })
		}
		if s.unmatched != "" {
			if i := slices.Index(imp.Unmatched, s.unmatched); i >= 0 {
				imp.Unmatched = slices.Delete(imp.Unmatched, i, i+1)
			}
		}
		if s.Kind == DrawioDelete {
			gone[s.Target] = true
		}
	}
	// Every deleted cell is now a deletion, goes with one, or has a notice saying why nothing is deleted.
	if !imp.omitted {
		imp.Deleted = nil
	}
	// Nor is anything stated about what is being deleted.
	imp.Edits = slices.DeleteFunc(imp.Edits, func(e DrawioEdit) bool {
		name := cmp.Or(e.Declared, e.FQN)
		return name != "" && (gone[name] || drawioWithinAny(name, gone))
	})
}

// Refuse drops the structural edit at i, which the model editor refused for reason, and with it every edit drawn
// in or attached to the shape it would have added: applied without it they would land on a namesake.
func (imp *DrawioImport) Refuse(i int, reason string) {
	refused := imp.Structure[i]
	imp.Notices = append(imp.Notices, fmt.Sprintf("not imported: %s: %s", refused, reason))
	imp.Structure = slices.Delete(imp.Structure, i, i+1)
	dropped := map[string]bool{refused.Cell: true}
	if refused.Kind != DrawioAddMember {
		if refused.Kind == DrawioAddConnection {
			imp.unplace(func(e DrawioEdit) bool { return dropped[e.Cell] })
		}
		return
	}
	for more := true; more; {
		more = false
		imp.Structure = slices.DeleteFunc(imp.Structure, func(e DrawioStructure) bool {
			at := slices.IndexFunc(e.uses, func(cell string) bool { return dropped[cell] })
			if at < 0 {
				return false
			}
			imp.Notices = append(imp.Notices, fmt.Sprintf("not imported: %s: it is drawn in or attached to cell %s, which is not imported", e, e.uses[at]))
			if e.Kind != DrawioDelete {
				dropped[e.Cell], more = true, more || e.Kind == DrawioAddMember
			}
			return true
		})
	}
	// Nor is what was not added placed.
	imp.unplace(func(e DrawioEdit) bool { return dropped[e.Cell] })
}

// Unplace drops the Layout edit at i, of a shape the import adds and the view has nowhere to place.
func (imp *DrawioImport) Unplace(i int) {
	cell := imp.Edits[i].Cell
	imp.unplace(func(e DrawioEdit) bool { return e.Kind == DrawioEditLayout && e.Cell == cell })
}

// unplace drops the edits of the cells that are not placed after all, and with them the Layouts kept only
// for their placing: a view the file places nothing else in stays laid out automatically.
func (imp *DrawioImport) unplace(dropped func(DrawioEdit) bool) {
	if imp.unplaced == nil {
		imp.unplaced = map[string]bool{}
	}
	imp.Edits = slices.DeleteFunc(imp.Edits, func(e DrawioEdit) bool {
		if !dropped(e) {
			return false
		}
		imp.unplaced[e.Cell] = true
		return true
	})
	// A placing stated only for dropped ones goes with them, and so does what was stated for it in turn.
	for more := true; more; {
		more = false
		var gone []string
		imp.Edits = slices.DeleteFunc(imp.Edits, func(e DrawioEdit) bool {
			if len(e.For) == 0 || slices.ContainsFunc(e.For, func(cell string) bool { return !imp.unplaced[cell] }) {
				return false
			}
			gone = append(gone, e.Cell)
			return true
		})
		for _, cell := range gone {
			if !imp.unplaced[cell] && !slices.ContainsFunc(imp.Edits, func(e DrawioEdit) bool { return e.Kind == DrawioEditLayout && e.Cell == cell }) {
				imp.unplaced[cell], more = true, true
			}
		}
	}
}

// Planned counts the edits the import applies: the annotations and renames, and the structural edits once authored.
func (imp *DrawioImport) Planned() int {
	return len(imp.Edits) + len(imp.Structure)
}

func drawioWithinAny(name string, owners map[string]bool) bool {
	for owner := range owners {
		if drawioWithin(name, owner) {
			return true
		}
	}
	return false
}

// drawioWithin reports whether name is a member, at any depth, of owner.
func drawioWithin(name, owner string) bool {
	return owner != "" && len(name) > len(owner)+2 && strings.HasPrefix(name, owner+"::")
}

// drawioSegments splits a qualified name at the `::` outside its quoted names, each kept as spelled.
func drawioSegments(name string) []string {
	var out []string
	start, quoted := 0, false
	for i := 0; i < len(name); i++ {
		switch {
		case name[i] == '\\' && quoted:
			i++
		case name[i] == '\'':
			quoted = !quoted
		case !quoted && strings.HasPrefix(name[i:], "::"):
			out = append(out, name[start:i])
			start = i + 2
			i++
		}
	}
	return append(out, name[start:])
}

// drawioOwnerOf is the namespace a qualified name is declared in, "" for a root's.
func drawioOwnerOf(name string) string {
	segments := drawioSegments(name)
	return strings.Join(segments[:len(segments)-1], "::")
}

// drawioDeclaredEdges are the lines a declaration of its own states, which deleting the line can remove; the
// others — a composition, a typing, a specialization — are read off the declaration of one of their ends.
var drawioDeclaredEdges = map[EdgeKind]bool{
	EdgeConnection: true, EdgeTransition: true, EdgeSuccession: true, EdgeFlow: true, EdgeBinding: true,
}

// drawioStructure reads the structural edits an authoring import would make.
type drawioStructure struct {
	m *drawioMatcher
	// added is the qualified name of each shape the file adds, by its cell; kinds the keyword it is declared with.
	added, kinds map[string]string
	out          []DrawioStructure
	notices      []string
	omitted      bool
	// explained are the shapes a notice of the library's says are not imported.
	explained []string
	// shapes are the shapes the file adds, by cell; shifts the frame shift of each one placed.
	shapes map[string]*drawioShape
	shifts map[string]DrawioBox
	// pins are the Layouts stated only to place an addition in a frame, placed the cells of the additions placed.
	pins   []int
	placed []string
}

// readStructure records what the file drew or deleted as the import's structural edits.
func (m *drawioMatcher) readStructure() {
	s := &drawioStructure{m: m, added: map[string]string{}, kinds: map[string]string{}}
	s.deletions()
	s.addShapes()
	s.lines()
	// A container pinned to place an addition in its frame is pinned for as long as one is placed.
	for _, at := range s.pins {
		m.out.Edits[at].For = s.placed
	}
	m.out.Structure, m.out.omitted, m.out.explained = s.out, s.omitted, s.explained
	m.out.Notices = append(m.out.Notices, s.notices...)
}

func (s *drawioStructure) notice(format string, args ...any) {
	s.notices = append(s.notices, fmt.Sprintf(format, args...))
}

// deletions removes the declared lines the file dropped, then the elements none of whose cells it kept;
// a member of a deleted element goes with it.
func (s *drawioStructure) deletions() {
	m := s.m
	if s.exportOmits() {
		return
	}
	d := &drawioDeletions{s: s, kept: map[string]bool{}, seen: map[Origin]bool{}, drawn: s.keptLineOrigins(), names: map[string]bool{}}
	for i := range m.file.Cells {
		if cell := &m.file.Cells[i]; cell.Vertex && cell.FQN != "" {
			d.kept[cell.FQN] = true
		}
	}
	for i := range m.base.Cells {
		base := &m.base.Cells[i]
		if m.matched[base.ID] {
			continue
		}
		switch {
		case base.Edge && base.Kind != "":
			d.line(base)
		case base.FQN != "" && base.Vertex:
			d.element(base)
		}
	}
	s.out = append(s.out, d.outermost()...)
}

// outermost lists the deletions, lines before elements in name order, leaving out what is
// declared in a deleted element: it goes with that element.
func (d *drawioDeletions) outermost() []DrawioStructure {
	gone := map[string]bool{}
	for _, e := range d.elements {
		gone[e.Target] = true
	}
	sort.SliceStable(d.elements, func(i, j int) bool { return d.elements[i].Target < d.elements[j].Target })
	var out []DrawioStructure
	for _, e := range slices.Concat(d.lines, d.elements) {
		if !drawioWithinAny(e.Target, gone) {
			out = append(out, e)
		}
	}
	return out
}

// keptLineOrigins are the declarations a line the file kept still draws.
func (s *drawioStructure) keptLineOrigins() map[Origin]bool {
	m := s.m
	drawn := map[Origin]bool{}
	for i := range m.base.Cells {
		base := &m.base.Cells[i]
		if !base.Edge || !m.matched[base.ID] {
			continue
		}
		if edge, ok := s.edge(base); ok && edge.Origin.Located() {
			drawn[edge.Origin] = true
		}
	}
	return drawn
}

// drawioDeletions collects what the file deleted: the lines and the elements, apart.
type drawioDeletions struct {
	s *drawioStructure
	// kept are the elements a cell of the file still draws, or that are drawn where they are not declared.
	kept map[string]bool
	seen map[Origin]bool
	// drawn are the declarations a line the file kept still draws: one drawn as several lines keeps the rest.
	drawn map[Origin]bool
	// names are the declarations already deleted, by name.
	names           map[string]bool
	lines, elements []DrawioStructure
}

// line deletes the declaration of a baseline line the file dropped, or says why nothing is deleted.
func (d *drawioDeletions) line(base *DrawioCell) {
	s, m := d.s, d.s.m
	label := m.edgeLabel(base, m.base)
	edge, ok := s.edge(base)
	if !ok || !d.detached(base, label) {
		return
	}
	if !drawioDeclaredEdges[edge.Kind] {
		if !s.endDeleted(base) {
			s.notice("%s was deleted from the file: the line is read off the declaration of one of its ends, which states it, so nothing is deleted", label)
		}
		return
	}
	if !edge.Origin.Located() || edge.InheritedBy.Located() {
		s.notice("%s was deleted from the file: the rendering names no declaration of its own for it here, so nothing is deleted", label)
		return
	}
	if d.seen[edge.Origin] {
		return
	}
	d.seen[edge.Origin] = true
	if d.drawn[edge.Origin] {
		s.notice("%s was deleted from the file: its declaration draws other lines the file kept, so nothing is deleted", label)
		return
	}
	name := m.w.siteName(edge.Origin)
	if name == "" {
		s.notice("%s was deleted from the file: its declaration has no name for the model editor to delete it by, so nothing is deleted", label)
		return
	}
	d.names[name] = true
	d.lines = append(d.lines, DrawioStructure{Kind: DrawioDelete, Cell: base.ID, Target: name, Origin: edge.Origin, deleted: label})
}

// detached reports whether the file no longer draws a baseline line: one it re-attached to other ends is
// not deleted, and one draw.io left with a loose end where its end was deleted is deleted with that end.
func (d *drawioDeletions) detached(base *DrawioCell, label string) bool {
	s, m := d.s, d.s.m
	moved := m.file.Cell(base.ID)
	if moved == nil || !moved.Edge {
		return true
	}
	if !s.endDeleted(base) || m.file.Cell(moved.Source) != nil && m.file.Cell(moved.Target) != nil {
		s.notice("%s is attached to other ends in the file: a re-attached line is not imported, and nothing is deleted", label)
		return false
	}
	if at := slices.Index(m.out.Unmatched, m.edgeLabel(moved, m.file)); at >= 0 {
		m.out.Unmatched = slices.Delete(m.out.Unmatched, at, at+1)
	}
	return true
}

// element deletes the element of a baseline shape none of whose cells the file kept, when it is drawn
// where it is declared.
func (d *drawioDeletions) element(base *DrawioCell) {
	s, m := d.s, d.s.m
	if d.kept[base.FQN] || d.names[base.FQN] {
		return
	}
	origin, _ := m.originOf(base.ID)
	node := m.nodes[base.ID]
	if !origin.Located() || m.w.siteName(origin) != base.FQN || node != nil && node.InheritedBy.Located() || m.targetName(base, base) != base.FQN {
		s.notice("%s was deleted from the file: it is drawn here as a member another element inherits or shows, not where it is declared, so nothing is deleted", base.FQN)
		d.kept[base.FQN] = true
		return
	}
	d.names[base.FQN] = true
	d.elements = append(d.elements, DrawioStructure{Kind: DrawioDelete, Cell: base.ID, Target: base.FQN, Origin: origin, deleted: base.FQN})
}

// exportOmits reports, with a notice, that cells are missing from a file not known to have been exported with the
// options this import renders with: they may be elements that export left out, so none is read as a deletion.
func (s *drawioStructure) exportOmits() bool {
	m := s.m
	// The layout that placed the nodes leaves no element out.
	_, exported := drawioLayoutOf(m.file.Render)
	if _, rendered := drawioLayoutOf(m.base.Render); m.file.Render != "" && exported == rendered {
		return false
	}
	missing := slices.ContainsFunc(m.base.Cells, func(base DrawioCell) bool { return base.Kind != "" && !m.matched[base.ID] })
	if !missing {
		return false
	}
	s.omitted = true
	if m.file.Render == "" {
		s.notice("the file does not record the options it was exported with, so a cell missing from it may be an element the export left out: nothing is deleted; export the view again to delete from draw.io")
	} else {
		s.notice("the file was exported with %s and is imported against the view rendered with %s, so a cell missing from it may be an element the export left out: nothing is deleted", strconv.Quote(m.file.Render), strconv.Quote(m.base.Render))
	}
	return true
}

// edge is the rendering's edge a baseline line cell was written for.
func (s *drawioStructure) edge(base *DrawioCell) (Edge, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(base.ID, "e"))
	if err != nil || n < 0 || n >= len(s.m.norm.Edges) {
		return Edge{}, false
	}
	return s.m.norm.Edges[n], true
}

// endDeleted reports whether the file dropped an end of a baseline line too, which alone removes the line.
func (s *drawioStructure) endDeleted(base *DrawioCell) bool {
	return !s.m.matched[base.Source] || !s.m.matched[base.Target]
}

// drawioShape is a shape the file adds, read off its cell.
type drawioShape struct {
	cell       *DrawioCell
	kind, name string
	unmatched  string
}

// addShapes declares the element each shape the export did not write names: a shape drawn in draw.io labelled
// `«kind» name` or `kind name`, a named shape of the library, or a copy of an exported shape retyped to a name of its own.
func (s *drawioStructure) addShapes() {
	m := s.m
	a := &drawioAdditions{s: s, paired: map[*DrawioCell]bool{}, taken: map[string]string{}}
	for _, cell := range m.paired {
		a.paired[cell] = true
	}
	s.shapes, s.shifts = map[string]*drawioShape{}, map[string]DrawioBox{}
	var order []string
	for i := range m.file.Cells {
		cell := &m.file.Cells[i]
		if shape := a.shape(cell); shape != nil {
			s.shapes[cell.ID] = shape
			order = append(order, cell.ID)
		}
	}
	for _, id := range order {
		a.add(id)
	}
	// An owner is declared before what is drawn inside it.
	sort.SliceStable(a.adds, func(i, j int) bool { return a.adds[i].depth < a.adds[j].depth })
	for _, add := range a.adds {
		s.out = append(s.out, add.DrawioStructure)
	}
}

// drawioAdditions collects the members the file's added shapes declare.
type drawioAdditions struct {
	s *drawioStructure
	// paired are the file's cells the export wrote.
	paired map[*DrawioCell]bool
	// taken is the cell that adds each qualified name.
	taken map[string]string
	adds  []drawioPlacedAddition
}

// drawioPlacedAddition is an addition and how deep its shape nests in other added shapes.
type drawioPlacedAddition struct {
	DrawioStructure
	depth int
}

// shape reads the shape a cell of the file adds, nil for a cell that adds none.
func (a *drawioAdditions) shape(cell *DrawioCell) *drawioShape {
	s, m := a.s, a.s.m
	if !cell.Vertex || cell.Relative || a.paired[cell] {
		return nil
	}
	if parent := m.file.Cell(cell.Parent); parent != nil && parent.Edge {
		return nil // a label on a line
	}
	switch {
	case cell.Kind == "" && m.base.Cell(cell.ID) == nil:
		return s.drawnShape(cell)
	case cell.Kind != "" && cell.FQN != "":
		return s.copiedShape(cell)
	}
	return nil
}

// owner names the namespace the shape of a cell is declared in and how deep it nests in added shapes;
// ok is false where the file names none.
func (a *drawioAdditions) owner(id string, depth int) (string, int, bool) {
	s, m := a.s, a.s.m
	cell := m.file.Cell(id)
	for hops := 0; cell != nil && hops < len(m.file.Cells); hops++ {
		parent := m.file.Cell(cell.Parent)
		if parent == nil {
			break
		}
		if shape := s.shapes[parent.ID]; shape != nil {
			return a.within(parent.ID, shape, depth)
		}
		if parent.FQN != "" && parent.Vertex && a.paired[parent] {
			return parent.FQN, depth, true
		}
		cell = parent
	}
	if shape := s.shapes[id]; shape != nil && shape.unmatched != "" {
		// draw.io pastes a copy onto the page's layer wherever it is dropped: it is declared beside its original.
		return drawioOwnerOf(shape.unmatched), depth, true
	}
	within, ok := s.canvasOwner()
	return within, depth, ok
}

// within names an added shape, the holder of another, qualified by its own owner.
func (a *drawioAdditions) within(id string, shape *drawioShape, depth int) (string, int, bool) {
	if depth >= len(a.s.m.file.Cells) {
		return "", depth, false // the file nests its shapes in a cycle
	}
	within, d, ok := a.owner(id, depth+1)
	if within == "" {
		return shape.name, d, ok
	}
	return within + "::" + shape.name, d, ok
}

// add declares the member the shape of a cell adds and lays it out where the file draws it, or says why
// the shape adds nothing.
func (a *drawioAdditions) add(id string) {
	s, m := a.s, a.s.m
	shape := s.shapes[id]
	if holder := s.unreadHolder(shape.cell); holder != "" {
		s.notice("cell %s (%s %s): it is drawn inside cell %s, which is not imported, so neither is this shape", id, shape.kind, shape.name, holder)
		s.explained = append(s.explained, id)
		return
	}
	within, depth, ok := a.owner(id, 0)
	if !ok {
		s.notice("cell %s (%s %s): the view draws elements of no one namespace, so the shape names no owner; draw it inside the element that owns it", id, shape.kind, shape.name)
		return
	}
	fqn := shape.name
	if within != "" {
		fqn = within + "::" + shape.name
	}
	if other, dup := a.taken[fqn]; dup {
		s.notice("cell %s (%s %s): cell %s already adds %s, so this shape adds nothing", id, shape.kind, shape.name, other, fqn)
		return
	}
	a.taken[fqn] = id
	s.added[id], s.kinds[id] = fqn, shape.kind
	add := DrawioStructure{Kind: DrawioAddMember, Cell: id, Owner: within, MemberKind: shape.kind, Name: shape.name, unmatched: shape.unmatched}
	if holder := a.holder(shape.cell); holder != nil && s.shapes[holder.ID] != nil {
		add.uses = []string{holder.ID}
	}
	if shape.unmatched == "" {
		add.unknown = id
	}
	a.adds = append(a.adds, drawioPlacedAddition{add, depth})
	shift, ok := s.shift(m.file.Cell(shape.cell.Parent), within)
	if ok && shape.cell.HasGeometry {
		s.placed = append(s.placed, id)
		s.shifts[id] = shift
		box := fullBox(shape.cell)
		layout := &semantics.Layout{X: box.X - shift.X, Y: box.Y - shift.Y, Width: box.Width, Height: box.Height, HasSize: true}
		m.out.Edits = append(m.out.Edits, DrawioEdit{Kind: DrawioEditLayout, Cell: id, Label: cmp.Or(shape.cell.Label, shape.cell.Value), FQN: fqn, Layout: layout, Moved: true})
	}
}

// holder is the nearest cell around cell that is an added shape or one the export wrote.
func (a *drawioAdditions) holder(cell *DrawioCell) *DrawioCell {
	m := a.s.m
	holder := m.file.Cell(cell.Parent)
	for hops := 0; holder != nil && a.s.shapes[holder.ID] == nil && !a.paired[holder] && hops < len(m.file.Cells); hops++ {
		holder = m.file.Cell(holder.Parent)
	}
	return holder
}

// shift is frameShift for an addition drawn in parent and declared in owner: what the writer adds to the Layout
// of a node drawn where the file draws it. ok is false in a cell that frames no node, left for the view to place.
func (s *drawioStructure) shift(parent *DrawioCell, owner string) (DrawioBox, bool) {
	m := s.m
	// A draw.io group, or any other shape declaring nothing, frames nothing: what it holds is drawn in its holder.
	for hops := 0; parent != nil && parent.Vertex && s.shapes[parent.ID] == nil && m.base.Cell(parent.ID) == nil && hops < len(m.file.Cells); hops++ {
		parent = m.file.Cell(parent.Parent)
	}
	if parent != nil && s.shapes[parent.ID] != nil {
		shift, placed := s.shifts[parent.ID]
		return shift, placed
	}
	frame := ""
	for i := range m.base.Cells {
		base := &m.base.Cells[i]
		paired := m.paired[base.ID]
		// A pasted copy sits on the page's layer: it is placed in the frame of the element that owns it.
		if paired != nil && (paired == parent || parent == nil && paired.Vertex && paired.FQN == owner && m.nodes[base.ID] != nil) {
			frame = base.ID
			break
		}
	}
	if parent != nil && frame == "" {
		return DrawioBox{}, false
	}
	pinned := len(m.out.Edits)
	shift := m.frameShift(&DrawioCell{Parent: frame})
	for at := pinned; at < len(m.out.Edits); at++ {
		s.pins = append(s.pins, at)
	}
	return shift, true
}

// placeLine places the node a view may draw for a named line where the file draws the line's middle: a general
// view draws a named transition or connection as a node of its own, and lists one it cannot place as a row.
func (s *drawioStructure) placeLine(line *DrawioCell, owner, name string) {
	m := s.m
	from, to := m.file.Cell(line.Source), m.file.Cell(line.Target)
	if from == nil || to == nil || !from.HasGeometry || !to.HasGeometry {
		return
	}
	var holder *DrawioCell
	for id, fqn := range s.added {
		if fqn == owner {
			holder = m.file.Cell(id)
		}
	}
	shift, ok := s.shift(holder, owner)
	if !ok {
		return
	}
	path := []Point{drawioCentre(from)}
	path = append(append(path, line.Points...), drawioCentre(to))
	middle := drawioMiddle(path)
	s.placed = append(s.placed, line.ID)
	fqn := name
	if owner != "" {
		fqn = owner + "::" + name
	}
	layout := &semantics.Layout{X: middle.X - shift.X, Y: middle.Y - shift.Y}
	m.out.Edits = append(m.out.Edits, DrawioEdit{Kind: DrawioEditLayout, Cell: line.ID, Label: name, FQN: fqn, Layout: layout, Moved: true})
}

func drawioCentre(cell *DrawioCell) Point {
	box := fullBox(cell)
	return Point{X: box.X + box.Width/2, Y: box.Y + box.Height/2}
}

// drawioMiddle is the point halfway along a path.
func drawioMiddle(path []Point) Point {
	length := 0.0
	for i := 1; i < len(path); i++ {
		length += math.Hypot(path[i].X-path[i-1].X, path[i].Y-path[i-1].Y)
	}
	half := length / 2
	for i := 1; i < len(path); i++ {
		step := math.Hypot(path[i].X-path[i-1].X, path[i].Y-path[i-1].Y)
		if step >= half && step > 0 {
			t := half / step
			return Point{X: path[i-1].X + t*(path[i].X-path[i-1].X), Y: path[i-1].Y + t*(path[i].Y-path[i-1].Y)}
		}
		half -= step
	}
	return path[0]
}

// canvasOwner is the namespace a shape drawn on the canvas is declared in: the one declaring
// every element the view draws at its top, or the view's own where it draws none.
func (s *drawioStructure) canvasOwner() (string, bool) {
	m := s.m
	owners := map[string]bool{}
	for i := range m.base.Cells {
		base := &m.base.Cells[i]
		if !base.Vertex || base.FQN == "" || m.nodes[base.ID] == nil {
			continue
		}
		if parent := m.base.Cell(m.frameOf(base)); parent != nil && parent.Vertex && parent.FQN != "" {
			continue
		}
		owners[drawioOwnerOf(base.FQN)] = true
	}
	switch len(owners) {
	case 0:
		return drawioOwnerOf(m.norm.View), true
	case 1:
		for owner := range owners {
			return owner, true
		}
	}
	return "", false
}

// drawnShape reads a shape drawn in draw.io, nil with a notice when its label declares nothing.
func (s *drawioStructure) drawnShape(cell *DrawioCell) *drawioShape {
	text := strings.TrimSpace(drawioText(cmp.Or(cell.Label, cell.Value), cell.Style))
	if text == "" && cell.Stamp == "" {
		return nil // decoration: a frame, a spacer, a picture
	}
	if cell.Stamp != "" {
		return s.libraryShape(cell, text)
	}
	kind, name, ok := drawioDeclaration(text)
	if !ok || kind == "" {
		s.notice("cell %s (%s): a shape is imported as an element when it is one of the OpenSysML shape library or its label reads `«kind» name` or `kind name`, as `«part def» Engine`; this one is not imported", cell.ID, strconv.Quote(firstLine(text)))
		return nil
	}
	if problem := lexer.NameProblem(name); problem != "" {
		s.notice("cell %s: %s %q %s, so the shape is not imported", cell.ID, kind, name, problem)
		return nil
	}
	return &drawioShape{cell: cell, kind: kind, name: name}
}

// libraryShape reads a shape of the library: its stamp is its kind and its label its name, nil with a notice
// when the label names nothing or writes more than a name.
func (s *drawioStructure) libraryShape(cell *DrawioCell, text string) *drawioShape {
	kind, name, ok := drawioStamped(text, cell.Stamp)
	switch {
	case !ok:
		s.notice("cell %s (%s): the label of %s shape of the library is the element's name, of letters, digits, \"_\" and \"-\"; a type, multiplicity, relationship or value is written in the model, so the shape is not imported", cell.ID, strconv.Quote(firstLine(text)), drawioAKind(cell.Stamp))
	case name == "":
		s.notice("cell %s: %s shape of the library is imported once its label names the element; this one is not imported", cell.ID, drawioAKind(cell.Stamp))
	default:
		return &drawioShape{cell: cell, kind: kind, name: name}
	}
	s.explained = append(s.explained, cell.ID)
	return nil
}

// unreadHolder is the nearest library shape a cell is drawn inside that a notice says is not imported, "" for none.
func (s *drawioStructure) unreadHolder(cell *DrawioCell) string {
	for hops := 0; cell != nil && hops < len(s.m.file.Cells); hops++ {
		if cell = s.m.file.Cell(cell.Parent); cell != nil && slices.Contains(s.explained, cell.ID) {
			return cell.ID
		}
	}
	return ""
}

// drawioAKind is a kind after its indefinite article.
func drawioAKind(kind string) string {
	if strings.ContainsRune("aeiou", rune(kind[0])) {
		return "an " + kind
	}
	return "a " + kind
}

// drawioStamped reads the label of a library shape stamped with a kind: `«kind» name` as any label, else
// the words after any leading keywords as one name, quoted when it is no basic name. The keywords are the
// kind in place of the stamp. ok is false for a label that is more than a name.
func drawioStamped(text, stamp string) (kind, name string, ok bool) {
	words := strings.Fields(text)
	keywords := 0
	if rest, found := strings.CutPrefix(text, "«"); found {
		if kind, text, found = strings.Cut(rest, "»"); !found {
			return "", "", false
		}
		kind, words = strings.Join(strings.Fields(kind), " "), strings.Fields(text)
	} else {
		for keywords < len(words)-1 && drawioKeyword(words[keywords]) {
			keywords++
		}
		for keywords > 0 && !drawioKindWords()[words[keywords-1]] {
			keywords-- // `inverse kinematics` starts with a keyword that declares nothing: it is all name
		}
		kind = strings.Join(words[:keywords], " ")
	}
	kind, name = cmp.Or(kind, stamp), strings.Join(words[keywords:], " ")
	if name == "" || lexer.NameProblem(name) == "" {
		return kind, name, true
	}
	named := words[keywords:]
	if closes := map[string]string{"connect": "to", "allocate": "to", "from": "to", "first": "then"}[named[0]]; closes != "" && slices.Index(named, closes) > 1 || named[0] == "then" && len(named) > 1 {
		return "", "", false // `connect engine to pump` and `then stop` state ends, which a line has from what it is attached to
	}
	for i, word := range named {
		relationship, states := ast.RelationshipKeyword(word)
		if relationship == ast.RelDisjoint {
			states = i+1 < len(named) && named[i+1] == "from" // `two disjoint regions` is a name
		}
		if states && len(named) > 1 || i > 0 && word == "by" && slices.Contains([]string{"typed", "defined"}, named[i-1]) {
			return "", "", false // `engine redefines base` states a relationship, not a name of several words
		}
		if strings.ContainsFunc(word, func(r rune) bool { return r != '_' && r != '-' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			return "", "", false
		}
	}
	return kind, source.UnrestrictedNameText(name), true
}

// drawioKindWords are the keywords a declaration's kind ends in: the last word of every definition and usage
// notation of either language, and of the kinds an import adds that are neither. A reserved word that is
// none (`inverse`, `end`, the `use` of `use case`) declares nothing.
var drawioKindWords = sync.OnceValue(func() map[string]bool {
	kinds := []string{"def", "package", "ref", "feature", "return", "perform", "exhibit", "assert", "not", "fork", "join", "merge", "decide", "message", "analysis", "verification"}
	for kind := range kermlClassifierKinds {
		kinds = append(kinds, kind)
	}
	for kind := ast.DefinitionKind(0); kind.String() != "unknown"; kind++ {
		kinds = append(kinds, kind.String())
	}
	for kind := ast.UsageKind(0); kind.String() != "unknown"; kind++ {
		kinds = append(kinds, kind.String())
	}
	words := map[string]bool{}
	for _, kind := range kinds {
		words[kind[strings.LastIndex(kind, " ")+1:]] = true
	}
	return words
})

// drawioKeyword reports whether a word of a label is reserved by either language a drawing is imported into.
func drawioKeyword(word string) bool {
	return source.IsKeywordIn(word, source.KindSysML) || source.IsKeywordIn(word, source.KindKerML)
}

// copiedShape reads a copy of an exported shape: an element of the copied
// kind once its label names one the original does not.
func (s *drawioStructure) copiedShape(cell *DrawioCell) *drawioShape {
	text := strings.TrimSpace(drawioLabelText(cell))
	kind, name, ok := drawioDeclaration(text)
	if !ok || name == symbols.LastSegment(cell.FQN) {
		return nil // the copy still names the original: reported as unmatched
	}
	if kind == "" {
		kind = cell.Kind
	}
	if problem := lexer.NameProblem(name); problem != "" {
		s.notice("cell %s: %s %q %s, so the copy is not imported", cell.ID, kind, name, problem)
		return nil
	}
	return &drawioShape{cell: cell, kind: kind, name: name, unmatched: cell.FQN}
}

// drawioDeclaration reads a label as a declaration heading: `«kind» name`, on one
// line or two, or `kind name`; a lone name has no kind. ok is false for text carrying more.
func drawioDeclaration(text string) (kind, name string, ok bool) {
	text = strings.Join(strings.Fields(text), " ")
	if rest, found := strings.CutPrefix(text, "«"); found {
		kind, name, found = strings.Cut(rest, "»")
		if !found {
			return "", "", false
		}
		kind, name = strings.TrimSpace(kind), strings.TrimSpace(name)
	} else if i := drawioNameStart(text); i > 0 {
		kind, name = strings.TrimSpace(text[:i]), text[i:]
	} else {
		name = text
	}
	if name != "" && lexer.NameProblem(name) == lexer.NotASingleName {
		return "", "", false
	}
	return kind, name, true
}

// drawioNameStart is where the last word of text starts, a quoted name counting as one word.
func drawioNameStart(text string) int {
	if strings.HasSuffix(text, "'") {
		if i := strings.Index(text, "'"); i < len(text)-1 {
			return i
		}
	}
	return strings.LastIndex(text, " ") + 1
}

// lines declares the connection, transition or other connector-like usage each line drawn in draw.io joins
// two elements with.
func (s *drawioStructure) lines() {
	m := s.m
	for i := range m.file.Cells {
		cell := &m.file.Cells[i]
		if !cell.Edge || cell.Kind != "" || m.base.Cell(cell.ID) != nil {
			continue
		}
		text := strings.TrimSpace(drawioText(cmp.Or(cell.Label, cell.Value), cell.Style))
		if text == "" {
			text = s.lineLabel(cell)
		}
		from, fromKind, okFrom := s.end(cell.Source)
		to, toKind, okTo := s.end(cell.Target)
		if !okFrom || !okTo {
			s.notice("cell %s: a line is imported when both its ends are attached to elements; this one is not imported", cell.ID)
			continue
		}
		kind, name, ok := drawioDeclaration(text)
		if cell.Stamp != "" {
			kind, name, ok = drawioStamped(text, cell.Stamp)
		}
		if !ok {
			s.notice("cell %s (%s): a line is imported when its label is empty or reads `name`, `«kind»` or `«kind» name`; this one is not imported", cell.ID, strconv.Quote(firstLine(text)))
			continue
		}
		if name != "" {
			if problem := lexer.NameProblem(name); problem != "" {
				s.notice("cell %s: %q %s, so the line is not imported", cell.ID, name, problem)
				continue
			}
		}
		if kind == "" {
			kind = cmp.Or(cell.Stamp, drawioLineKind(fromKind, toKind))
		}
		owner := drawioCommonOwner(from, to)
		if end, isType := s.throughType(owner, from, to); isType {
			s.notice("cell %s: a line is imported between usages one body can refer to; %s is a definition or package, or is reached through one, so the line is not imported", cell.ID, end)
			continue
		}
		var uses []string
		for _, end := range []string{cell.Source, cell.Target} {
			if _, added := s.added[end]; added {
				uses = append(uses, end)
			}
		}
		s.out = append(s.out, DrawioStructure{
			Kind: DrawioAddConnection, Cell: cell.ID, Owner: owner, MemberKind: kind, Name: name,
			From: drawioReference(from, owner), To: drawioReference(to, owner), unknown: cell.ID, uses: uses,
		})
		if name != "" {
			s.placeLine(cell, owner, name)
		}
	}
}

// throughType names the first end that is a definition or package, or that the owner reaches through one:
// no feature reference written in the owner's body names such an end.
func (s *drawioStructure) throughType(owner string, ends ...string) (string, bool) {
	kinds := map[string]string{}
	for i := range s.m.file.Cells {
		if cell := &s.m.file.Cells[i]; cell.FQN != "" && cell.Kind != "" {
			kinds[cell.FQN] = cell.Kind
		}
	}
	for id, fqn := range s.added {
		kinds[fqn] = s.kinds[id]
	}
	depth := 0
	if owner != "" {
		depth = len(drawioSegments(owner))
	}
	for _, end := range ends {
		segments := drawioSegments(end)
		for n := depth + 1; n <= len(segments); n++ {
			fields := strings.Fields(kinds[strings.Join(segments[:n], "::")])
			if slices.Contains(fields, "def") || slices.Contains(fields, "package") {
				return end, true
			}
		}
	}
	return "", false
}

// lineLabel is the text of the label draw.io keeps as a child of a line.
func (s *drawioStructure) lineLabel(line *DrawioCell) string {
	for i := range s.m.file.Cells {
		if child := &s.m.file.Cells[i]; child.Parent == line.ID && child.Vertex {
			if text := strings.TrimSpace(drawioText(cmp.Or(child.Label, child.Value), child.Style)); text != "" {
				return text
			}
		}
	}
	return ""
}

// end names the element a line's end is attached to and its kind.
func (s *drawioStructure) end(id string) (name, kind string, ok bool) {
	if fqn, added := s.added[id]; added {
		return fqn, s.kinds[id], true
	}
	cell := s.m.file.Cell(id)
	// A copy the import does not add is no end: it still carries the name of the element it was copied from.
	if cell == nil || cell.FQN == "" || !cell.Vertex || s.shapes[id] != nil {
		return "", "", false
	}
	return cell.FQN, cell.Kind, true
}

// drawioLineKind is what a line with no kind of its own declares: a transition
// between states, a succession between actions, else a connection.
func drawioLineKind(from, to string) string {
	both := func(word string) bool {
		is := func(kind string) bool {
			fields := strings.Fields(kind)
			return slices.Contains(fields, word) && !slices.Contains(fields, "def")
		}
		return is(from) && is(to)
	}
	switch {
	case both("state"):
		return "transition"
	case both("action"):
		return "succession"
	}
	return "connection"
}

// drawioCommonOwner is the innermost namespace both ends are members of.
func drawioCommonOwner(from, to string) string {
	a, b := drawioSegments(from), drawioSegments(to)
	n := 0
	for n < len(a)-1 && n < len(b)-1 && a[n] == b[n] {
		n++
	}
	return strings.Join(a[:n], "::")
}

// drawioReference spells an end as a feature reference from its owner's body.
func drawioReference(name, owner string) string {
	segments := drawioSegments(name)
	if owner != "" {
		segments = segments[len(drawioSegments(owner)):]
	}
	return strings.Join(segments, ".")
}
