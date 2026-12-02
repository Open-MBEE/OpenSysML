package runtime

import "testing"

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
