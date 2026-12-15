package export_test

import "testing"

// An accept node's own declaration is written ahead of `accept`; after the
// payload it would read back as the payload's typing.
func TestAcceptNodeDeclarationRoundTripsWithoutSourceText(t *testing.T) {
	t.Parallel()
	const src = `package P {
    attribute def Sig;
    port def Pt;
    action def T;
    action def Base {
        action base;
        action base2;
    }
    action def A :> Base {
        port pt : Pt;
        action n1 : T accept sig : Sig;
        action n2 : T[1] accept Sig;
        action n3[1] accept sig : Sig;
        action n4[2] ordered accept sig : Sig;
        action n5 :> base accept sig : Sig;
        action n6 :>> base2 accept sig : Sig;
        action : T accept sig : Sig;
        action n7 : T :> base accept sig : Sig via pt;
        action <s1> accept sig : Sig;
        action <s2> : T accept sig : Sig;
    }
}
`
	back := notationFromTheGraphAlone(t, "accept_node.sysml", src)
	wantFragments(t, back,
		"action n1 : T accept sig : Sig;",
		"action n2 : T[1] accept : Sig;",
		"action n3[1] accept sig : Sig;",
		"action n4[2] ordered accept sig : Sig;",
		"action n5 subsets base accept sig : Sig;",
		"action n6 redefines base2 accept sig : Sig;",
		"action : T accept sig : Sig;",
		"action n7 : T subsets base accept sig : Sig via pt;",
		"action <s1> accept sig : Sig;",
		"action <s2> : T accept sig : Sig;",
	)
}
