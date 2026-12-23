package route

import (
	"slices"
	"testing"
)

func TestPolishStraightensPixelJogWithoutMovingNamedPort(t *testing.T) {
	shapes := []Shape{
		{ID: "source", Box: Box{0, 0, 20, 20}},
		{ID: "target", Box: Box{0.5, 60, 20, 20}},
	}
	original := []Point{{10, 20}, {10, 40}, {11, 40}, {11, 60}}
	for _, tc := range []struct {
		name, fromPort, toPort string
		want                   []Point
	}{
		{"free", "", "", []Point{{10, 20}, {10, 60}}},
		{"target pinned", "", "p", []Point{{11, 20}, {11, 60}}},
		{"both pinned", "p", "p", original},
	} {
		t.Run(tc.name, func(t *testing.T) {
			routes := []Route{{Index: 0, Points: original}}
			Polish(routes, []Edge{{Index: 0, From: "source", To: "target", FromPort: tc.fromPort, ToPort: tc.toPort}}, shapes, nil)
			if got := routes[0].Points; !slices.Equal(got, tc.want) {
				t.Fatalf("route = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPolishSlidesEndpointWithinHalfPixelOfFace(t *testing.T) {
	shapes := []Shape{
		{ID: "source", Box: Box{0, 0, 20, 19.75}},
		{ID: "target", Box: Box{0, 60.25, 20, 20}},
	}
	routes := []Route{{Index: 0, Points: []Point{{10, 20}, {10, 40}, {11, 40}, {11, 60}}}}
	Polish(routes, []Edge{{Index: 0, From: "source", To: "target"}}, shapes, nil)
	want := []Point{{10, 20}, {10, 60}}
	if got := routes[0].Points; !slices.Equal(got, want) {
		t.Fatalf("route = %v, want %v", got, want)
	}
}

func TestPolishSeparatesLanesAcrossRoutingGroups(t *testing.T) {
	shapes := []Shape{
		{ID: "source", Box: Box{0, 0, 100, 20}},
		{ID: "target", Box: Box{70, 100, 20, 20}},
		{ID: "obstacle", Box: Box{61, 45, 20, 10}},
	}
	fixed := []Point{{50, 30}, {50, 70}}
	routes := []Route{
		{Index: 0, Points: fixed},
		{Index: 1, Points: []Point{{50.5, 20}, {50.5, 80}, {80, 80}, {80, 100}}},
	}
	Polish(routes, []Edge{{Index: 1, From: "source", To: "target"}}, shapes, &Box{0, 0, 120, 120})
	if got := routes[0].Points; !slices.Equal(got, fixed) {
		t.Fatalf("route from other group moved: %v", got)
	}
	want := []Point{{42.5, 20}, {42.5, 80}, {80, 80}, {80, 100}}
	if got := routes[1].Points; !slices.Equal(got, want) {
		t.Fatalf("route = %v, want %v", got, want)
	}
}
