package view

import (
	"slices"
	"testing"
)

// A view's filter reads the metadata an element owns (SysML v2 8.3.26.11 includeAsExposed):
// one stated `about` it is not rendered, a prefixed one is.
func TestRenderFilterRefusesAboutMetadata(t *testing.T) {
	r, idx := loadSources(t, []string{"about.sysml"}, [][]byte{[]byte(`package F {
	metadata def Safety;
	package Model {
		part def A { @Safety; }
		part def D;
		part def E;
		#Safety part def C;
	}
	metadata Safety about Model::D;
	view v { expose Model::*; filter @Safety; render Views::asElementTable; }
}`)})
	rendering, err := r.Render(lookup(t, idx, "F::v"))
	if err != nil {
		t.Fatal(err)
	}
	var elements []string
	for _, row := range rendering.Rows {
		if len(row) != 0 && row[0] != "" {
			elements = append(elements, row[0])
		}
	}
	if want := []string{"F::Model::A", "F::Model::C"}; !slices.Equal(elements, want) {
		t.Errorf("rendered elements = %v, want %v", elements, want)
	}
}

// A metadata usage an element owns is its metadata also when it names the element with
// `about` (KerML 8.3.4.8.15 ownedElement); the other element it names does not own it.
func TestRenderFilterKeepsOwnedAboutMetadata(t *testing.T) {
	r, idx := loadSources(t, []string{"owned.sysml"}, [][]byte{[]byte(`package G {
	metadata def Safety;
	package Model {
		part selfAbout { @Safety about selfAbout; }
		part other;
		part both { @Safety about both, other; }
		#Safety part pre;
	}
	view v { expose Model::*; filter @Safety; render Views::asElementTable; }
}`)})
	rendering, err := r.Render(lookup(t, idx, "G::v"))
	if err != nil {
		t.Fatal(err)
	}
	var elements []string
	for _, row := range rendering.Rows {
		if len(row) != 0 && row[0] != "" {
			elements = append(elements, row[0])
		}
	}
	if want := []string{"G::Model::selfAbout", "G::Model::both", "G::Model::pre"}; !slices.Equal(elements, want) {
		t.Errorf("rendered elements = %v, want %v", elements, want)
	}
}
