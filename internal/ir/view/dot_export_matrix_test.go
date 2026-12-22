package view

import (
	"errors"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

func TestDOTFixtureExportMatrix(t *testing.T) {
	t.Setenv("OPENSYSML_DOT", installedDot(t))
	files, err := filepath.Glob("testdata/*.sysml")
	if err != nil {
		t.Fatal(err)
	}
	if raceBuild || testing.Short() {
		files = []string{"testdata/state.sysml", "testdata/general.sysml", "testdata/route-collisions.sysml"}
	}
	views, exports := 0, 0
	for _, path := range files {
		file := filepath.Base(path)
		renderer, idx := loadFixture(t, file)
		for _, sym := range symbols.CollectSymbols(idx.DocumentRoot(file)) {
			if sym.Kind != symbols.SymbolViewUsage {
				continue
			}
			r, err := renderer.Render(sym)
			var unsupported *UnsupportedKindError
			if errors.As(err, &unsupported) {
				continue
			}
			if err != nil {
				t.Errorf("%s: render %s: %v", file, sym.Name, err)
				continue
			}
			if !r.supportsForm(FormDot) {
				continue
			}
			views++
			for _, direction := range Directions() {
				for _, lines := range LinesChoices() {
					for _, style := range DrawingStyles() {
						for _, variant := range []Options{
							{}, {Ports: PortsFull}, {Show: AllShown()}, {Ports: PortsFull, Show: AllShown()},
							{Ports: PortsFull, Unplaced: UnplacedStrip},
						} {
							options := variant
							options.Direction, options.Lines, options.Style = direction, lines, style
							dot, err := r.DOTWith(options)
							exports++
							if err != nil || dot == "" {
								t.Errorf("%s: %s (%s/%s/%s, ports=%s, unplaced=%s, show-all=%t): empty=%t, err=%v",
									file, r.View, direction, lines, style, options.Ports, options.Unplaced, options.Show != nil, dot == "", err)
							} else if lines == LinesOrtho {
								checkDOTMatrixFrameLabels(t, dot, r.View, options)
							}
						}
					}
				}
			}
		}
	}
	if views == 0 {
		t.Fatal("no DOT views found")
	}
	t.Logf("%d DOT exports across %d views and %d styles", exports, views, len(DrawingStyles()))
}

var matrixFrame = regexp.MustCompile(`(?m)^  subgraph "cluster_frame" \{\n(?:    [^\n]+\n)*?    bb="([-0-9.]+(?:,[-0-9.]+){3})";`)
var matrixFont = regexp.MustCompile(`(?:\[|, )fontsize=([0-9.]+)`)
var matrixExternal = matrixAttribute("xlabel")
var matrixLabelAttributes = [][2]*regexp.Regexp{
	{matrixAttribute("label"), matrixAttribute("lp")},
	{matrixAttribute("taillabel"), matrixAttribute("tail_lp")},
	{matrixAttribute("headlabel"), matrixAttribute("head_lp")},
}

func matrixAttribute(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?:\[|, )` + name + `=("(?:[^"\\]|\\.)*")`)
}

func checkDOTMatrixFrameLabels(t *testing.T, dot, view string, options Options) {
	t.Helper()
	match := matrixFrame.FindStringSubmatch(dot)
	if match == nil {
		return
	}
	frame := graphvizBox(t, strings.Split(match[1], ","))
	for line := range strings.SplitSeq(dot, "\n") {
		if !strings.Contains(line, " -> ") || !strings.Contains(line, " pos=") {
			continue
		}
		if matrixExternal.MatchString(line) {
			t.Errorf("%s (%s/%s): routed edge has an unpositioned label: %s", view, options.Direction, options.Style, line)
		}
		pts := skinOf(options.Style).edgePts
		if font := matrixFont.FindStringSubmatch(line); font != nil {
			pts, _ = strconv.ParseFloat(font[1], 64)
		}
		for _, pair := range matrixLabelAttributes {
			text, position := pair[0].FindStringSubmatch(line), pair[1].FindStringSubmatch(line)
			if text == nil {
				continue
			}
			if position == nil {
				if text[1] == `"+"` && strings.Contains(line, dotClass(dotOwnedMembershipClass)) {
					continue
				}
				t.Errorf("%s (%s/%s): routed label %s is not positioned", view, options.Direction, options.Style, text[1])
				continue
			}
			label, err := strconv.Unquote(text[1])
			if err != nil {
				t.Fatal(err)
			}
			xy := coords(t, strings.Trim(position[1], `"`))
			var width float64
			lines := strings.Split(label, "\n")
			for _, row := range lines {
				width = math.Max(width, dotTextWidth(row, pts, false))
			}
			box := labelBox(Point{X: xy[0], Y: xy[1]}, width, float64(len(lines))*dotLineHeight(pts))
			if !frame.encloses(box) {
				t.Errorf("%s (%s/%s): label %q at %v escapes diagram frame %v", view, options.Direction, options.Style, label, box, frame)
			}
		}
	}
}
