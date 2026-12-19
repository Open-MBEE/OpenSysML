package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// A standalone `featuring` a frozen document declares reaches every model over that index,
// one over the frozen index itself and those over overlays of it alike.
func TestStandaloneFeaturingOfAFrozenDocument(t *testing.T) {
	const doc = "package F { class A; class B; feature f featured by A; featuring f by B; }"
	base := symbols.NewIndex()
	addTestDoc(t, base, "frozen.kerml", doc)
	base.MarkLibrary("frozen.kerml")
	base.Freeze()
	for i, idx := range []*symbols.Index{base, symbols.NewOverlay(base), symbols.NewOverlay(base)} {
		model := NewModel(resolve.New(idx))
		f := featuringSymbol(t, idx.DocumentRoot("frozen.kerml"), "f")
		if got := featuringNames(model.DerivedFeaturingTypes(f)); got != "A,B" {
			t.Errorf("index %d: featuringType of f = {%s}, want {A,B}", i, got)
		}
	}
}
