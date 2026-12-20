package semantics

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// layoutModel resolves src against the standard library, where DiagramLayout
// is declared, and returns the model and the root of package P.
func layoutModel(t *testing.T, src string) (*Model, *symbols.Scope) {
	t.Helper()
	m, root := stdlibModelWithDoc(t, "layout.sysml", "package P {\n"+src+"\n}\n")
	return m, sym(t, root, "P").Scope
}

func TestLayoutOfPrefersTheViewBodyOverTheInlineAnnotation(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part def Engine;
		part engine : Engine { @Layout { x = 10; y = 20; width = 100; height = 50; } }
		view a { expose engine; metadata Layout about engine { x = 300; y = 40; collapsed = true; } }
		view b { expose engine; }
	`)
	engine := sym(t, p, "engine")

	site, ok := m.LayoutOf(sym(t, p, "a"), engine)
	if !ok || site.Layout == nil {
		t.Fatalf("LayoutOf(a, engine) = %+v, %v", site, ok)
	}
	if site.Layout.X != 300 || site.Layout.Y != 40 || site.Layout.HasSize || !site.Layout.Collapsed || !site.About {
		t.Fatalf("view-local layout = %+v", site.Layout)
	}

	site, ok = m.LayoutOf(sym(t, p, "b"), engine)
	if !ok || site.Layout == nil || site.About {
		t.Fatalf("LayoutOf(b, engine) = %+v, %v", site, ok)
	}
	if site.Layout.X != 10 || site.Layout.Y != 20 || !site.Layout.HasSize || site.Layout.Width != 100 || site.Layout.Height != 50 {
		t.Fatalf("inline layout = %+v", site.Layout)
	}

	site, ok = m.LayoutOf(nil, engine)
	if !ok || site.Layout == nil || site.Layout.X != 10 {
		t.Fatalf("LayoutOf(nil, engine) = %+v, %v", site, ok)
	}
}

func TestLayoutOfPlacesAnElementInOneViewOnly(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view a { expose engine; metadata Layout about engine { x = 1; y = 2; } }
		view b { expose engine; }
	`)
	engine := sym(t, p, "engine")
	if site, ok := m.LayoutOf(sym(t, p, "a"), engine); !ok || site.Layout == nil || site.Layout.X != 1 {
		t.Fatalf("LayoutOf(a, engine) = %+v, %v", site, ok)
	}
	if site, ok := m.LayoutOf(sym(t, p, "b"), engine); ok {
		t.Fatalf("LayoutOf(b, engine) = %+v, want none", site)
	}
	if site, ok := m.LayoutOf(nil, engine); ok {
		t.Fatalf("LayoutOf(nil, engine) = %+v, want none", site)
	}
}

func TestLayoutOfReadsAnAboutAnnotationNestedInTheViewBody(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view a { expose engine; package Positions { metadata Layout about engine { x = 5; y = 6; } } }
	`)
	site, ok := m.LayoutOf(sym(t, p, "a"), sym(t, p, "engine"))
	if !ok || site.Layout == nil || site.Layout.X != 5 || site.Layout.Y != 6 {
		t.Fatalf("LayoutOf(a, engine) = %+v, %v", site, ok)
	}
}

func TestLayoutOfFirstViewLocalAnnotationWins(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view a {
			expose engine;
			metadata Layout about engine { x = 1; y = 1; }
			metadata Layout about engine { x = 2; y = 2; }
		}
	`)
	site, ok := m.LayoutOf(sym(t, p, "a"), sym(t, p, "engine"))
	if !ok || site.Layout == nil || site.Layout.X != 1 {
		t.Fatalf("LayoutOf(a, engine) = %+v, %v", site, ok)
	}
	sites := m.LayoutSitesOf(sym(t, p, "engine"))
	if len(sites) != 2 {
		t.Fatalf("LayoutSitesOf(engine) has %d sites, want 2", len(sites))
	}
}

