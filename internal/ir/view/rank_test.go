package view

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// wantContains fails for each of wants that got lacks.
func wantContains(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%s lacks %q:\n%s", what, want, got)
		}
	}
}

// The layered platform of issue 2233: the view's Rank orders the layers by
// Tier::position, not by declaration, and numbers them from the first.
func TestRankOrdersSiblingsByTheMetadataAttribute(t *testing.T) {
	rendering := render(t, "ranked-layers.sysml", "LayeredPlatform::layers")
	platform := findNode(t, rendering.Roots, "LayeredPlatform::platform")
	want := []string{"foundation", "domain", "metamodel", "records", "reaction"}
	if got := childNames(platform); !slices.Equal(got, want) {
		t.Fatalf("layers = %v, want %v", got, want)
	}
	for i, layer := range platform.Children {
		if layer.Rank != i+1 {
			t.Errorf("%s has rank %d, want %d", layer.Name, layer.Rank, i+1)
		}
	}
	// The sides of a layer bind no position, so they keep their declaration order.
	if got := childNames(findNode(t, rendering.Roots, "domain")); !slices.Equal(got, []string{"business", "system"}) {
		t.Errorf("sides of domain = %v", got)
	}
	if len(rendering.Notices) != 0 {
		t.Errorf("notices = %v", rendering.Notices)
	}
}

// The direction the view's Arrangement states is the one every graph form is
// written in, and a direction asked for takes its place.
func TestArrangementDirectionReachesEveryGraphForm(t *testing.T) {
	rendering := render(t, "ranked-layers.sysml", "LayeredPlatform::layers")
	if rendering.Direction != DirectionTopBottom {
		t.Fatalf("direction = %q, want TB", rendering.Direction)
	}
	asked := Options{Direction: DirectionRightLeft}
	wantContains(t, "mermaid", rendering.Mermaid(), "flowchart TB\n")
	wantContains(t, "mermaid asked RL", rendering.MermaidWith(asked), "flowchart RL\n")
	dot, err := rendering.DOT()
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "dot", dot, "rankdir=TB")
	dot, err = rendering.DOTWith(asked)
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "dot asked RL", dot, "rankdir=RL")
	d2, err := rendering.D2()
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "d2", d2, "direction: down\n")
	d2, err = rendering.D2With(asked)
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "d2 asked RL", d2, "direction: left\n")
	plantuml, err := rendering.PlantUML()
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "plantuml", plantuml, "top to bottom direction\n")
	plantuml, err = rendering.PlantUMLWith(Options{Direction: DirectionLeftRight})
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "plantuml asked LR", plantuml, "left to right direction\n")
	drawio, err := rendering.Drawio()
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "drawio", drawio, "direction TB not applied; draw.io keeps the stated positions and the grid")
	if data := rendering.Data(); data.Direction != "TB" {
		t.Errorf("data direction = %q, want TB", data.Direction)
	}
}

