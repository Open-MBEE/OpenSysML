package view

import (
	"strings"
	"testing"
)

func TestModernDOTBoxesHaveSquareCorners(t *testing.T) {
	r := &Rendering{Kind: KindMixed, Roots: []*Node{
		{ID: "body", Kind: "action", Name: "Operate", Children: []*Node{{ID: "leaf", Kind: "action", Name: "Run"}}},
		{ID: "owner", Kind: "action", Name: "Read", Ports: []Port{{ID: "input", Name: "in", Parameter: true, Direction: PortIn}}},
	}}
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			dot, err := r.DOTWith(Options{Style: style, Ports: PortsFull})
			if err != nil {
				t.Fatal(err)
			}
			checkDOTSyntax(t, dot)
			for _, want := range []string{`subgraph "cluster_body"`, `"leaf" [label=`, `"owner" [shape=plain`, `<td port="input" border="1" style="rounded"`} {
				if !strings.Contains(dot, want) {
					t.Errorf("DOT lacks %q:\n%s", want, dot)
				}
			}
			if strings.Count(dot, "rounded") != 1 {
				t.Errorf("only the parameter pin should be rounded:\n%s", dot)
			}
		})
	}
}

func TestModernDOTSemanticPalettes(t *testing.T) {
	r := &Rendering{Kind: KindMixed, Roots: []*Node{
		{ID: "p", Kind: "part def", Name: "System", Children: []*Node{{ID: "i", Kind: "item", Name: "payload"}}},
		{ID: "f", Kind: "interface def", Name: "Link"},
		{ID: "a", Kind: "action def", Name: "Operate"},
		{ID: "q", Kind: "requirement def", Name: "Safety"},
	}, Edges: []Edge{{From: "f", To: "a", Kind: EdgeFlow}, {From: "a", To: "q", Kind: EdgeSatisfy}}}
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		for _, tc := range []struct {
			palette Palette
			accents []string
		}{
			{PaletteOkabeIto, []string{"#0072B2", "#009E73", "#E69F00", "#CC79A7"}},
			{PaletteCarbon, []string{"#4589FF", "#009D9A", "#EE5396", "#8A3FFC"}},
			{PaletteTableau, []string{"#4E79A7", "#59A14F", "#F28E2B", "#B07AA1"}},
			{PaletteNone, nil},
		} {
			t.Run(string(style)+"/"+string(tc.palette), func(t *testing.T) {
				dot, err := r.DOTWith(Options{Style: style, Palette: tc.palette})
				if err != nil {
					t.Fatal(err)
				}
				checkDOTSyntax(t, dot)
				if !strings.Contains(dot, "labeljust=c;") || !strings.Contains(dot, "«requirement def»") {
					t.Fatalf("DOT lost the centered container or requirement keyword:\n%s", dot)
				}
				wantBands := 0
				if tc.palette != PaletteNone {
					wantBands = 5
				}
				if got := strings.Count(dot, `align="center" border="2" sides="L"`); got != wantBands {
					t.Errorf("got %d semantic title bands, want %d", got, wantBands)
				}
				for _, accent := range tc.accents {
					if !strings.Contains(dot, `color="`+accent+`" bgcolor="`) {
						t.Errorf("DOT lacks semantic title accent %s", accent)
					}
				}
			})
		}
	}
}