// The `start` every action body inherits is one library element, so a Layout
// about `A::start` positions A's start alone, and one about clause naming
// two owners' starts keeps each owner's namespace apart.
func TestMemberLayoutOfKeepsInheritedMembersApartByOwner(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		action def A { action a; first start then a; }
		action def B { action b; first start then b; }
		action def C { action c; first start then c; }
		view v {
			expose A; expose B; expose C;
			metadata Layout about A::start { x = 10; y = 10; width = 15; height = 15; }
			metadata Layout about B::start, C::start { x = 20; y = 20; width = 15; height = 15; }
		}
	`)
	view := sym(t, p, "v")
	for _, tc := range []struct {
		owner string
		x     float64
	}{{"A", 10}, {"B", 20}, {"C", 20}} {
		site, ok := m.MemberLayoutOf(view, sym(t, p, tc.owner), "start")
		if !ok || site.Layout == nil || site.Layout.X != tc.x {
			t.Fatalf("MemberLayoutOf(v, %s, start) = %+v, %v", tc.owner, site, ok)
		}
		if !sameElement(site.Via, sym(t, p, tc.owner)) {
			t.Errorf("MemberLayoutOf(v, %s, start) reached start via %v", tc.owner, site.Via)
		}
	}
	start, ok := m.LookupMember(sym(t, p, "A"), "start")
	if !ok {
		t.Fatal("A has no start")
	}
	if sites := m.LayoutSitesOf(start); len(sites) != 3 {
		t.Fatalf("LayoutSitesOf(start) has %d sites, want 3", len(sites))
	}
}

// A Style and the Notes about an inherited member resolve by owner as its
// Layout does, so one body's start is coloured and annotated alone.
func TestMemberStyleAndNotesOfKeepInheritedMembersApartByOwner(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		action def A { action a; first start then a; }
		action def B { action b; first start then b; }
		view v {
			expose A; expose B;
			metadata Style about A::start { fill = "#C00000"; }
			metadata Note about A::start { text = "first"; x = 1; y = 1; }
			metadata Note about A::start { text = "second"; x = 2; y = 2; }
			metadata Note about B::start { text = "other"; x = 3; y = 3; }
		}
	`)
	view := sym(t, p, "v")
	if site, ok := m.MemberStyleOf(view, sym(t, p, "A"), "start"); !ok || site.Style == nil || site.Style.Fill != "#C00000" {
		t.Errorf("MemberStyleOf(v, A, start) = %+v, %v", site, ok)
	}
	if site, ok := m.MemberStyleOf(view, sym(t, p, "B"), "start"); ok {
		t.Errorf("MemberStyleOf(v, B, start) = %+v, want none", site)
	}
	var texts []string
	for _, site := range m.MemberNotesOf(view, sym(t, p, "A"), "start") {
		if site.Note != nil {
			texts = append(texts, site.Note.Text)
		}
	}
	if want := []string{"first", "second"}; !slices.Equal(texts, want) {
		t.Errorf("MemberNotesOf(v, A, start) = %q, want %q", texts, want)
	}
	if notes := m.MemberNotesOf(view, sym(t, p, "B"), "start"); len(notes) != 1 || notes[0].Note == nil || notes[0].Note.Text != "other" {
		t.Errorf("MemberNotesOf(v, B, start) = %+v, want the one note", notes)
	}
}

