package bir

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/birschema"
)

// sampleAction is a two-node flow whose second node is reached by a guarded succession.
func sampleAction() *Artifact {
	return &Artifact{
		Version:  Version,
		Kind:     KindAction,
		Root:     1,
		Elements: []Element{{Name: "x", QualifiedName: "P::A::x", Kind: "attributeUsage"}},
		Scopes:   []Scope{{Owner: 1}},
		Expressions: [][]Expr{{
			{Kind: "op", Op: ">", Args: []ExprID{2, 3}, Scope: 1},
			{Kind: "ref", Ref: &Name{Name: "x", Element: 1}, Scope: 1},
			{Kind: "int", Text: "1", Scope: 1},
		}},
		Flows: []Flow{{
			Scope:       1,
			Expressions: 1,
			Initial:     1,
			Finals:      []NodeID{2},
			Nodes: []Node{
				{Kind: "initial", Origin: Origin{Path: "P::A::start", Name: "start"}, Edges: []Edge{
					{Target: 2, Guard: &ExprRef{Table: 1, ID: 1}, Name: "<go>"},
				}},
				{Kind: "final", Origin: Origin{Path: "P::A::done", Name: "done"}},
			},
		}},
	}
}

// sampleMachine is a machine of one state with a transition to itself.
func sampleMachine() *Artifact {
	state := VertexRef{Kind: VertexState, Index: 1}
	return &Artifact{
		Version: Version,
		Kind:    KindStateMachine,
		Machine: &Machine{
			State:       2,
			Initial:     1,
			States:      []State{{Origin: Origin{Name: "s"}, Transitions: []TransitionID{1}}, {}},
			Transitions: []Transition{{Source: &state, Target: &state, Owner: 2}},
		},
	}
}

func TestEncodeRoundTripsThroughDecode(t *testing.T) {
	t.Parallel()
	for name, art := range map[string]*Artifact{"action": sampleAction(), "machine": sampleMachine()} {
		form, err := Encode(art)
		if err != nil {
			t.Fatalf("%s: encode: %v", name, err)
		}
		if strings.Contains(string(form), `\u003c`) || !strings.HasSuffix(string(form), "}\n") {
			t.Errorf("%s: the form escapes a name or does not end in one newline:\n%s", name, form)
		}
		decoded, err := Decode(form)
		if err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
		again, err := Encode(decoded)
		if err != nil || !bytes.Equal(form, again) {
			t.Errorf("%s: the decoded artifact encodes differently (%v)", name, err)
		}
	}
}

func TestDigestFollowsTheForm(t *testing.T) {
	t.Parallel()
	first, err := Digest(sampleAction())
	if err != nil {
		t.Fatal(err)
	}
	second, _ := Digest(sampleAction())
	if first != second || first == [16]byte{} {
		t.Fatalf("two digests of one artifact: %x and %x", first, second)
	}
	renamed := sampleAction()
	renamed.Flows[0].Nodes[0].Origin.Name = "begin"
	if third, _ := Digest(renamed); third == first {
		t.Error("a renamed node kept the digest")
	}
}

func TestDecodeRefusesAnUnknownVersion(t *testing.T) {
	t.Parallel()
	art := sampleAction()
	form, err := Encode(art)
	if err != nil {
		t.Fatal(err)
	}
	written := fmt.Appendf(nil, `"version": %d`, Version)
	newer := bytes.Replace(form, written, fmt.Appendf(nil, `"version": %d`, Version+1), 1)
	var refused *VersionError
	if _, err := Decode(newer); !errors.As(err, &refused) || refused.Got != Version+1 {
		t.Errorf("decode of version %d: %v", Version+1, err)
	}
	older := bytes.Replace(form, written, fmt.Appendf(nil, `"version": %d`, Version-1), 1)
	if _, err := Decode(older); !errors.As(err, &refused) || refused.Got != Version-1 {
		t.Errorf("decode of version %d: %v", Version-1, err)
	}
	art.Version = 0
	if _, err := Encode(art); !errors.As(err, &refused) {
		t.Errorf("encode of version 0: %v", err)
	}
}

