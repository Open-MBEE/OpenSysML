package view

import (
	"fmt"
	"math"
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

// pilotSwimlaneDetails asks the legacy heading fitter which authored lanes show details.
func (w *dotWriter) pilotSwimlaneDetails(r *Rendering, options Options, direction Direction, arranged bool) map[string]bool {
	details := map[string]bool{}
	for id, node := range r.nodeTree().nodes {
		if node.Kind == swimlaneKind && node.Geometry.placed() && node.Geometry.HasSize {
			details[id] = false
		}
	}
	if len(details) == 0 || !r.Shown.Has(ElementCompartments) {
		return details
	}
	options.Style, options.Palette = StylePilot, PaletteNone
	pilot := r
	if arranged {
		a, _ := r.orthoLayout(options, direction)
		pilot = a.positionedRendering(r, r.Edges)
	}
	legacy := newDOTWriter(pilot, options, arranged)
	for id := range details {
		node := legacy.nodes.nodes[id]
		height, _ := legacy.headroom(node)
		parts := legacy.labels.fitUnaccentedLabel(node, node.Geometry.Width, max(height, dotLineHeight(dotFitFloor)))
		details[id] = len(parts.details) > 0
	}
	return details
}

// dotSwimlaneLabel fits the label without changing the authored lane's box.
func (l labeller) dotSwimlaneLabel(node *Node, width, height float64, detail bool) string {
	width -= dotCompartmentPadding
	base := l.sizeOf(node)
	var parts labelParts
	var head []string
	var size, room float64
	ruled := detail
	for size = max(base, dotFitFloor); size >= dotFitFloor; size = max(dotFitFloor, size-1) {
		parts = labelParts{}
		room = height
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
		head = nil
		for _, line := range l.headLines(node) {
			head = append(head, dotWrapSwimlaneTitle(line, width, size)...)
		}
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
	for i, line := range head {
		if dotTextWidth(line, size, true) > width {
			line = dotEllipsize(line, width, size, true)
		}
		trimmed := strings.Trim(line, " ")
		leading := len(line) - len(strings.TrimLeft(line, " "))
		head[i] = strings.Repeat("&#160;", leading) + dotEscape(trimmed) +
			strings.Repeat("&#160;", len(line)-leading-len(trimmed))
	}
	parts.head = l.sized(0, size, "<b>"+strings.Join(head, "<br/>")+"</b>")
	if !ruled && len(parts.details) > 0 {
		title := parts.head
		if parts.keyword != "" {
			title = parts.keyword + "<br/>" + title
		}
		return dotLabelAttribute("<" + strings.Join(append([]string{title}, parts.details...), "<br/>") + ">")
	}
	return dotLabelAttribute(l.assemble(parts))
}

func (w *dotWriter) swimlaneHeadroom(node *Node) float64 {
	box := w.boxes[node.ID]
	bottom := box.high.Y
	for id, inner := range w.boxes {
		if id != node.ID && inner.stated && !inner.encloses(box) && inner.low.Y >= box.low.Y &&
			inner.low.X < box.high.X && inner.high.X > box.low.X {
			bottom = min(bottom, inner.low.Y)
		}
	}
	return bottom - box.low.Y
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