// A Layout stated on an inherited member itself positions it in every body
// inheriting it, after one naming the member as the body's: qualified through
// the body, or stated unqualified in the body. A member the body declares
// itself resolves as any element does.
func TestMemberLayoutOfFallsBackToInheritedMembersOwnLayout(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		action def Base { action s { @Layout { x = 1; y = 1; } } }
		action def A :> Base { action a; first s then a; }
		action def B :> Base { action b; first s then b; metadata Layout about s { x = 20; y = 20; } }
		action def C :> Base { action c; first s then c; }
		action def D { action s { @Layout { x = 4; y = 4; } } }
		view v {
			expose A; expose B; expose C; expose D;
			metadata Layout about A::s { x = 10; y = 10; }
		}
	`)
	view := sym(t, p, "v")
	for _, tc := range []struct {
		owner string
		x     float64
	}{{"A", 10}, {"B", 20}, {"C", 1}, {"D", 4}} {
		site, ok := m.MemberLayoutOf(view, sym(t, p, tc.owner), "s")
		if !ok || site.Layout == nil || site.Layout.X != tc.x {
			t.Errorf("MemberLayoutOf(v, %s, s) = %+v, %v, want x = %v", tc.owner, site, ok, tc.x)
		}
	}
}

// A Layout naming a member through an inheriting body, or stated unqualified in
// one, positions that body's member alone: neither the declaring body's nor an
// enclosing body's that inherits the member too. One stated unqualified where no
// body but the declaring one has the member is the declaring body's, which every
// inheriting body falls back to.
func TestMemberLayoutOfKeepsTheDeclaringMemberApartFromInheritors(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		action def Base { action s; first s then done; }
		action def A :> Base {
			action a; first s then a;
			action def N :> Base { action n; first s then n; metadata Layout about s { x = 30; y = 30; } }
		}
		action def B :> Base { action b; first s then b; }
		view v {
			expose Base; expose A; expose A::N; expose B;
			metadata Layout about B::s { x = 20; y = 20; }
		}
		view w { expose Base; expose A; expose B; private import Base::*; metadata Layout about s { x = 40; y = 40; } }
	`)
	for _, tc := range []struct {
		view, owner string
		x           float64
		found       bool
	}{
		{"v", "B", 20, true},
		{"v", "A::N", 30, true},
		{"v", "Base", 0, false},
		{"v", "A", 0, false},
		{"w", "Base", 40, true},
		{"w", "A", 40, true},
		{"w", "B", 40, true},
	} {
		owner := sym(t, p, strings.Split(tc.owner, "::")[0])
		if rest := strings.Split(tc.owner, "::")[1:]; len(rest) > 0 {
			owner = sym(t, owner.Scope, rest[0])
		}
		site, ok := m.MemberLayoutOf(sym(t, p, tc.view), owner, "s")
		if ok != tc.found || ok && (site.Layout == nil || site.Layout.X != tc.x) {
			t.Errorf("MemberLayoutOf(%s, %s, s) = %+v, %v, want x = %v, %v", tc.view, tc.owner, site, ok, tc.x, tc.found)
		}
	}
}

// A view's own site wins over one applying in every view whichever body each
// names: a view positioning an inherited member through the declaring body
// overrides a Layout stated outside any view through the inheriting body, and
// outside that view the latter applies.
func TestMemberLayoutOfPrefersTheViewsSiteOverAnyOwnersGlobalOne(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		action def Base { action s; first s then done; }
		action def A :> Base { action a; first s then a; }
		metadata Layout about A::s { x = 10; y = 10; }
		view v { expose A; metadata Layout about Base::s { x = 20; y = 20; } }
		view w { expose A; }
	`)
	a := sym(t, p, "A")
	for _, tc := range []struct {
		view string
		x    float64
	}{{"v", 20}, {"w", 10}} {
		site, ok := m.MemberLayoutOf(sym(t, p, tc.view), a, "s")
		if !ok || site.Layout == nil || site.Layout.X != tc.x {
			t.Errorf("MemberLayoutOf(%s, A, s) = %+v, %v, want x = %v", tc.view, site, ok, tc.x)
		}
	}
	if site, ok := m.MemberLayoutOf(nil, a, "s"); !ok || site.Layout == nil || site.Layout.X != 10 {
		t.Errorf("MemberLayoutOf(nil, A, s) = %+v, %v, want x = 10", site, ok)
	}
}

func TestRouteOfReadsWaypointPairs(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part a; part b;
		connection c connect a to b;
		view v { expose a; expose b; expose c; metadata Route about c { points = (10, 20, 30.5, 40); } }
	`)
	site, ok := m.RouteOf(sym(t, p, "v"), sym(t, p, "c"))
	if !ok || site.Route == nil {
		t.Fatalf("RouteOf(v, c) = %+v, %v", site, ok)
	}
	want := []Waypoint{{10, 20}, {30.5, 40}}
	if len(site.Route.Points) != 2 || site.Route.Points[0] != want[0] || site.Route.Points[1] != want[1] {
		t.Fatalf("route points = %v, want %v", site.Route.Points, want)
	}
}

func TestRouteOfReportsAnOddPointCount(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part a; part b;
		connection c connect a to b { @Route { points = (1, 2, 3); } }
	`)
	site, ok := m.RouteOf(nil, sym(t, p, "c"))
	if !ok || site.Route != nil || site.PointCount != 3 {
		t.Fatalf("RouteOf(nil, c) = %+v, %v", site, ok)
	}
	if len(site.Problems) != 1 || !strings.Contains(site.Problems[0].Message, "3 values") {
		t.Fatalf("problems = %+v", site.Problems)
	}
}

func TestLayoutOfReportsANonConstantBinding(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		attribute pos : ScalarValues::Real;
		part engine { @Layout { x = pos; y = 2; } }
	`)
	site, ok := m.LayoutOf(nil, sym(t, p, "engine"))
	if !ok || site.Layout != nil {
		t.Fatalf("LayoutOf(nil, engine) = %+v, %v", site, ok)
	}
	if len(site.Problems) != 1 || site.Problems[0].Message != "x of Layout is not a constant number" {
		t.Fatalf("problems = %+v", site.Problems)
	}
}