func TestDecodeRefusesAMalformedForm(t *testing.T) {
	t.Parallel()
	form, err := Encode(sampleAction())
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"empty":                         nil,
		"not json":                      []byte("{"),
		"unknown field":                 bytes.Replace(form, []byte(`"kind": "action"`), []byte(`"kind": "action", "extra": 1`), 1),
		"trailing text":                 append(bytes.Clone(form), []byte("{}")...),
		"member in another case":        bytes.Replace(form, []byte(`"root": 1`), []byte(`"ROOT": 1`), 1),
		"nested member in another case": bytes.Replace(form, []byte(`"target": 2`), []byte(`"Target": 2`), 1),
		"member stated twice":           bytes.Replace(form, []byte(`"root": 1`), []byte(`"root": 2, "root": 1`), 1),
		"unknown kind":                  bytes.Replace(form, []byte(`"kind": "action"`), []byte(`"kind": "calc"`), 1),
		"no root":                       bytes.Replace(form, []byte(`"root": 1`), []byte(`"root": 0`), 1),
	}
	for name, data := range cases {
		if _, err := Decode(data); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateRefusesAReferenceToNoRecord(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path   string
		mutate func(a *Artifact)
		art    func() *Artifact
	}{
		{"root", func(a *Artifact) { a.Root = 2 }, sampleAction},
		{"scopes[1].owner", func(a *Artifact) { a.Scopes[0].Owner = 2 }, sampleAction},
		{"expressions[1][1].args[2]", func(a *Artifact) { a.Expressions[0][0].Args[1] = 4 }, sampleAction},
		{"expressions[1][2].ref.element", func(a *Artifact) { a.Expressions[0][1].Ref.Element = 9 }, sampleAction},
		{"flows[1].expressions", func(a *Artifact) { a.Flows[0].Expressions = 2 }, sampleAction},
		{"flows[1].initial", func(a *Artifact) { a.Flows[0].Initial = 3 }, sampleAction},
		{"flows[1].enclosingNode", func(a *Artifact) { a.Flows[0].EnclosingNode = 1 }, sampleAction},
		{"flows[1].nodes[1].edges[1].target", func(a *Artifact) { a.Flows[0].Nodes[0].Edges[0].Target = 3 }, sampleAction},
		{"flows[1].nodes[1].edges[1].guard.table", func(a *Artifact) { a.Flows[0].Nodes[0].Edges[0].Guard.Table = 0 }, sampleAction},
		{"flows[1].nodes[1].edges[1].guard.id", func(a *Artifact) { a.Flows[0].Nodes[0].Edges[0].Guard.ID = 4 }, sampleAction},
		{"flows[1].nodes[1].edges[1].gate.edge", func(a *Artifact) {
			a.Flows[0].Nodes[0].Edges[0].Gate = &EdgeRef{Node: 1, Edge: 2}
		}, sampleAction},
		{"flows[1].nodes[1].edges[1].flow", func(a *Artifact) { a.Flows[0].Nodes[0].Edges[0].Flow = 1 }, sampleAction},
		{"flows[1].nodes[2].blockNodes[1].node", func(a *Artifact) {
			a.Flows[0].Nodes[1].BlockNodes = []NodeRef{{Flow: 1, Node: 3}}
		}, sampleAction},
		{"machine.initial", func(a *Artifact) { a.Machine.Initial = 3 }, sampleMachine},
		{"machine.states[1].transitions[1]", func(a *Artifact) { a.Machine.States[0].Transitions[0] = 2 }, sampleMachine},
		{"machine.transitions[1].target.index", func(a *Artifact) { a.Machine.Transitions[0].Target = &VertexRef{Kind: VertexPseudostate, Index: 1} }, sampleMachine},
		{"machine.states[1].entry[1].body[1].targetNode", func(a *Artifact) {
			a.Machine.States[0].Entry = []Behavior{{Body: []Statement{{Kind: StmtEffect, TargetNode: 1}}}}
		}, sampleMachine},
		{"machine.states[1].do[1].nodeMultiplicities[1].node", func(a *Artifact) {
			a.Machine.States[0].Do = []Behavior{{NodeCounts: []NodeCount{{Node: 1}}}}
		}, sampleMachine},
	}
	for _, tc := range cases {
		art := tc.art()
		tc.mutate(art)
		var dangling *RefError
		if err := Validate(art); !errors.As(err, &dangling) || dangling.Path != tc.path {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
}

func TestZeroValuesAreRefusedNotDereferenced(t *testing.T) {
	t.Parallel()
	if _, err := Encode(nil); !errors.Is(err, ErrMalformed) {
		t.Errorf("encode of no artifact: %v", err)
	}
	if err := Validate(nil); !errors.Is(err, ErrMalformed) {
		t.Errorf("validate of no artifact: %v", err)
	}
	var refused *VersionError
	if _, err := Digest(&Artifact{}); !errors.As(err, &refused) {
		t.Errorf("digest of the zero artifact: %v", err)
	}
	if err := Validate(&Artifact{Version: Version, Kind: KindStateMachine}); !errors.Is(err, ErrMalformed) {
		t.Errorf("a state machine artifact with no machine: %v", err)
	}
	vertex := &Artifact{Version: Version, Kind: KindAction, Root: 1, Flows: []Flow{{}}, Elements: []Element{}}
	if err := Validate(vertex); err != nil {
		t.Errorf("an empty flow: %v", err)
	}
}

// A binding's element and a pin binding's pin element are optional: a form writing
// neither still reads, and one writing both reads back as written and is admitted by the schema.
// A reader of the version before a binding carried its element refuses a document
// that may carry one by its version, not as a member it does not know.
func TestAReaderBeforeBindingElementsRefusesByVersion(t *testing.T) {
	t.Parallel()
	const before = 1
	with := sampleAction()
	with.Flows[0].ValueBindings = []PinBinding{{Node: 1, Pin: "x", FromValue: true, PinElement: 1}}
	with.Flows[0].OwnBindings = []OwnBinding{{Ends: [2]string{"x", "x"}, Binding: Binding{Element: 1}}}
	form, err := Encode(with)
	if err != nil {
		t.Fatal(err)
	}
	var refused *VersionError
	if err := decode(form, new(Artifact), before); !errors.As(err, &refused) || refused.Got != Version || refused.Want != before {
		t.Errorf("a version %d reader of the artifact: %v", before, err)
	}
	const modelBefore = 2
	model := sampleModel()
	model.Flows[0].OwnBindings = []OwnBinding{{Ends: [2]string{"x", "x"}, Binding: Binding{Element: 1}}}
	modelForm, err := EncodeModel(model)
	if err != nil {
		t.Fatal(err)
	}
	if err := decode(modelForm, new(Model), modelBefore); !errors.As(err, &refused) || refused.Got != ModelVersion || refused.Want != modelBefore {
		t.Errorf("a version %d reader of the model: %v", modelBefore, err)
	}
}

func TestBindingElementsAreOptional(t *testing.T) {
	t.Parallel()
	without := sampleAction()
	without.Flows[0].ValueBindings = []PinBinding{{Node: 1, Pin: "x", FromValue: true}}
	without.Flows[0].OwnBindings = []OwnBinding{{Ends: [2]string{"x", "x"}}}
	with := sampleAction()
	with.Flows[0].ValueBindings = []PinBinding{{Node: 1, Pin: "x", FromValue: true, PinElement: 1}}
	with.Flows[0].OwnBindings = []OwnBinding{{Ends: [2]string{"x", "x"}, Binding: Binding{Element: 1}}}
	for name, art := range map[string]*Artifact{"without": without, "with": with} {
		form, err := Encode(art)
		if err != nil {
			t.Fatalf("%s: encode: %v", name, err)
		}
		if wrote := strings.Contains(string(form), `"pinElement"`) && strings.Contains(string(form), `"element": 1`); wrote != (name == "with") {
			t.Errorf("%s: the form writes the elements: %v\n%s", name, wrote, form)
		}
		decoded, err := Decode(form)
		if err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
		flow := decoded.Flows[0]
		if got, want := flow.ValueBindings[0].PinElement, art.Flows[0].ValueBindings[0].PinElement; got != want {
			t.Errorf("%s: the pin element reads back %d, want %d", name, got, want)
		}
		if got, want := flow.OwnBindings[0].Binding.Element, art.Flows[0].OwnBindings[0].Binding.Element; got != want {
			t.Errorf("%s: the binding's element reads back %d, want %d", name, got, want)
		}
		if err := birschema.Validate(form); err != nil {
			t.Errorf("%s: the schema refuses the form: %v", name, err)
		}
	}
}
