package view

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

func TestDOTFixtureExportMatrix(t *testing.T) {
	t.Setenv("OPENSYSML_DOT", installedDot(t))
	files, err := filepath.Glob("testdata/*.sysml")
	if err != nil {
		t.Fatal(err)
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