func TestCanvasOfReadsTheViewsCanvas(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view a { expose engine; @Canvas { unit = "px"; width = 1200; height = 800; } }
		view b { expose engine; }
	`)
	site, ok := m.CanvasOf(sym(t, p, "a"))
	if !ok || site.Canvas == nil {
		t.Fatalf("CanvasOf(a) = %+v, %v", site, ok)
	}
	if site.Canvas.Unit != "px" || site.Canvas.Width != 1200 || site.Canvas.Height != 800 {
		t.Fatalf("canvas = %+v", site.Canvas)
	}
	if site, ok := m.CanvasOf(sym(t, p, "b")); ok {
		t.Fatalf("CanvasOf(b) = %+v, want none", site)
	}
}

// A Canvas extent is a pair: an explicit zero is a size, an unbound pair is
// none, and one of the two is reported.
func TestCanvasExtentNeedsBothWidthAndHeight(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view zero { expose engine; @Canvas { width = 0; height = 0; } }
		view unit { expose engine; @Canvas { unit = "mm"; } }
		view half { expose engine; @Canvas { unit = "px"; width = 640; } }
	`)
	if site, ok := m.CanvasOf(sym(t, p, "zero")); !ok || site.Canvas == nil || !site.Canvas.HasSize || site.Canvas.Width != 0 || site.Canvas.Height != 0 || len(site.Problems) != 0 {
		t.Fatalf("CanvasOf(zero) = %+v, %v, want a 0×0 extent", site, ok)
	}
	if site, ok := m.CanvasOf(sym(t, p, "unit")); !ok || site.Canvas == nil || site.Canvas.HasSize || site.Canvas.Unit != "mm" || len(site.Problems) != 0 {
		t.Fatalf("CanvasOf(unit) = %+v, %v, want a unit and no extent", site, ok)
	}
	site, ok := m.CanvasOf(sym(t, p, "half"))
	if !ok || site.Canvas == nil || site.Canvas.HasSize || site.Canvas.Unit != "px" {
		t.Fatalf("CanvasOf(half) = %+v, %v, want the unit and no extent", site, ok)
	}
	if len(site.Problems) != 1 || site.Problems[0].Message != "Canvas binds one of width and height; an extent needs both" {
		t.Fatalf("problems of half = %+v", site.Problems)
	}
}

// A Canvas about a view stated outside its body is listed as a site of the view,
// so the layout pass reports it, but sizes nothing.
func TestCanvasOfIgnoresACanvasStatedOutsideTheViewBody(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view a { expose engine; }
		metadata Canvas about a { width = 400; }
		view b { expose engine; metadata Canvas about a { width = 800; } }
		view c { expose engine; metadata Canvas about c { width = 100; } }
	`)
	a := sym(t, p, "a")
	if got := len(m.LayoutSitesOf(a)); got != 2 {
		t.Fatalf("LayoutSitesOf(a) has %d sites, want 2", got)
	}
	for _, site := range m.LayoutSitesOf(a) {
		if site.StatedInBodyOf(a) {
			t.Fatalf("site %+v is stated in the body of a", site)
		}
	}
	if site, ok := m.CanvasOf(a); ok {
		t.Fatalf("CanvasOf(a) = %+v, want none", site)
	}
	c := sym(t, p, "c")
	if site, ok := m.CanvasOf(c); !ok || site.Canvas == nil || site.Canvas.Width != 100 || !site.StatedInBodyOf(c) {
		t.Fatalf("CanvasOf(c) = %+v, %v", site, ok)
	}
}

func TestStyleOfPrefersTheViewBodyAndNormalisesColours(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine { @Style { fill = "#ffe8bd"; font = "Arial"; fontSize = 11; bold = true; } }
		view a { expose engine; metadata Style about engine { line = "#336699"; italic = true; } }
		view b { expose engine; }
	`)
	engine := sym(t, p, "engine")
	site, ok := m.StyleOf(sym(t, p, "a"), engine)
	if !ok || site.Style == nil || !site.About {
		t.Fatalf("StyleOf(a, engine) = %+v, %v", site, ok)
	}
	if want := (Style{Line: "#336699", Italic: true}); *site.Style != want {
		t.Fatalf("view-local style = %+v, want %+v", *site.Style, want)
	}
	site, ok = m.StyleOf(sym(t, p, "b"), engine)
	if !ok || site.Style == nil {
		t.Fatalf("StyleOf(b, engine) = %+v, %v", site, ok)
	}
	if want := (Style{Fill: "#FFE8BD", Font: "Arial", FontSize: 11, Bold: true}); *site.Style != want {
		t.Fatalf("inline style = %+v, want %+v", *site.Style, want)
	}
}

