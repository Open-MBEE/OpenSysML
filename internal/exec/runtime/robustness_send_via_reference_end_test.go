package runtime

import (
	"strings"
	"testing"
)

// TestRuntimeRobustnessSendViaReferenceEnd: inside a part, a connection whose sending end
// is led by a reference carries the send of the object that reference holds (SysML v2
// §7.13.3), whether a sibling part or an object the reference's value constructs.
func TestRuntimeRobustnessSendViaReferenceEnd(t *testing.T) {
	link := `interface link connect source.outp to system.inp; }
		part h : Holder; }`
	for _, tt := range []struct{ name, body string }{
		{"a_reference_holding_a_sibling_part", `part def Holder { part system : Receiver;
		part operator : Operator;
		ref part source : Operator = operator;
		` + link},
		{"a_reference_holding_a_constructed_object", `part def Holder { part system : Receiver;
		ref part source : Operator = new Operator();
		` + link},
		{"a_part_holding_a_constructed_object", `part def Holder { part system : Receiver;
		part source : Operator = new Operator();
		` + link},
		{"a_reference_declared_before_the_part_it_holds", `part def Holder { part system : Receiver;
		ref part source : Operator = operator;
		part operator : Operator;
		` + link},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := parseAndBuild(t, namespaceEndpointHead+tt.body)
			idx, _, ctx := buildRuntime(t, "<test>", file)
			h, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::h"))
			if err != nil {
				t.Fatalf("instantiate h: %v", err)
			}
			source, ok, err := ctx.fvObject(h, "source")
			if err != nil || !ok {
				t.Fatalf("read h.source = %v, %v, want an object", ok, err)
			}
			for _, b := range ctx.objectBehaviors {
				if b.Err != nil {
					t.Fatalf("behavior of object #%d: %v", b.Object.ID, b.Err)
				}
			}
			if source.Type == nil || source.Type.Name != "Operator" && source.Type.Name != "operator" {
				t.Fatalf("h.source holds %v, want an Operator", source.Type)
			}
			system, ok, err := ctx.fvObject(h, "system")
			if err != nil || !ok {
				t.Fatalf("read h.system = %v, %v", ok, err)
			}
			if got := heardBy(t, ctx, system, "m"); got != 1 {
				t.Errorf("system heard %d, want 1", got)
			}
		})
	}
}

// TestRuntimeRobustnessSendViaReferenceEndUnrelated: a part's send goes through no reference
// of its owner holding another object, one a constructor value makes or a feature chain binds.
func TestRuntimeRobustnessSendViaReferenceEndUnrelated(t *testing.T) {
	for _, tt := range []struct {
		name, source string
		spare        int64
	}{
		{"a_constructor_value", `ref part source : Operator = new Operator();`, 0},
		// The part the chain reaches sends through the reference too: spare hears that one alone.
		{"a_bound_feature_chain", `part other : Operator;
		part relay : Relay { ref part redefines sender = other; }
		ref part source : Operator; bind source = relay.sender;`, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := parseAndBuild(t, namespaceEndpointHead+`part def Relay { ref part sender : Operator; }
		part def Holder {
		part system : Receiver; part spare : Receiver; part operator : Operator;
		`+tt.source+`
		interface direct connect operator.outp to system.inp;
		interface relayed connect source.outp to spare.inp; }
		part h : Holder; }`)
			idx, _, ctx := buildRuntime(t, "<test>", file)
			h, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::h"))
			if err != nil {
				t.Fatalf("instantiate h: %v", err)
			}
			for _, b := range ctx.objectBehaviors {
				if b.Err != nil {
					t.Fatalf("behavior of object #%d: %v", b.Object.ID, b.Err)
				}
			}
			if tt.spare == 0 && h.FeatureValues["source"].Materialized {
				t.Errorf("h.source was read by the operator's send, want its object left unmade")
			}
			for feature, want := range map[string]int64{"system": 1, "spare": tt.spare} {
				receiver, ok, err := ctx.fvObject(h, feature)
				if err != nil || !ok {
					t.Fatalf("read h.%s = %v, %v", feature, ok, err)
				}
				if got := heardBy(t, ctx, receiver, "m"); got != want {
					t.Errorf("%s heard %d, want %d", feature, got, want)
				}
			}
		})
	}
}

// TestRuntimeRobustnessSendViaReferenceEndReassigned: a reference whose declared value
// constructs an object carries the send of a part an assignment has since given it.
func TestRuntimeRobustnessSendViaReferenceEndReassigned(t *testing.T) {
	head, _, _ := strings.Cut(namespaceEndpointHead, "part def Operator")
	file := parseAndBuild(t, head+`item def Go;
		part def Operator {
			port outp : ~Wire;
			perform action go {
				first start;
				then action w accept Go;
				then action p send new Ping() via outp;
				then done;
			}
		}
		part def Holder { part system : Receiver; part operator : Operator;
		ref part source : Operator = new Operator();
		interface link connect source.outp to system.inp;
		perform action run {
			first start;
			then assign source := operator;
			then action tell send new Go() to operator;
			then done;
		} }
		part h : Holder; }`)
	idx, _, ctx := buildRuntime(t, "<test>", file)
	h, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::h"))
	if err != nil {
		t.Fatalf("instantiate h: %v", err)
	}
	for _, b := range ctx.objectBehaviors {
		if b.Err != nil {
			t.Fatalf("behavior of object #%d: %v", b.Object.ID, b.Err)
		}
	}
	system, ok, err := ctx.fvObject(h, "system")
	if err != nil || !ok {
		t.Fatalf("read h.system = %v, %v", ok, err)
	}
	if got := heardBy(t, ctx, system, "m"); got != 1 {
		t.Errorf("system heard %d, want 1", got)
	}
}