// Each layered form keeps the ranked layers in order with links it does not
// draw, from each layer to the next.
func TestRankedSiblingsAreChainedByUnseenLinks(t *testing.T) {
	rendering := render(t, "ranked-layers.sysml", "LayeredPlatform::layers")
	platform := findNode(t, rendering.Roots, "LayeredPlatform::platform")
	id := func(i int) string { return platform.Children[i].ID }
	var links []rankLink
	for i := 0; i+1 < len(platform.Children); i++ {
		links = append(links, rankLink{From: id(i), To: id(i + 1)})
	}
	if got := rendering.rankLinkCount(); got != len(links) {
		t.Errorf("rankLinkCount = %d, want %d", got, len(links))
	}
	if got := rendering.rankLinks(); !slices.Equal(got, links) {
		t.Fatalf("rank links = %v, want %v", got, links)
	}
	if len(rendering.Edges) != 0 {
		t.Errorf("the unseen links are no edges of the rendering: %v", rendering.Edges)
	}
	mermaid := rendering.Mermaid()
	if got := strings.Count(mermaid, " ~~~ "); got != len(links) {
		t.Errorf("mermaid has %d unseen links, want %d:\n%s", got, len(links), mermaid)
	}
	// A layer drawn as a subgraph is linked at its anchor, a leaf at its node.
	wantContains(t, "mermaid", mermaid, "  "+id(0)+" ~~~ "+id(1)+"_anchor\n", "  "+id(3)+"_anchor ~~~ "+id(4)+"\n")
	dot, err := rendering.DOT()
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "dot", dot,
		`"`+id(0)+`" -> "`+id(1)+`" [style=invis, lhead="cluster_`+id(1)+`"];`,
		`"`+id(1)+`" -> "`+id(2)+`" [style=invis, ltail="cluster_`+id(1)+`", lhead="cluster_`+id(2)+`"];`,
		"compound=true")
	d2, err := rendering.D2()
	if err != nil {
		t.Fatal(err)
	}
	plantuml, err := rendering.PlantUML()
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range links {
		wantContains(t, "d2", d2, platform.ID+"."+link.From+" -> "+platform.ID+"."+link.To+": { style.opacity: 0 }\n")
		wantContains(t, "plantuml", plantuml, link.From+" -[hidden]-> "+link.To+"\n")
	}
}

// Ranked siblings come first, ties in declaration order sharing a number; a later
// Rank orders what an earlier one leaves, and the unranked follow, nested ones too.
func TestRankedSiblingsPrecedeTheUnrankedInDeclarationOrder(t *testing.T) {
	rendering := render(t, "ranked-siblings.sysml", "Ranked::ranked")
	sys := findNode(t, rendering.Roots, "Ranked::sys")
	if got, want := childNames(sys), []string{"a", "b", "c", "m", "l", "u1", "u2", "t"}; !slices.Equal(got, want) {
		t.Fatalf("siblings = %v, want %v", got, want)
	}
	ranks := make([]int, len(sys.Children))
	for i, child := range sys.Children {
		ranks[i] = child.Rank
	}
	if want := []int{1, 1, 2, 3, 4, 0, 0, 0}; !slices.Equal(ranks, want) {
		t.Errorf("ranks = %v, want %v", ranks, want)
	}
	c := findNode(t, rendering.Roots, "c")
	if got, want := childNames(c), []string{"y", "z", "x"}; !slices.Equal(got, want) {
		t.Errorf("children of c = %v, want %v", got, want)
	}
	id := func(name string) string { return findNode(t, rendering.Roots, name).ID }
	want := []rankLink{
		{id("a"), id("c")}, {id("b"), id("c")}, {id("c"), id("m")}, {id("m"), id("l")},
		{id("l"), id("u1")}, {id("l"), id("u2")}, {id("l"), id("t")},
		{id("y"), id("z")}, {id("z"), id("x")},
	}
	if got := rendering.rankLinkCount(); got != len(want) {
		t.Errorf("rankLinkCount = %d, want %d", got, len(want))
	}
	if got := rendering.rankLinks(); !slices.Equal(got, want) {
		t.Errorf("rank links = %v, want %v", got, want)
	}
	if len(rendering.Edges) != 1 {
		t.Errorf("edges = %v, want the one connection", rendering.Edges)
	}
	notice := "Rank annotation of view Ranked::ranked does not rank part Ranked::sys::t: label is not a constant number"
	if !slices.Equal(rendering.Notices, []string{notice}) {
		t.Errorf("notices = %v, want %q", rendering.Notices, notice)
	}
	if rendering.Direction != DirectionBottomTop {
		t.Errorf("direction = %q, want BT", rendering.Direction)
	}
}

// A rendering that is not an interconnection orders nothing by a Rank and
// says so; it is still drawn in the direction the view states.
func TestRankIsReportedWhereNothingIsRanked(t *testing.T) {
	rendering := render(t, "ranked-siblings.sysml", "Ranked::tree")
	notice := "Rank annotation of view Ranked::tree is not applied: a tree rendering ranks no elements"
	if !slices.Contains(rendering.Notices, notice) {
		t.Errorf("notices = %v, want %q", rendering.Notices, notice)
	}
	if links := rendering.rankLinks(); len(links) != 0 {
		t.Errorf("rank links = %v", links)
	}
	wantContains(t, "mermaid", rendering.Mermaid(), "flowchart RL\n")
}