func TestStyleOfReportsAMalformedColour(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine { @Style { fill = "orange"; fontSize = -2; } }
	`)
	site, ok := m.StyleOf(nil, sym(t, p, "engine"))
	if !ok || site.Style != nil {
		t.Fatalf("StyleOf(nil, engine) = %+v, %v", site, ok)
	}
	if len(site.Problems) != 2 ||
		site.Problems[0].Message != `fill of Style is "orange", not a colour written #RRGGBB` ||
		site.Problems[1].Message != "fontSize of Style is negative" {
		t.Fatalf("problems = %+v", site.Problems)
	}
}

func TestStyleOfRejectsAMalformedBoolean(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine { @Style { fill = "#FF0000"; bold = 7; } }
		part pump { @Style { fill = "#FF0000"; italic = "yes"; } }
	`)
	for _, name := range []string{"engine", "pump"} {
		site, ok := m.StyleOf(nil, sym(t, p, name))
		if !ok || site.Style != nil {
			t.Errorf("StyleOf(nil, %s) = %+v, %v; want the style withheld", name, site, ok)
		}
		if len(site.Problems) != 1 || !strings.HasSuffix(site.Problems[0].Message, "of Style is not a constant boolean") {
			t.Errorf("%s problems = %+v", name, site.Problems)
		}
	}
}

func TestNotesOfListsEveryNoteInTheView(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine { @Note { text = "always"; x = 1; y = 2; } }
		view a {
			expose engine;
			metadata Note about engine { text = "anchored"; x = 10; y = 20; width = 100; height = 40; }
			metadata Note about engine { text = "second"; x = 30; y = 40; }
			@Note { text = "free"; x = 0; y = 0; }
		}
		view b { expose engine; }
	`)
	engine, a := sym(t, p, "engine"), sym(t, p, "a")
	notes := m.NotesOf(a, engine)
	if len(notes) != 3 {
		t.Fatalf("NotesOf(a, engine) has %d notes, want 3", len(notes))
	}
	if n := notes[0].Note; n == nil || n.Text != "always" || notes[0].About {
		t.Fatalf("inline note = %+v", n)
	}
	if n := notes[1].Note; n == nil || n.Text != "anchored" || !n.HasSize || n.Width != 100 || n.Height != 40 {
		t.Fatalf("first about note = %+v", n)
	}
	if n := notes[2].Note; n == nil || n.Text != "second" || n.HasSize {
		t.Fatalf("second about note = %+v", n)
	}
	if got := m.NotesOf(sym(t, p, "b"), engine); len(got) != 1 || got[0].Note.Text != "always" {
		t.Fatalf("NotesOf(b, engine) = %+v", got)
	}
	if free := m.NotesOf(a, a); len(free) != 1 || free[0].Note.Text != "free" {
		t.Fatalf("NotesOf(a, a) = %+v", free)
	}
}

