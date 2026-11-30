package subsettingmatrix

import "slices"

// defaults are the `default` kinds of the subsetted collection: the clause on an object collection, the
// clause on a data collection, and the elements each states.
var defaults = []struct {
	name, objects, data string
	objectElems         []string
	dataElems           []string
}{
	{"no default", "", "", nil, nil},
	{"a value default", " default z", " default 1", []string{"z"}, []string{"1"}},
	{"a null default", " default null", " default null", nil, nil},
	{"a collection default", " default (z, z2)", " default (1, 3)", []string{"z", "z2"}, []string{"1", "3"}},
}

// Cases lists the matrix: each `default` kind of a collection against each kind of feature subsetting it,
// then the rings of subsetters, in one object and across two.
func Cases() []Case {
	var cases []Case
	for _, d := range defaults {
		own := func(extra ...string) []string { return append(slices.Clone(d.objectElems), extra...) }
		nodes := []string{"y", "z", "z2"}
		const parts = "part y : Node; part z : Node; part z2 : Node; "
		collection := "part w : Node [*]" + d.objects + "; "
		cases = append(cases,
			Case{Name: d.name + ", a written required reference", Body: parts + collection + "ref part v : Node :> w;", Nodes: nodes,
				Want: map[string][]string{"v": {"y"}, "w": own("y")}, Write: &Write{To: "v", From: "y"}},
			Case{Name: d.name + ", a nonunique subsetter",
				Body: "attribute w : Integer [*] nonunique" + d.data + "; attribute v : Integer [*] nonunique :> w = (2, 2);",
				Want: map[string][]string{"v": {"2", "2"}, "w": append(slices.Clone(d.dataElems), "2", "2")}},
			Case{Name: d.name + ", a subsetter of a fixed collection too",
				Body: parts + collection + "part f : Node [*] = (y); ref part v : Node :> w, f;", Nodes: nodes,
				Want: map[string][]string{"f": {"y"}, "v": {"y"}, "w": own("y")}},
			Case{Name: d.name + ", a subsetter its owner binds",
				Body:  "part y : Node; part bag { part z : Node; part z2 : Node; part w : Node [*]" + d.objects + "; ref part v : Node :> w; } bind bag.v = y;",
				Nodes: []string{"y", "bag.z", "bag.z2"},
				Want:  map[string][]string{"bag.v": {"y"}, "bag.w": append(prefixed("bag.", d.objectElems), "y")}},
			Case{Name: d.name + ", a bound subsetter", Body: parts + collection + "ref part v : Node :> w; bind v = y;", Nodes: nodes,
				Want: map[string][]string{"v": {"y"}, "w": own("y")}},
			Case{Name: d.name + ", a required part below a reference",
				Body: parts + collection + "ref part v : Node :> w; part u : Node :> v;", Nodes: nodes,
				Want: map[string][]string{"u": {"u"}, "v": {"u"}, "w": own("u")}},
		)
	}
	return append(cases,
		Case{Name: "a ring of required parts", Body: "part a : Node :> b; part b : Node :> a;",
			Want: map[string][]string{"a": {"a"}, "b": {"a"}}},
		Case{Name: "a ring below a collection", Body: "part w : Node [*]; part a : Node :> w, b; part b : Node :> a;",
			Want: map[string][]string{"a": {"a"}, "b": {"a"}, "w": {"a"}}},
		Case{Name: "a ring below a defaulted collection", Nodes: []string{"z"},
			Body: "part z : Node; part w : Node [*] default z; part a : Node :> w, b; part b : Node :> a;",
			Want: map[string][]string{"a": {"a"}, "b": {"a"}, "w": {"z", "a"}}},
		Case{Name: "a ring of another object below a stated part", Nodes: []string{"y"},
			Body: "part y : Node; part bag { part w : Node = y; } part bench { part a : Node :> bag.w, b; part b : Node :> a; }",
			Want: map[string][]string{"bag.w": {"y"}, "bench.a": {"y"}, "bench.b": {"y"}}},
		Case{Name: "a ring of another object below a defaulted collection", Nodes: []string{"z"},
			Body: "part z : Node; part bag { part w : Node [*] default z; } part bench { part a : Node :> bag.w, b; part b : Node :> a; }",
			Want: map[string][]string{"bench.a": {"bench.a"}, "bench.b": {"bench.a"}, "bag.w": {"z", "bench.a"}}},
	)
}

func prefixed(prefix string, names []string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, prefix+name)
	}
	return out
}