// An Arrangement stating no direction leaves the view its default one, and a
// view with no Rank draws its siblings as declared with no unseen link.
func TestArrangementWithoutDirectionKeepsTheDefault(t *testing.T) {
	rendering := render(t, "ranked-siblings.sysml", "Ranked::unarranged")
	if rendering.Direction != "" {
		t.Errorf("direction = %q, want none", rendering.Direction)
	}
	mermaid := rendering.Mermaid()
	wantContains(t, "mermaid", mermaid, "flowchart LR\n")
	if strings.Contains(mermaid, "~~~") {
		t.Errorf("unranked view has unseen links:\n%s", mermaid)
	}
	if got, want := childNames(findNode(t, rendering.Roots, "Ranked::sys")), []string{"u1", "c", "u2", "a", "b", "l", "m", "t"}; !slices.Equal(got, want) {
		t.Errorf("siblings = %v, want %v", got, want)
	}
	if len(rendering.Notices) != 0 {
		t.Errorf("notices = %v", rendering.Notices)
	}
}

// A Rank stated by a view nested in another ranks the nested view's elements only.
func TestRankOfANestedViewLeavesTheOuterViewUnranked(t *testing.T) {
	rendering := render(t, "ranked-siblings.sysml", "Ranked::outer")
	sys := findNode(t, rendering.Roots, "Ranked::sys")
	for _, child := range sys.Children {
		if child.Rank != 0 {
			t.Errorf("%s is ranked %d by a view that states no Rank", child.Name, child.Rank)
		}
	}
	if links := rendering.rankLinks(); len(links) != 0 {
		t.Errorf("rank links = %v, want none", links)
	}
}

const rankedMixedModel = `package RankedMixed {
	use case operate;
	view mixed {
		expose Ranked::sys::**;
		expose operate;
		render OpenSysMLRenderings::asMixedDiagram;
		@DiagramLayout::Rank about Ranked::Tier::position;
	}
}`