// A note stated in a nested view's body belongs to that view's drawing alone:
// it is listed for the view stating it, not for the view enclosing it.
func TestNotesOfScopesANoteStatedInANestedViewToIt(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view outer {
			expose engine;
			view inner {
				expose engine;
				@Note { text = "inner"; x = 1; y = 2; }
			}
		}
	`)
	outer := sym(t, p, "outer")
	inner := sym(t, outer.Scope, "inner")
	notes := m.NotesOf(inner, inner)
	if len(notes) != 1 || notes[0].Note == nil || notes[0].Note.Text != "inner" {
		t.Fatalf("NotesOf(inner, inner) = %+v", notes)
	}
	if got := m.NotesOf(outer, inner); len(got) != 0 {
		t.Fatalf("NotesOf(outer, inner) = %+v, want none", got)
	}
}

func TestNotesOfReportsAnIncompleteNote(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine { @Note { x = 1; width = 10; } }
	`)
	notes := m.NotesOf(nil, sym(t, p, "engine"))
	if len(notes) != 1 || notes[0].Note != nil {
		t.Fatalf("NotesOf(nil, engine) = %+v", notes)
	}
	want := []string{
		"Note binds no text to show",
		"Note binds no x and y to place the note at",
		"Note binds one of width and height; a size needs both",
	}
	if len(notes[0].Problems) != len(want) {
		t.Fatalf("problems = %+v", notes[0].Problems)
	}
	for i, p := range notes[0].Problems {
		if p.Message != want[i] {
			t.Errorf("problem %d = %q, want %q", i, p.Message, want[i])
		}
	}
}

func TestPicturesOfListsEveryPictureOfTheView(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view a {
			expose engine;
			@Picture { location = "images/bench.png"; x = 0; y = 0; width = 823; height = 577; alt = "the bench"; }
			@Picture { location = "images/logo.png"; x = 700; y = 20; width = 80; height = 40; above = true; }
		}
		view b { expose engine; }
	`)
	a := sym(t, p, "a")
	pics := m.PicturesOf(a)
	if len(pics) != 2 {
		t.Fatalf("PicturesOf(a) has %d pictures, want 2", len(pics))
	}
	if pic := pics[0].Picture; pic == nil || pic.Location != "images/bench.png" || pic.X != 0 || pic.Y != 0 ||
		pic.Width != 823 || pic.Height != 577 || pic.Alt != "the bench" || pic.Above {
		t.Fatalf("first picture = %+v", pic)
	}
	if pic := pics[1].Picture; pic == nil || pic.Location != "images/logo.png" || pic.X != 700 || pic.Y != 20 ||
		pic.Width != 80 || pic.Height != 40 || pic.Alt != "" || !pic.Above {
		t.Fatalf("second picture = %+v", pic)
	}
	if got := m.PicturesOf(sym(t, p, "b")); len(got) != 0 {
		t.Fatalf("PicturesOf(b) = %+v", got)
	}
	if got := m.PicturesOf(nil); got != nil {
		t.Fatalf("PicturesOf(nil) = %+v", got)
	}
}

func TestPicturesOfReportsAnIncompletePicture(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		view a {
			@Picture { x = 1; width = 10; }
			@Picture { location = ""; x = 0; y = 0; width = 0; height = 10; }
			@Picture { location = "https://example.org/a.png"; x = 0; y = 0; width = 10; height = 10; }
			@Picture { location = "data:image/png;base64,iVBORw0KGgo="; x = 0; y = 0; width = 10; height = 10; }
		}
	`)
	pics := m.PicturesOf(sym(t, p, "a"))
	if len(pics) != 4 || pics[0].Picture != nil || pics[1].Picture != nil || pics[2].Picture != nil || pics[3].Picture != nil {
		t.Fatalf("PicturesOf(a) = %+v", pics)
	}
	for i, want := range [][]string{{
		"Picture binds no location to read the picture from",
		"Picture binds no x and y to place the picture at",
		"Picture binds no width and height to size the picture to",
	}, {
		"location of Picture is empty",
		"width and height of Picture must be positive",
	}, {
		"location of Picture is a URL, not the path of a file the drawing tools can read",
	}, {
		"location of Picture is a URL, not the path of a file the drawing tools can read",
	}} {
		if len(pics[i].Problems) != len(want) {
			t.Fatalf("picture %d problems = %+v", i, pics[i].Problems)
		}
		for j, p := range pics[i].Problems {
			if p.Message != want[j] {
				t.Errorf("picture %d problem %d = %q, want %q", i, j, p.Message, want[j])
			}
		}
	}
}

