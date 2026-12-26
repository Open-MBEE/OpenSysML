package view_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

var (
	obstacleDot        = os.Getenv(layout.EnvVar)
	obstacleNode       = regexp.MustCompile(`^\s*"(n\d+(?:\.\d+)?)" \[.*?\bpos="([-0-9.]+),([-0-9.]+)!".*\];$`)
	obstacleDimensions = regexp.MustCompile(`\b(width|height)=([0-9.]+)`)
	obstacleRoute      = regexp.MustCompile(`^\s*"([^"]+)" -> "([^"]+)" \[.*?\bpos="([^"]+)".*\];$`)
	orthoAnchorNode    = regexp.MustCompile(`(?m)^\s*"([^"]+)" \[shape=point, style=invis, width=0, height=0, label="".*\];$`)
	orthoAnchorPos     = regexp.MustCompile(`\bpos="([^"]+)!"`)
	orthoEdge          = regexp.MustCompile(`(?m)^\s*"([^"]+)" -> "([^"]+)"(?: \[.*\])?;$`)
)

type orthoPoint struct{ x, y float64 }
type orthoObstacle struct{ lo, hi orthoPoint }

func orthoCoordinate(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
func (b orthoObstacle) crosses(a, c orthoPoint) bool {
	const epsilon = 0.01
	if a.y == c.y && a.x != c.x {
		return a.y > b.lo.y+epsilon && a.y < b.hi.y-epsilon && math.Max(math.Min(a.x, c.x), b.lo.x)+epsilon < math.Min(math.Max(a.x, c.x), b.hi.x)
	}
	if a.x == c.x && a.y != c.y {
		return a.x > b.lo.x+epsilon && a.x < b.hi.x-epsilon && math.Max(math.Min(a.y, c.y), b.lo.y)+epsilon < math.Min(math.Max(a.y, c.y), b.hi.y)
	}
	return false
}

func orthoObstacleCrossings(dot string) []string {
	boxes := map[string]orthoObstacle{}
	var edges [][]string
	for _, line := range strings.Split(dot, "\n") {
		if m := obstacleRoute.FindStringSubmatch(line); m != nil {
			edges = append(edges, m)
			continue
		}
		if m := obstacleNode.FindStringSubmatch(line); m != nil {
			var w, h float64
			for _, size := range obstacleDimensions.FindAllStringSubmatch(line, -1) {
				if size[1] == "width" {
					w = orthoCoordinate(size[2]) * 36
				} else {
					h = orthoCoordinate(size[2]) * 36
				}
			}
			if w == 0 || h == 0 {
				continue
			}
			x, y := orthoCoordinate(m[2]), orthoCoordinate(m[3])
			boxes[m[1]] = orthoObstacle{orthoPoint{x - w, y - h}, orthoPoint{x + w, y + h}}
		}
	}
	var collisions []string
	ordinals := map[[2]string]int{}
	for _, m := range edges {
		endPair := [2]string{m[1], m[2]}
		ordinals[endPair]++
		var points []orthoPoint
		var start, end *orthoPoint
		for _, xy := range strings.Fields(m[3]) {
			parts := strings.Split(xy, ",")
			if len(parts) == 2 {
				points = append(points, orthoPoint{orthoCoordinate(parts[0]), orthoCoordinate(parts[1])})
				continue
			}
			if len(parts) != 3 {
				continue
			}
			p := orthoPoint{orthoCoordinate(parts[1]), orthoCoordinate(parts[2])}
			if parts[0] == "s" {
				start = &p
			} else if parts[0] == "e" {
				end = &p
			}
		}
		if start != nil {
			points = append([]orthoPoint{*start}, points...)
		}
		if end != nil {
			points = append(points, *end)
		}
		for id, box := range boxes {
			if id == m[1] || id == m[2] {
				continue
			}
			for i := 1; i < len(points); i++ {
				if box.crosses(points[i-1], points[i]) {
					collisions = append(collisions, fmt.Sprintf("%s -> %s #%d crosses %s", m[1], m[2], ordinals[endPair], id))
					break
				}
			}
		}
	}
	slices.Sort(collisions)
	return collisions
}

func requireObstacleDot(t *testing.T) {
	t.Helper()
	t.Setenv(layout.EnvVar, obstacleDot)
	required := testgate.Required("OPENSYSML_REQUIRE_PDF_TOOLCHAIN")
	path, err := layout.Locate()
	if err != nil {
		if required {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	version, err := layout.Version(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if version != "16.1.0" {
		if required {
			t.Fatalf("Graphviz %s, want 16.1.0", version)
		}
		t.Skipf("Graphviz %s, want 16.1.0", version)
	}
}

func orthoExactCoincidences(dot string) int {
	type lane struct {
		at       float64
		vertical bool
	}
	type run struct {
		low, high float64
		edge      int
	}
	lanes := map[lane][]run{}
	pairs, edge := 0, 0
	for _, line := range strings.Split(dot, "\n") {
		m := obstacleRoute.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		edge++
		var points []orthoPoint
		for _, xy := range strings.Fields(m[3]) {
			parts := strings.Split(xy, ",")
			if len(parts) == 2 {
				points = append(points, orthoPoint{orthoCoordinate(parts[0]), orthoCoordinate(parts[1])})
			}
		}
		for i := 1; i < len(points); i++ {
			a, b := points[i-1], points[i]
			key := lane{at: a.y}
			low, high := min(a.x, b.x), max(a.x, b.x)
			if a.x == b.x {
				key = lane{at: a.x, vertical: true}
				low, high = min(a.y, b.y), max(a.y, b.y)
			} else if a.y != b.y {
				continue
			}
			if high-low <= 2 {
				continue
			}
			for _, prior := range lanes[key] {
				if prior.edge != edge && min(high, prior.high)-max(low, prior.low) > 2 {
					pairs++
				}
			}
			lanes[key] = append(lanes[key], run{low, high, edge})
		}
	}
	return pairs
}

func TestDOTOrthoAddsNoObstacleCrossings(t *testing.T) {
	requireObstacleDot(t)
	paths, err := filepath.Glob("testdata/*.sysml")
	if err != nil {
		t.Fatal(err)
	}
	exists := map[string]bool{}
	for _, p := range paths {
		exists[filepath.Base(p)] = true
	}
	// The develop baseline records Pilot geometry, independent of the default style.
	baseline, err := os.ReadFile("testdata/ortho-develop-crossings.golden")
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, s := range strings.Split(string(baseline), "\n") {
		known[s] = true
	}
	collisions, coincidences := 0, 0
	views, renders := 0, 0
	for _, files := range fixtureSets(t, paths, exists) {
		renderer, idx := fixtureRenderer(t, files)
		for _, file := range files {
			for _, symbol := range fixtureViews(idx.DocumentRoot(file)) {
				r, err := renderer.Render(symbol)
				if err != nil {
					continue
				}
				views++
				for _, dir := range []view.Direction{view.DirectionTopBottom, view.DirectionLeftRight, view.DirectionBottomTop, view.DirectionRightLeft} {
					dot, err := r.DOTWith(view.Options{Style: view.StylePilot, Lines: view.LinesOrtho, Direction: dir})
					if err != nil {
						continue
					}
					renders++
					coincidences += orthoExactCoincidences(dot)
					for _, s := range orthoObstacleCrossings(dot) {
						key := fmt.Sprintf("%s / %s / %s: %s", file, r.View, dir, s)
						collisions++
						if !known[key] {
							t.Error(key)
						}
					}
				}
			}
		}
	}
	if views == 0 || renders == 0 {
		t.Fatal("no fixture views rendered")
	}
	t.Logf("views: %d, renders: %d, crossings: %d", views, renders, collisions)
	const developExactCoincidences = 132
	t.Logf("exact-coincident pairs: %d (develop 21fe65b8: %d)", coincidences, developExactCoincidences)
	if coincidences > developExactCoincidences {
		t.Errorf("%d exact-coincident pairs, want at most %d", coincidences, developExactCoincidences)
	}
}

func TestDOTAutomaticEdgesReachContainerAnchors(t *testing.T) {
	requireObstacleDot(t)
	paths, err := filepath.Glob("testdata/*.sysml")
	if err != nil {
		t.Fatal(err)
	}
	exists := map[string]bool{}
	for _, p := range paths {
		exists[filepath.Base(p)] = true
	}
	count := 0
	for _, files := range fixtureSets(t, paths, exists) {
		renderer, idx := fixtureRenderer(t, files)
		for _, file := range files {
			for _, symbol := range fixtureViews(idx.DocumentRoot(file)) {
				r, err := renderer.Render(symbol)
				if err != nil {
					continue
				}
				for i := range r.Edges {
					r.Edges[i].Route = nil
				}
				for _, dir := range []view.Direction{view.DirectionTopBottom, view.DirectionLeftRight, view.DirectionBottomTop, view.DirectionRightLeft} {
					for _, style := range view.DrawingStyles() {
						for _, lines := range append([]view.Lines{""}, view.LinesChoices()...) {
							dot, err := r.DOTWith(view.Options{Direction: dir, Style: style, Lines: lines})
							if err != nil {
								continue
							}
							checked, detached := dotContainerRoutes(dot)
							count += checked
							for _, edge := range detached {
								t.Errorf("%s / %s / %s / %s / %s: route misses the declared container anchor: %s", file, r.View, dir, style, lines, edge)
							}
						}
					}
				}
			}
		}
	}
	if count == 0 {
		t.Fatal("no container anchor edges checked")
	}
	t.Logf("checked %d automatic edges to container anchors", count)
}

func dotContainerRoutes(dot string) (int, []string) {
	anchors := map[string]string{}
	for _, node := range orthoAnchorNode.FindAllStringSubmatch(dot, -1) {
		id := node[1]
		header, hasHeader := strings.CutPrefix(id, "header-pin:")
		owner, _, isHeaderPin := strings.Cut(header, ":")
		if strings.Contains(dot, `subgraph "cluster_`+id+`"`) ||
			hasHeader && isHeaderPin && strings.Contains(dot, `subgraph "cluster_`+owner+`"`) {
			if pos := orthoAnchorPos.FindStringSubmatch(node[0]); pos != nil {
				anchors[id] = pos[1]
			} else {
				anchors[id] = ""
			}
		}
	}
	count := 0
	var detached []string
	for _, edge := range orthoEdge.FindAllStringSubmatch(dot, -1) {
		from, hasFrom := anchors[edge[1]]
		to, hasTo := anchors[edge[2]]
		if !hasFrom && !hasTo {
			continue
		}
		count++
		route := obstacleRoute.FindStringSubmatch(strings.TrimSpace(edge[0]))
		if route == nil {
			continue
		}
		points := strings.Fields(route[3])
		start, end := dotRouteEnds(points)
		if hasFrom && start != from || hasTo && end != to {
			detached = append(detached, strings.TrimSpace(edge[0]))
		}
	}
	return count, detached
}

func dotRouteEnds(points []string) (start, end string) {
	for _, point := range points {
		if p, ok := strings.CutPrefix(point, "s,"); ok {
			start = p
		} else if p, ok := strings.CutPrefix(point, "e,"); ok {
			end = p
		} else {
			break
		}
		points = points[1:]
	}
	if len(points) > 0 {
		if start == "" {
			start = points[0]
		}
		if end == "" {
			end = points[len(points)-1]
		}
	}
	return start, end
}