// A mixed rendering regroups its structures after they are ranked; the order
// and the links follow the ranks all the same.
func TestMixedRenderingKeepsRankOrder(t *testing.T) {
	ranked, err := os.ReadFile(filepath.Join("testdata", "ranked-siblings.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	r, idx := loadSources(t, []string{"ranked-siblings.sysml", "mixed.sysml"}, [][]byte{ranked, []byte(rankedMixedModel)})
	rendering, err := r.Render(lookup(t, idx, "RankedMixed::mixed"))
	if err != nil {
		t.Fatal(err)
	}
	if rendering.Kind != KindMixed {
		t.Fatalf("kind = %s, want mixed", rendering.Kind)
	}
	sys := findNode(t, rendering.Roots, "Ranked::sys")
	var names []string
	for _, child := range sys.Children {
		if child.Rank != 0 {
			names = append(names, child.Name)
		}
	}
	if want := []string{"a", "b", "c"}; !slices.Equal(names, want) {
		t.Fatalf("ranked siblings = %v, want %v", names, want)
	}
	for i, child := range sys.Children[:len(names)] {
		if child.Name != names[i] {
			t.Fatalf("siblings start %v, want the ranked %v first", childNames(sys)[:len(names)], names)
		}
	}
	id := func(name string) string { return findNode(t, rendering.Roots, name).ID }
	links := rendering.rankLinks()
	for _, want := range []rankLink{{id("a"), id("c")}, {id("b"), id("c")}} {
		if !slices.Contains(links, want) {
			t.Errorf("rank links = %v, want %v among them", links, want)
		}
	}
}

// The layered layout an orthogonal DOT drawing pins its nodes from takes the rank links.
func TestOrthogonalDOTLaysRankedSiblingsOutInOrder(t *testing.T) {
	installedDot(t)
	rendering := render(t, "ranked-siblings.sysml", "Ranked::ranked")
	dot, err := rendering.DOTWith(Options{Lines: LinesOrtho})
	if err != nil {
		t.Fatal(err)
	}
	// The view is arranged bottom to top, so each rank is pinned above the one before.
	last := math.Inf(-1)
	for _, name := range []string{"a", "c", "m", "l", "u1"} {
		y := pinnedY(t, dot, findNode(t, rendering.Roots, name).ID)
		if y <= last {
			t.Errorf("%s is pinned at y %v, not past the rank before it (%v)", name, y, last)
		}
		last = y
	}
}

// pinnedY is the y a DOT drawing pins the node id at.
func pinnedY(t *testing.T, dot, id string) float64 {
	t.Helper()
	match := regexp.MustCompile(`(?m)^\s*"` + regexp.QuoteMeta(id) + `" \[.*pos="[^,"]+,([^!"]+)!"`).FindStringSubmatch(dot)
	if match == nil {
		t.Fatalf("node %s is not pinned in:\n%s", id, dot)
	}
	y, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		t.Fatal(err)
	}
	return y
}

// An edge from a later rank to an earlier one ranks nothing in the forms a layered
// layout would follow it in, and is still drawn from its own source to its target.
func TestEdgeAgainstTheRanksLeavesTheRankOrder(t *testing.T) {
	rendering := render(t, "ranked-against.sysml", "Against::v")
	id := func(name string) string { return findNode(t, rendering.Roots, name).ID }
	a, c := id("a"), id("c")
	if edge := rendering.Edges[0]; edge.Kind != EdgeConnection || edge.From != c || edge.To != a {
		t.Fatalf("edge = %+v, want the connection from c to a", edge)
	}
	flow := rendering.Edges[1]
	dot, err := rendering.DOTWith(Options{Style: StylePilot})
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "DOT", dot,
		fmt.Sprintf(`"%s" -> "%s" [arrowhead=none, penwidth=3, constraint=false`, c, a),
		fmt.Sprintf(`"%s" -> "%s" [constraint=false]`, flow.From, flow.To))
	plantuml, err := rendering.PlantUML()
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "PlantUML", plantuml,
		fmt.Sprintf("%s -[thickness=3,norank]- %s\n", c, a),
		fmt.Sprintf("%s -[norank]-> %s\n", flow.From, flow.To))
	// A flowchart has no unranked link: the headless line is written with the
	// ranks, and the arrow, which it cannot turn, is reported.
	wantContains(t, "Mermaid", rendering.Mermaid(),
		fmt.Sprintf("  %s_anchor === %s\n", a, c),
		fmt.Sprintf("  %s --> %s\n", flow.From, flow.To),
		"%% not represented: the rank order of the ends of 1 arrow(s) pointing from a later rank to an earlier one")
	// D2 keeps the ranks as the edges are; it is written as before.
	d2, err := rendering.D2()
	if err != nil {
		t.Fatal(err)
	}
	wantContains(t, "D2", d2, "n0."+c+" -- n0."+a+": { class: connection }")
}

// Graphviz lays the ranks out in order under an edge against them, routed either way.
func TestDOTKeepsRankOrderUnderAnEdgeAgainstIt(t *testing.T) {
	path := installedDot(t)
	rendering := render(t, "ranked-against.sysml", "Against::v")
	for _, lines := range []Lines{"", LinesOrtho} {
		dot, err := rendering.DOTWith(Options{Lines: lines})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(path, "-Tplain")
		cmd.Stdin = strings.NewReader(dot)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("lines %q: %v", lines, err)
		}
		flow := rendering.Edges[1]
		last := math.Inf(1)
		for _, id := range []string{flow.To, findNode(t, rendering.Roots, "b1").ID, findNode(t, rendering.Roots, "c").ID, flow.From} {
			y := plainY(t, string(out), id)
			if y >= last {
				t.Errorf("lines %q: %s is laid out at y %v, not below the rank before it (%v)", lines, id, y, last)
			}
			last = y
		}
	}
}