func TestSymbolDeclaringFindsATransitionByItsDeclaration(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		state def S {
			entry; then off;
			state off;
			state on;
			transition off_on first off then on { @Route { points = (0, 0, 10, 10); } }
		}
	`)
	s := sym(t, p, "S")
	trans := sym(t, s.Scope, "off_on")
	got, ok := m.SymbolDeclaring(s.Scope, trans.Decl)
	if !ok || got != trans {
		t.Fatalf("SymbolDeclaring = %v, %v, want %v", got, ok, trans)
	}
	if site, ok := m.RouteOf(nil, got); !ok || site.Route == nil || len(site.Route.Points) != 2 {
		t.Fatalf("RouteOf(nil, off_on) = %+v, %v", site, ok)
	}
}

// A declaration inherited from a definition in another document is traced to
// its symbol from the scope of the usage's document.
func TestSymbolDeclaringSearchesEveryDocument(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		state def S {
			entry; then off;
			state off { @Layout { x = 1; y = 2; } }
		}
	`)
	other := parser.New(source.New("other.sysml", []byte("package Q { state s : P::S; }\n")))
	otherRoot := other.ParseFile()
	if len(other.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", other.Diagnostics)
	}
	idx := m.resolver.Index()
	idx.AddDocument("other.sysml", otherRoot)
	off := sym(t, sym(t, p, "S").Scope, "off")
	got, ok := m.SymbolDeclaring(idx.DocumentRoot("other.sysml"), off.Decl)
	if !ok || got != off {
		t.Fatalf("SymbolDeclaring from other.sysml = %v, %v, want %v", got, ok, off)
	}
	if site, ok := m.LayoutOf(nil, got); !ok || site.Layout == nil || site.Layout.X != 1 {
		t.Fatalf("LayoutOf(nil, off) = %+v, %v", site, ok)
	}
}

// A Layout binding only collapsed or a show… switch needs no x and y: it folds
// or hides without placing. One binding a size, one coordinate, or nothing still needs a place.
func TestLayoutFoldOnlyNeedsNoPlace(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part def Engine;
		part engine : Engine;
		view folded { expose engine; metadata Layout about engine { collapsed = true; } }
		view hidden { expose engine; metadata Layout about engine { showAttributes = false; } }
		view sized { expose engine; metadata Layout about engine { collapsed = true; width = 10; height = 10; } }
		view bare { expose engine; metadata Layout about engine { } }
		view xOnly { expose engine; metadata Layout about engine { x = 120; collapsed = true; } }
		view yOnly { expose engine; metadata Layout about engine { y = 40; showAttributes = false; } }
	`)
	engine := sym(t, p, "engine")

	site, ok := m.LayoutOf(sym(t, p, "folded"), engine)
	if !ok || site.Layout == nil || len(site.Problems) != 0 {
		t.Fatalf("LayoutOf(folded, engine) = %+v, %v", site, ok)
	}
	if !site.Layout.Unplaced || !site.Layout.Collapsed || site.Layout.HasSize {
		t.Errorf("fold-only layout = %+v, want unplaced and collapsed", site.Layout)
	}

	site, ok = m.LayoutOf(sym(t, p, "hidden"), engine)
	if !ok || site.Layout == nil || len(site.Problems) != 0 {
		t.Fatalf("LayoutOf(hidden, engine) = %+v, %v", site, ok)
	}
	if !site.Layout.Unplaced || !site.Layout.Hidden.Attributes || site.Layout.Collapsed {
		t.Errorf("hide-only layout = %+v, want unplaced with attributes hidden", site.Layout)
	}

	for _, name := range []string{"sized", "bare", "xOnly", "yOnly"} {
		site, ok = m.LayoutOf(sym(t, p, name), engine)
		if !ok || site.Layout != nil || len(site.Problems) != 1 || site.Problems[0].Message != "Layout binds no x and y to place the element at" {
			t.Errorf("LayoutOf(%s, engine) = %+v, %v, want the missing-place problem and no Layout", name, site, ok)
		}
	}
}

func TestStyleOfReadsTheLineWidth(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine { @Style { line = "#336699"; lineWidth = 2.5; } }
		part pump { @Style { lineWidth = 4; } }
	`)
	site, ok := m.StyleOf(nil, sym(t, p, "engine"))
	if !ok || site.Style == nil || len(site.Problems) != 0 {
		t.Fatalf("StyleOf(nil, engine) = %+v, %v", site, ok)
	}
	if want := (Style{Line: "#336699", LineWidth: 2.5}); *site.Style != want {
		t.Errorf("engine style = %+v, want %+v", *site.Style, want)
	}
	site, ok = m.StyleOf(nil, sym(t, p, "pump"))
	if !ok || site.Style == nil || *site.Style != (Style{LineWidth: 4}) {
		t.Errorf("StyleOf(nil, pump) = %+v, %v, want a line width of 4 alone", site, ok)
	}
}

