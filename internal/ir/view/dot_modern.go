package view

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

func semanticCategory(family string) (int, bool) {
	switch family {
	case "part", "item", "attribute", "enum", "occurrence":
		return 0, true
	case "port", "interface", "connection", "flow":
		return 1, true
	case "action", "state", useCaseLabel:
		return 2, true
	case "requirement", "constraint", "verification":
		return 3, true
	}
	return 0, false
}

func semanticAccent(p Palette, family string) string {
	index, ok := semanticCategory(family)
	if !ok || p == PaletteNone {
		return ""
	}
	if p == PaletteOkabeIto {
		index = [...]int{4, 2, 0, 6}[index]
		return p.Color(index, 8)
	}
	return p.Color(index, 4)
}

func semanticEdgeFamily(kind EdgeKind) string {
	switch kind {
	case EdgeConnection, EdgeFlow, EdgeBinding, EdgeSuccessionFlow, EdgeEvent:
		return "connection"
	case EdgeTransition, EdgeSuccession, EdgePerform, EdgeExhibit:
		return "action"
	case EdgeSatisfy, EdgeVerify, EdgeDerive, EdgeRefine, EdgeRequire, EdgeAssume, EdgeAssert:
		return "requirement"
	}
	return ""
}

func modernTint(accent string) string { return parseHex(accent).tint(.82).hex() }

func modernInk(accent string) string {
	c := parseHex(accent)
	return rgb{c.r*.41 + 20*.59, c.g*.41 + 39*.59, c.b*.41 + 64*.59}.hex()
}

const dotTitleAccentBorder = 2

func (l labeller) labelAccent(node *Node) string {
	if node.Style != nil && node.Style.Text != "" {
		return ""
	}
	return semanticAccent(l.dotPalette, paletteFamily(node.Kind))
}

func modernTitleCell(title, accent string) string {
	if accent == "" {
		return "<td>" + title + "</td>"
	}
	return fmt.Sprintf(`<td align="center" border="%d" sides="L" color="%s" bgcolor="%s">%s</td>`,
		dotTitleAccentBorder, accent, modernTint(accent), title)
}

type dotSwimlaneStyle struct {
	headings      map[string]string
	pilotPosition map[string]bool
	palette       Palette
	legacy        labeller
}

func hasDOTSwimlanes(r *Rendering) bool {
	var found func([]*Node) bool
	found = func(nodes []*Node) bool {
		return slices.ContainsFunc(nodes, func(n *Node) bool { return n.Kind == swimlaneKind || found(n.Children) })
	}
	return found(r.Roots)
}

func (w *dotWriter) applySwimlaneStyle(options Options, edges []Edge) {
	style := &dotSwimlaneStyle{
		headings: map[string]string{}, pilotPosition: map[string]bool{}, palette: options.Palette, legacy: w.labels,
	}
	w.swimlaneStyle = style
	w.skin = skinOf(options.Style)
	if style.palette == "" {
		style.palette = PaletteOkabeIto
	}
	legacy := w.labels
	w.labels.skin, w.labels.dotPalette = w.skin, style.palette
	for id, node := range w.nodes.nodes {
		if node.Kind != swimlaneKind || !w.draws(id) {
			continue
		}
		box, ok := w.boxes[id]
		g := node.Geometry
		if !w.placement.positioned() || !g.placed() || !g.HasSize || !ok {
			if w.snapshot == nil {
				continue
			}
			cluster := w.snapshot.nodes[dotClusterName(id)]
			width, _ := strconv.ParseFloat(cluster.LWidth, 64)
			height, _ := strconv.ParseFloat(cluster.LHeight, 64)
			if heading, fits := w.labels.dotSwimlaneLabel(node, width*72, height*72,
				strings.Contains(cluster.Label, "perform actions")); fits {
				style.headings[id] = heading
				style.pilotPosition[id] = true
			}
			continue
		}
		width, _ := box.size()
		height, _ := w.headroom(node)
		parts := legacy.fitUnaccentedLabel(node, g.Width, max(height, dotLineHeight(dotFitFloor)))
		room := w.swimlaneHeadroom(node, edges)
		if heading, fits := w.labels.dotSwimlaneLabel(node, width, room, len(parts.details) > 0); fits {
			style.headings[id] = heading
		} else {
			style.headings[id] = dotLabelAttribute(legacy.assemble(parts))
			style.pilotPosition[id] = true
		}
	}
}

func (w *dotWriter) swimlaneHeading(node *Node) (string, bool) {
	if w.swimlaneStyle == nil {
		return "", false
	}
	label, ok := w.swimlaneStyle.headings[node.ID]
	return label, ok
}

