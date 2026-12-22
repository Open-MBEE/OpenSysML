package view

import "fmt"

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