// A line width is a thickness in points: zero and negative widths draw nothing
// a form can honour, so the style is withheld with the problem.
func TestStyleOfReportsALineWidthThatIsNotPositive(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine { @Style { fill = "#FF0000"; lineWidth = 0; } }
		part pump { @Style { lineWidth = -1.5; } }
		part valve { @Style { lineWidth = "thick"; } }
	`)
	for name, want := range map[string]string{
		"engine": "lineWidth of Style is not a positive finite number",
		"pump":   "lineWidth of Style is not a positive finite number",
		"valve":  "lineWidth of Style is not a constant number",
	} {
		site, ok := m.StyleOf(nil, sym(t, p, name))
		if !ok || site.Style != nil {
			t.Errorf("StyleOf(nil, %s) = %+v, %v; want the style withheld", name, site, ok)
			continue
		}
		if len(site.Problems) != 1 || !strings.HasSuffix(site.Problems[0].Message, want) {
			t.Errorf("%s problems = %+v, want %q", name, site.Problems, want)
		}
	}
}

// showKeyword = false hides the «kind» line of the element's box, and like the
// compartment switches it needs no place.
func TestLayoutShowKeywordHidesTheKeywordLine(t *testing.T) {
	m, p := layoutModel(t, `
		private import DiagramLayout::*;
		part engine;
		view bare { expose engine; metadata Layout about engine { showKeyword = false; } }
		view placed { expose engine; metadata Layout about engine { x = 10; y = 20; showKeyword = false; showParts = false; } }
		view shown { expose engine; metadata Layout about engine { x = 10; y = 20; showKeyword = true; } }
		view malformed { expose engine; metadata Layout about engine { x = 10; y = 20; showKeyword = 1; } }
	`)
	engine := sym(t, p, "engine")
	site, ok := m.LayoutOf(sym(t, p, "bare"), engine)
	if !ok || site.Layout == nil || len(site.Problems) != 0 {
		t.Fatalf("LayoutOf(bare, engine) = %+v, %v", site, ok)
	}
	if want := (HiddenParts{Keyword: true}); !site.Layout.Unplaced || site.Layout.Hidden != want {
		t.Errorf("bare layout = %+v, want unplaced with the keyword alone hidden", site.Layout)
	}
	site, ok = m.LayoutOf(sym(t, p, "placed"), engine)
	if want := (HiddenParts{Keyword: true, Parts: true}); !ok || site.Layout == nil || site.Layout.Unplaced || site.Layout.Hidden != want {
		t.Errorf("LayoutOf(placed, engine) = %+v, %v, want placed with the keyword and parts hidden", site, ok)
	}
	site, ok = m.LayoutOf(sym(t, p, "shown"), engine)
	if !ok || site.Layout == nil || site.Layout.Hidden.Any() {
		t.Errorf("LayoutOf(shown, engine) = %+v, %v, want nothing hidden", site, ok)
	}
	site, ok = m.LayoutOf(sym(t, p, "malformed"), engine)
	if !ok || len(site.Problems) != 1 || !strings.HasSuffix(site.Problems[0].Message, "showKeyword of Layout is not a constant boolean") {
		t.Errorf("LayoutOf(malformed, engine) = %+v, %v, want the boolean problem", site, ok)
	}
}

// A Layout of no extent, or stated past what a drawing reaches, is a problem and places nothing:
// the routers have no room to draw round such a box.
func TestLayoutOfReportsABoxNoRouterCanDrawRound(t *testing.T) {
	for body, want := range map[string]string{
		"x = 1; y = 2; width = 0; height = 37;": "width and height of Layout must not be 0",
		"x = 1; y = 2; width = 54; height = 0;": "width and height of Layout must not be 0",
		"x = 1e300; y = 2;":                     "x of Layout is past the 10000000 a drawing reaches from the origin",
		"x = 1; y = -20000000;":                 "y of Layout is past the 10000000 a drawing reaches from the origin",
	} {
		m, p := layoutModel(t, `
			private import DiagramLayout::*;
			part engine { @Layout { `+body+` } }
		`)
		engine := sym(t, p, "engine")
		site, _ := m.LayoutOf(nil, engine)
		if site == nil || site.Layout != nil || len(site.Problems) != 1 || site.Problems[0].Message != want {
			t.Errorf("%s: site %+v, want the one problem %q and no Layout", body, site, want)
		}
	}
}