// dotSwimlaneLabel fits the label without changing the authored lane's box.
func (l labeller) dotSwimlaneLabel(node *Node, width, height float64, detail bool) (string, bool) {
	width -= dotCompartmentPadding
	base := l.sizeOf(node)
	var parts labelParts
	var head []string
	var size, room float64
	ruled := detail
	for size = max(base, dotFitFloor); size >= dotFitFloor; size = max(dotFitFloor, size-1) {
		parts, head, room = l.swimlaneParts(node, width, height, size, ruled, detail)
		if float64(len(head))*dotLineHeight(size) <= room {
			break
		}
		if size == dotFitFloor {
			if !ruled {
				break
			}
			ruled = false
			size = max(base, dotFitFloor) + 1
		}
	}
	if limit := max(1, int(math.Floor(room/dotLineHeight(size)))); len(head) > limit {
		head = head[:limit]
		head[limit-1] = dotEllipsize(head[limit-1], width, size, true)
	}
	if float64(len(head))*dotLineHeight(size) > room {
		for pts := float64(dotFitFloor - 1); pts >= 4; pts-- {
			if heading, ok := l.compactSwimlaneLabel(node, width, height, pts, detail); ok {
				return heading, true
			}
		}
		return "", false
	}
	padSwimlaneHead(head, width, size)
	parts.head = l.sized(0, size, "<b>"+strings.Join(head, "<br/>")+"</b>")
	if !ruled && len(parts.details) > 0 {
		title := parts.head
		if parts.keyword != "" {
			title = parts.keyword + "<br/>" + title
		}
		return dotLabelAttribute("<" + strings.Join(append([]string{title}, parts.details...), "<br/>") + ">"), true
	}
	return dotLabelAttribute(l.assemble(parts)), true
}

// swimlaneParts is the keyword and details of a swimlane label at one size, its wrapped head and the height left for it.
func (l labeller) swimlaneParts(node *Node, width, height, size float64, ruled, detail bool) (labelParts, []string, float64) {
	base := l.sizeOf(node)
	var head []string
	parts := labelParts{}
	room := height
	if ruled {
		room -= dotCompartmentChrome
	}
	if keyword := l.keyword(node); keyword != "" {
		pts := l.fittedKeywordSize(size, base)
		for pts > 1 && dotTextWidth(keyword, pts, false) > width {
			pts--
		}
		parts.keyword = l.sized(0, pts, l.keywordText(dotEscape(keyword)))
		room -= dotLineHeight(pts)
	}
	if detail {
		for _, row := range l.details(node) {
			lines := dotWrap(row, width, size, false)
			parts.details = append(parts.details, l.sized(0, size, dotEscapeLines(lines)))
			room -= float64(len(lines)) * dotLineHeight(size)
		}
	}
	for _, line := range l.headLines(node) {
		head = append(head, dotWrapSwimlaneTitle(line, width, size)...)
	}
	return parts, head, room
}

// padSwimlaneHead cuts each head line to the width and writes its outer spaces as non-breaking ones.
func padSwimlaneHead(head []string, width, size float64) {
	for i, line := range head {
		if dotTextWidth(line, size, true) > width {
			line = dotEllipsize(line, width, size, true)
		}
		trimmed := strings.Trim(line, " ")
		leading := len(line) - len(strings.TrimLeft(line, " "))
		head[i] = strings.Repeat("&#160;", leading) + dotEscape(trimmed) +
			strings.Repeat("&#160;", len(line)-leading-len(trimmed))
	}
}

func (l labeller) compactSwimlaneLabel(node *Node, width, height, pts float64, detail bool) (string, bool) {
	var rows []string
	if keyword := l.keyword(node); keyword != "" {
		if dotTextWidth(keyword, pts, false) > width {
			return "", false
		}
		rows = append(rows, l.keywordText(dotEscape(keyword)))
	}
	maxRows := int(height / dotLineHeight(pts))
	var details []string
	if detail {
		for _, text := range l.details(node) {
			details = append(details, dotWrap(text, width, pts, false)...)
		}
	}
	if maxRows <= len(rows)+len(details) {
		return "", false
	}
	var title []string
	for _, line := range l.headLines(node) {
		title = append(title, dotWrapSwimlaneTitle(line, width, pts)...)
	}
	if limit := maxRows - len(rows) - len(details); len(title) > limit {
		title = title[:limit]
		title[limit-1] = dotEllipsize(title[limit-1], width, pts, true)
	}
	rows = append(rows, "<b>"+dotEscapeLines(title)+"</b>")
	for _, line := range details {
		rows = append(rows, dotEscape(line))
	}
	return dotLabelAttribute("<" + l.sized(0, pts, strings.Join(rows, "<br/>")) + ">"), true
}

func (w *dotWriter) swimlaneHeadroom(node *Node, edges []Edge) float64 {
	box := w.boxes[node.ID]
	bottom := box.high.Y
	for id, inner := range w.boxes {
		if id != node.ID && !w.clusters[id] && inner.high.Y > box.low.Y &&
			inner.low.X < box.high.X && inner.high.X > box.low.X {
			bottom = min(bottom, max(box.low.Y, inner.low.Y))
		}
	}
	for _, e := range edges {
		if len(e.Route) < 2 {
			continue
		}
		points := w.pinnedRoute(e)
		for i := 1; i < len(points); i++ {
			a, b := points[i-1], points[i]
			if box.crossing(a, b) > 0 {
				bottom = min(bottom, max(box.low.Y, min(a.Y, b.Y)))
			}
		}
	}
	return max(0, bottom-box.low.Y-dotClusterMargin/2)
}

// dotWrapSwimlaneTitle keeps each authored space, including a run at a line break.
func dotWrapSwimlaneTitle(text string, width, size float64) []string {
	var lines []string
	runes := []rune(text)
	for len(runes) > 0 {
		end, word := 1, 0
		for end < len(runes) && dotTextWidth(string(runes[:end+1]), size, true) <= width {
			if runes[end] != ' ' && runes[end-1] == ' ' {
				word = end
			}
			end++
		}
		if end < len(runes) && word > 0 {
			end = word
		}
		lines = append(lines, string(runes[:end]))
		runes = runes[end:]
	}
	return lines
}
