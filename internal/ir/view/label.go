package view

import (
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// labeller heads the nodes of one rendering the way a diagram names them: a
// node by its name under the namespace every root shares, or under the drawn
// owner that holds it, a type by its own name.
type labeller struct {
	dotPalette Palette
	context    []string         // the shared namespace's names, outermost first
	owned      map[*Node]string // a node's name relative to the nearest drawn owner
	simple     map[*Node]string // a node's distinguishing suffix, when names are drawn simple
	skin       dotSkin          // the DOT skin labels are composed and measured for
	shown      Shown            // the optional notation elements the labels carry
	// nested is what each usage's undrawn membership edge said of it, by node ID
	// (Rendering.nestedFeatures); nil in a form that draws the edges.
	nested map[string]featureMembership
	// pinLines lists a node's parameter pins as label lines, for a form that
	// draws no pin on a tree node.
	pinLines bool
	// listedPin reports a parameter pin the form lists in the node's `parameters`
	// compartment instead of drawing it; nil lists none.
	listedPin func(node *Node, port Port) bool
}

// labelsOf finds the namespace the named roots share — the longest run of
// leading names common to their qualifiers — and, for every node whose
// qualified name continues that of another drawn node, its name below that owner.
// simple instead heads each node by the minimal suffix of its qualified name
// that distinguishes it among the nodes the drawing declares, as a positioned
// drawing of scattered elements names them; omitted lists the node IDs a
// drawing leaves undeclared (nil counts every node). Names are simple too when
// shown leaves out the qualifiers, and the keyword and detail lines are left
// out as shown says.
func labelsOf(roots []*Node, simple bool, omitted map[string]bool, shown Shown) labeller {
	if simple || !shown.Has(ElementQualifiers) {
		return labeller{simple: simpleNames(roots, omitted), shown: shown}
	}
	var context []string
	found := false
	for _, root := range roots {
		if root.Name == "" {
			continue
		}
		names, ok := source.QualifiedNameSegments(root.Name)
		if !ok {
			continue
		}
		qualifier := names[:len(names)-1]
		if !found {
			context, found = qualifier, true
			continue
		}
		n := 0
		for n < len(context) && n < len(qualifier) && context[n] == qualifier[n] {
			n++
		}
		context = context[:n]
	}
	return labeller{context: context, owned: ownedNames(roots), shown: shown}
}

// ownedNames names each node relative to the nearest drawn owner its qualified
// name continues: a drawn node, or the type of a drawn usage, whose members the
// usage's box holds. A root's name is its qualified name; a child named with one
// name is named under its parent, one named with a qualified name stands on its
// own, as a nested view's exposed elements do.
func ownedNames(roots []*Node) map[*Node]string {
	drawn := map[string]bool{}
	qualified := map[*Node][]string{} // the nodes named with a qualifier: the ones to shorten
	var walk func(nodes []*Node, root bool, parent []string)
	walk = func(nodes []*Node, root bool, parent []string) {
		for _, node := range nodes {
			var names []string
			if node.Name != "" {
				segments, ok := source.QualifiedNameSegments(node.Name)
				switch {
				case !ok:
				case len(segments) > 1:
					names, qualified[node] = segments, segments
				case root:
					names = segments
				case parent != nil:
					names = append(slices.Clone(parent), segments[0])
				}
			}
			if names != nil {
				drawn[source.QualifiedNameOf(names)] = true
			}
			for _, typ := range drawnTypes(node) {
				drawn[typ] = true
			}
			walk(node.Children, false, names)
		}
	}
	walk(roots, true, nil)
	owned := map[*Node]string{}
	for node, names := range qualified {
		for n := len(names) - 1; n > 0; n-- {
			if drawn[source.QualifiedNameOf(names[:n])] {
				owned[node] = source.QualifiedNameOf(names[n:])
				break
			}
		}
	}
	return owned
}

// simpleNames is each node's minimal distinguishing suffix: its last name
// segment, extended back over the qualifier until no other node of the
// rendering ends in the same segments; a name that does not parse keeps its
// whole spelling, as a node outside the map reports.
func simpleNames(roots []*Node, omitted map[string]bool) map[*Node]string {
	names := map[*Node][]string{}
	groups := map[string][]*Node{}
	var walk func(nodes []*Node)
	walk = func(nodes []*Node) {
		for _, node := range nodes {
			if !omitted[node.ID] {
				if segments, ok := source.QualifiedNameSegments(node.Name); ok && len(segments) > 0 {
					names[node] = segments
					last := segments[len(segments)-1]
					groups[last] = append(groups[last], node)
				}
			}
			walk(node.Children)
		}
	}
	walk(roots)
	out := map[*Node]string{}
	for _, group := range groups {
		for _, node := range group {
			segments := names[node]
			n := 1
			for n < len(segments) && !distinctSuffix(names, group, node, segments, n) {
				n++
			}
			if n == len(segments) {
				out[node] = node.Name
			} else {
				out[node] = source.QualifiedNameOf(segments[len(segments)-n:])
			}
		}
	}
	return out
}

// distinctSuffix reports whether node's trailing n segments end the name of no
// other node in its last-segment group.
func distinctSuffix(names map[*Node][]string, group []*Node, node *Node, segments []string, n int) bool {
	tail := segments[len(segments)-n:]
	for _, other := range group {
		theirs := names[other]
		if other != node && len(theirs) >= n && slices.Equal(theirs[len(theirs)-n:], tail) {
			return false
		}
	}
	return true
}

// drawnTypes are the qualified names of the types a node's box draws the members
// of: the elements its typings resolved to, else the typings as written.
func drawnTypes(node *Node) []string {
	if len(node.Typings) > 0 {
		return node.Typings
	}
	var types []string
	for _, typ := range source.ReferenceQualifiedNames(node.Type) {
		types = append(types, source.QualifiedNameOf(typ))
	}
	return types
}

// name is a node's name below its nearest drawn owner, or else with the
// shared namespace left off the front.
func (l labeller) name(node *Node) string {
	if l.simple != nil {
		if name, ok := l.simple[node]; ok {
			return name
		}
		return node.Name
	}
	if name, ok := l.owned[node]; ok {
		return name
	}
	if len(l.context) == 0 {
		return node.Name
	}
	names, ok := source.QualifiedNameSegments(node.Name)
	if !ok || len(names) <= len(l.context) || !slices.Equal(names[:len(l.context)], l.context) {
		return node.Name
	}
	return source.QualifiedNameOf(names[len(l.context):])
}

// shown is the name a diagram shows for a node: its Name, unless a migration
// made that up, in which case the node is drawn as its source drew it, unnamed.
func shown(node *Node) string {
	if node.NameSynthesized {
		return ""
	}
	return node.Name
}

// DisplayText decodes notation text's escapes for a drawn label: a carriage
// return is a line break and the other control escapes have no glyph, so they
// are dropped.
func DisplayText(raw string) string { return glyphs(source.Unescape(raw)) }

// glyphs is decoded text as a label draws it: a carriage return a line break,
// the control characters with no glyph dropped.
func glyphs(text string) string {
	if !strings.ContainsAny(text, "\r\b\f") {
		return text
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.NewReplacer("\r", "\n", "\b", "", "\f", "").Replace(text)
}

// head is the first line of a node's diagram label: its name, followed by
// " : Type" for a typed usage, each type by the name it ends in. A node with no
// shown name leads with " : Type" alone when typed, else with its Text — what
// it does, when the renderer found that — else with its kind.
func (l labeller) head(node *Node) string {
	switch name, typ := shown(node), node.Type; {
	case name == "" && annotationKind(node.Kind) && node.Detail != "":
		return l.text(node.Detail)
	case name == "" && typ == "" && node.Text != "":
		return l.text(node.Text)
	case name == "" && typ == "" && itemBox(node):
		// An item box with its text hidden is its keyword and arrow alone.
		return ""
	case name == "" && typ == "":
		return node.Kind
	case name == "":
		return l.typeText(node)
	case typ == "":
		return l.text(usagePrefix(node.Inherited)+l.name(node)) + l.multiplicity(node)
	default:
		return l.text(usagePrefix(node.Inherited)+l.name(node)) + l.multiplicity(node) + l.text(" : "+source.ReferenceEndNames(typ))
	}
}

// multiplicity is the multiplicity a nested usage's name is followed by, `wheels[4]`, when no
// membership edge is drawn to carry it.
func (l labeller) multiplicity(node *Node) string {
	return l.nested[node.ID].multiplicity
}

// kindKeyword is the kind a node's keyword line names. A nested referential usage of a kind
// that could be composite, which no hollow diamond is drawn to say, is `ref` before its kind
// keyword and after its modifiers: «ref part», «abstract ref part».
func (l labeller) kindKeyword(node *Node) string {
	keyword := ast.NotationKeyword(node.Kind)
	if !l.nested[node.ID].reference || !composableKind(keyword) {
		return node.Kind
	}
	return strings.TrimSuffix(node.Kind, keyword) + "ref " + keyword
}

// composableKind reports a kind keyword whose usage is composite unless it is declared `ref`,
// so that only a `ref` tells the two apart. Every other kind settles its membership alone: an
// attribute, a port, an end, a subject, a performed action or a succession is referential by
// what it is, and its keyword says so.
func composableKind(keyword string) bool {
	first, _, _ := strings.Cut(keyword, " ")
	switch first {
	case "part", "item", "occurrence", "individual", "snapshot", "timeslice",
		"action", "state", "calc", "constraint", "requirement", "concern",
		"case", "analysis", "verification", "use", "view", "viewpoint", "rendering",
		"connection", "interface", "allocation", "flow", "message", "metadata":
		return true
	}
	return false
}

// headName splits the head of a named node at its name: the text before the
// name — the usage prefix and, of a qualified name, its owning segments — and
// the name's last segment as the label shows it. An unnamed node has "", "".
func (l labeller) headName(node *Node) (before, name string) {
	if shown(node) == "" {
		return "", ""
	}
	before, name = usagePrefix(node.Inherited), l.name(node)
	if segments, ok := source.QualifiedNameSegments(name); ok && len(segments) > 1 {
		before += l.text(source.QualifiedNameOf(segments[:len(segments)-1]) + "::")
		return before, glyphs(segments[len(segments)-1])
	}
	return before, l.text(name)
}

// usagePrefix is the notation's prefix before a shown usage name: `^` for a
// usage the owner it is drawn under does not declare (SysML v2 §8.2.3.6
// `el-prefix`), nothing for one the owner declares.
func usagePrefix(inherited bool) string {
	if inherited {
		return "^"
	}
	return ""
}

// typeText is a node's type as its label writes it, `: Type`, by the name it ends in.
func (l labeller) typeText(node *Node) string {
	return ": " + l.text(source.ReferenceEndNames(node.Type))
}

// text is notation text as a label shows it: escapes decoded, and in Cameo's
// look the names bare, as Cameo's names carry no quotes.
func (l labeller) text(raw string) string {
	if l.skin.cameo {
		raw = bareNames(raw)
	}
	return DisplayText(raw)
}

// bareNames drops the quotes off every unrestricted name in notation text, whose
// escapes stay for DisplayText to decode; a string literal's text is kept whole.
func bareNames(text string) string {
	if !strings.ContainsRune(text, '\'') {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	var quote byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0 && c == '\\' && i+1 < len(text):
			b.WriteByte(c)
			i++
			b.WriteByte(text[i])
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
			if c == '"' {
				b.WriteByte(c)
			}
		case quote == c:
			quote = 0
			if c == '"' {
				b.WriteByte(c)
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// headLines is the head split at the line breaks its escapes decode to, each
// line headed separately by every form's label writer.
func (l labeller) headLines(node *Node) []string {
	head := l.head(node)
	if head == "" {
		return nil
	}
	return strings.Split(head, "\n")
}

// keyworded reports whether a node's label has a keyword line, the kind in
// guillemets after the head: every node whose head is a name or a type. A head
// saying what the node does stands alone, as the kind is nothing beside it.
func keyworded(node *Node) bool {
	// A documentation or textual representation is headed by its keyword even
	// unnamed (§8.2.3.4); a comment only when it has a name or a locale to head.
	if node.Kind == docKind || node.Kind == repKind {
		return true
	}
	if node.Kind == commentKind {
		return shown(node) != "" || node.Detail != ""
	}
	return shown(node) != "" || node.Type != "" || itemBox(node) || statementKind(node.Kind)
}

// headed reports whether a node's head says something of the node's own — a
// name, a type or what it does — rather than its kind alone.
func headed(node *Node) bool {
	return keyworded(node) || node.Text != ""
}

// keyworded reports whether the skin writes a node's keyword line: Cameo shows
// none on a state or an action, whose notation says their kind already.
func (l labeller) keyworded(node *Node) bool {
	if l.skin.cameo && (node.Kind == "state" || node.Kind == "action" || statementKind(node.Kind)) {
		return false
	}
	return keyworded(node)
}

// The marks the figures set in the top-left corner of a send action node (a
// pentagon pointing out of the node, U+2B53) and an accept action node (the
// notched flag the UML accept-event action wears, U+2691 standing in for it).
const (
	sendMark   = "⭓"
	acceptMark = "⚑"
)

// kindMark is the figure in the corner of a node's box, "" for a kind with none.
func kindMark(kind string) string {
	switch kind {
	case sendActionKind:
		return sendMark
	case acceptActionKind:
		return acceptMark
	}
	return ""
}

// mark is the corner mark the skin writes on a node: the kind's, when the
// rendering shows keywords; Cameo marks none.
func (l labeller) mark(node *Node) string {
	if !l.shown.Has(ElementKeywords) || l.skin.cameo {
		return ""
	}
	return kindMark(node.Kind)
}

// marked leads a keyword line with the node's corner mark, when it has one.
func marked(mark, keyword string) string {
	if mark == "" {
		return keyword
	}
	return mark + " " + keyword
}

// keyword is a node's keyword line, the kind in guillemets, or "" when the
// skin writes none for it or the node's Layout hides it.
func (l labeller) keyword(node *Node) string {
	if !l.shown.Has(ElementKeywords) || !l.keyworded(node) || keywordHidden(node) {
		return ""
	}
	if node.Kind == swimlaneKind {
		return "«" + performerKeyword + "»"
	}
	return "«" + l.kindKeyword(node) + "»"
}

// keywordHidden reports whether node's Layout switches its keyword line off.
func keywordHidden(node *Node) bool {
	return node.Geometry != nil && node.Geometry.Hidden.Keyword
}

// details are the lines of a node's label after its title: its notes, one
// entry a line.
func (l labeller) details(node *Node) []string {
	var lines []string
	switch {
	case annotationKind(node.Kind):
		return l.annotationLines(node)
	case !l.shown.Has(ElementCompartments):
		return nil
	case l.skin.cameo && ast.NotationKeyword(node.Kind) == "state":
		if detail := cameoStateDetail(node); detail != "" {
			lines = cameoStateDetails(detail)
		}
	case node.Detail == "":
	case l.skin.cameo:
		lines = []string{bareNames(node.Detail)}
	default:
		lines = []string{node.Detail}
	}
	if arrow := itemArrow(node); arrow != "" {
		// An item box on a connection line ends in the arrow the item goes by.
		lines = append(lines, arrow)
	}
	return lines
}

// annotationLines are the lines of an annotation node's label after its head:
// its locale or language, then its body — the head is the body itself when
// the annotation has no name (§8.2.3.4, comment-without-keyword).
func (l labeller) annotationLines(node *Node) []string {
	var lines []string
	if node.Detail != "" && shown(node) != "" {
		lines = append(lines, node.Detail)
	}
	if node.Text != "" && (shown(node) != "" || node.Detail != "") {
		lines = append(lines, strings.Split(l.text(node.Text), "\n")...)
	}
	return lines
}

// lines is a node's diagram label in the order the block notation stacks a
// header: the keyword line when the node has one, the head under it, then the
// notes. Every entry is a single line: a name that escapes a line break heads
// several entries.
func (l labeller) lines(node *Node) []string {
	return append(l.headerLines(node), l.compartmentLines(node)...)
}

// headerLines are a node's lines above its compartments: keyword, head,
// «parallel», details and parameters.
func (l labeller) headerLines(node *Node) []string {
	var lines []string
	if keyword := l.keyword(node); keyword != "" {
		lines = append(lines, keyword)
	}
	lines = append(lines, l.headLines(node)...)
	lines = append(lines, l.parallel(node)...)
	lines = append(lines, l.details(node)...)
	return append(lines, l.parameterLines(node)...)
}

// parallelKeyword is the line the name compartment of a parallel state ends in.
const parallelKeyword = "«parallel»"

// parallel is the «parallel» line of a parallel state's name compartment, under
// its name, when the rendering shows keywords; none otherwise.
func (l labeller) parallel(node *Node) []string {
	if !node.Parallel || !l.shown.Has(ElementKeywords) {
		return nil
	}
	return []string{parallelKeyword}
}

// titleLines joins the keyword to the first head line for a container title.
func (l labeller) titleLines(node *Node) []string {
	head := l.headLines(node)
	lines := make([]string, 0, len(head)+len(l.details(node)))
	if keyword := l.keyword(node); keyword != "" && len(head) == 0 {
		head = []string{keyword}
	} else if keyword != "" {
		head[0] = keyword + " " + head[0]
	}
	lines = append(lines, head...)
	lines = append(lines, l.parallel(node)...)
	lines = append(lines, l.details(node)...)
	lines = append(lines, l.parameterLines(node)...)
	return append(lines, l.compartmentLines(node)...)
}

// lists reports whether the node's pin is listed in its `parameters` compartment:
// every pin where pinLines asks, else one listedPin names under shown compartments.
func (l labeller) lists(node *Node, port Port) bool {
	return l.pinLines || l.shown.Has(ElementCompartments) && l.listedPin != nil && l.listedPin(node, port)
}

// parameterLines are the node's listed parameter pins as the notation's
// `parameters` compartment, `in x : Integer` a line under the heading.
func (l labeller) parameterLines(node *Node) []string {
	var lines []string
	for _, port := range node.Ports {
		if l.lists(node, port) {
			lines = append(lines, parameterPinLine(port))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return append([]string{"parameters"}, lines...)
}

// cameoStateDetail is a state's detail as Cameo writes it: its notes, then each
// behavior compartment as `entry / a, b`, the kind alone for an unnamed one.
func cameoStateDetail(node *Node) string {
	detail := node.Detail
	for _, compartment := range node.Compartments {
		if !stateActionCompartment(compartment.Name) {
			continue
		}
		var names []string
		for _, row := range compartment.Rows {
			switch {
			case row.Name != "":
				names = append(names, row.Name)
			case row.Type != "":
				names = append(names, source.ReferenceEndNames(row.Type))
			case !strings.HasPrefix(row.Text, "action"):
				names = append(names, row.Text)
			}
		}
		line := compartment.Name
		if len(names) > 0 {
			line += " / " + strings.Join(names, ", ")
		}
		detail = detailWith(detail, line)
	}
	return detail
}

// stateActionCompartment reports whether a compartment name is a state's
// `entry`, `do` or `exit` compartment.
func stateActionCompartment(name string) bool {
	return name == "entry" || name == "do" || name == "exit"
}

// cameoStateDetails splits a state's detail into Cameo's compartment lines, one
// per behaviour, and drops the `initial` marker the initial dot already draws.
// The detail is split as notation, so a name quoting a comma stays one; the
// names are bare.
func cameoStateDetails(detail string) []string {
	var lines []string
	for _, part := range splitNotation(detail, ", ") {
		part = bareNames(part)
		keyword := stateDetailKeyword(part)
		switch {
		case part == "initial":
		case len(lines) > 0 && !keyword:
			lines[len(lines)-1] += ", " + part
		default:
			lines = append(lines, part)
		}
	}
	return lines
}

// splitNotation splits notation text at every sep outside its quoted names and
// string literals, escapes within them stepped over.
func splitNotation(text, sep string) []string {
	var parts []string
	var quote byte
	start := 0
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case quote != 0 && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
		case c == '\'' || c == '"':
			quote = c
		case strings.HasPrefix(text[i:], sep):
			parts = append(parts, text[start:i])
			i += len(sep) - 1
			start = i + 1
		}
	}
	return append(parts, text[start:])
}

// stateDetailKeyword reports whether a detail part opens a behaviour line.
func stateDetailKeyword(part string) bool {
	word, _, _ := strings.Cut(part, " ")
	switch word {
	case "entry", "do", "exit":
		return true
	}
	return false
}