// plainY is the y of the node id in Graphviz's plain output, which grows upwards.
func plainY(t *testing.T, plain, id string) float64 {
	t.Helper()
	for _, line := range strings.Split(plain, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 3 && fields[0] == "node" && strings.Trim(fields[1], `"`) == id {
			y, err := strconv.ParseFloat(fields[3], 64)
			if err != nil {
				t.Fatal(err)
			}
			return y
		}
	}
	t.Fatalf("node %s is not in:\n%s", id, plain)
	return 0
}

// What a view definition states with Arrangement and Rank holds for a view
// typed by it, and what the view states itself takes its place.
func TestArrangementAndRankOfADefinitionReachItsUsages(t *testing.T) {
	byTier, byStage := []string{"c", "b", "a"}, []string{"a", "c", "b"}
	for _, tc := range []struct {
		view      string
		direction Direction
		order     []string
	}{
		{"fromDefinition", DirectionTopBottom, byTier},
		{"fromInherited", DirectionTopBottom, byTier},
		{"own", DirectionRightLeft, byStage},
		{"both", DirectionRightLeft, byStage},
		{"directionOnly", DirectionBottomTop, byTier},
	} {
		t.Run(tc.view, func(t *testing.T) {
			rendering := render(t, "ranked-definition.sysml", "Typed::"+tc.view)
			if rendering.Direction != tc.direction {
				t.Errorf("direction = %q, want %q", rendering.Direction, tc.direction)
			}
			sys := findNode(t, rendering.Roots, "Typed::sys")
			if got := childNames(sys); !slices.Equal(got, tc.order) {
				t.Errorf("siblings = %v, want %v", got, tc.order)
			}
			for i, child := range sys.Children {
				if child.Rank != i+1 {
					t.Errorf("%s has rank %d, want %d", child.Name, child.Rank, i+1)
				}
			}
			wantContains(t, "mermaid", rendering.Mermaid(), "flowchart "+string(tc.direction)+"\n", "~~~")
			if len(rendering.Notices) != 0 {
				t.Errorf("notices = %v", rendering.Notices)
			}
		})
	}
}

// Mermaid counts an unseen rank link against maxEdges, so the edge limit a
// chart is configured with holds every link the chart writes.
func TestMermaidLimitsHoldRankLinks(t *testing.T) {
	const head = `package Flat {
	private import ScalarValues::*;
	metadata def Tier { attribute position : Integer; }
`
	const tail = `
	view ranked {
		%s
		render Views::asInterconnectionDiagram;
		@DiagramLayout::Rank about Tier::position;
	}
}`
	for _, tc := range []struct {
		name, parts, exposes string
		links                int
	}{
		{"no rank", `part a; part b; part u;`, `expose a; expose b; expose u;`, 0},
		{"one ranked node", `part a { @Tier { position = 1; } } part u;`, `expose a; expose u;`, 1},
		{"two equally ranked nodes and one unranked", `part a { @Tier { position = 1; } } part b { @Tier { position = 1; } } part u;`, `expose a; expose b; expose u;`, 2},
		{"three ranks and two unranked", `part a { @Tier { position = 1; } } part b { @Tier { position = 2; } } part c { @Tier { position = 3; } } part u; part v;`, `expose a; expose b; expose c; expose u; expose v;`, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rendering := renderSource(t, "Flat::ranked", head+tc.parts+fmt.Sprintf(tail, tc.exposes))
			if got := len(rendering.rankLinks()); got != tc.links {
				t.Fatalf("rank links = %d, want %d", got, tc.links)
			}
			source := rendering.Mermaid()
			written := len(rendering.Edges) + strings.Count(source, " ~~~ ")
			_, limit := MermaidLimits(source)
			t.Logf("edges written = %d, limit = %d", written, limit)
			if written != len(rendering.Edges)+tc.links {
				t.Errorf("edges written = %d, want %d", written, len(rendering.Edges)+tc.links)
			}
			if written > limit {
				t.Errorf("chart writes %d edges over its limit of %d", written, limit)
			}
		})
	}
}
