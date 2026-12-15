package export_test

import "testing"

// A typed member opening an expression body is written `defined by`; as `a : T;`
// it would read back as the body's shorthand parameter.
func TestBodyMemberTypingRoundTripsWithoutSourceText(t *testing.T) {
	t.Parallel()
	const src = `package P {
    calc def F {
        in f;
    }
    attribute def T;
    attribute y : T;
    action act {
        attribute x;
        assign x := F({ a defined by T; a });
        assign x := F({ doc /* d */ b defined by T; b });
        assign x := F({ c[1] defined by T; c });
        assign x := F({ in k; d defined by T; d });
        assign x := F({ attribute q = 1; e defined by T; e });
        assign x := F({ g defined by T = y; g });
        assign x := F({ p : T; p });
        assign x := F({ attribute r { in z : T; } 1 });
        assign x := F({ in n = y { in w : T; } n });
    }
}
`
	back := notationFromTheGraphAlone(t, "body_member_typing.sysml", src)
	wantFragments(t, back,
		"F({ a defined by T; a })",
		"F({ doc /* d */ b defined by T; b })",
		"F({ c[1] : T; c })",
		"F({ in k; d : T; d })",
		"F({ attribute q = 1; e : T; e })",
		"F({ g : T = y; g })",
		"F({ in p : T; p })",
		// A declaration's body takes no shorthand parameter, so its `in` member keeps `:`.
		"F({ attribute r { in z : T; } 1 })",
		"F({ in n = y { in w : T; } n })",
	)
}

func TestKerMLBodyMemberTypingRoundTripsWithoutSourceText(t *testing.T) {
	t.Parallel()
	const src = `package P {
    function F {
        in f;
    }
    classifier T;
    feature x = F({ a typed by T; a });
}
`
	wantFragments(t, notationFromTheGraphAlone(t, "body_member_typing.kerml", src), "F({ a typed by T; a })")
}
