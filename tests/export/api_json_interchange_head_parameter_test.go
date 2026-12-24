package export_test

import (
	"strings"
	"testing"
)

// The payload, sender and receiver of a send and the payload and receiver of an accept are
// parameters its head writes. A graph that states no body flag reads them back in the head and
// braces only the members declared after them.
func TestSendAndAcceptHeadsReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    attribute def Sig;
    part def C;
    part rig { part controller : C; }
    action env {
        %MEMBER%
    }
}
`
	for _, row := range []struct{ name, member, want string }{
		{name: "send to a chain", member: "action a send new Sig() to rig.controller;", want: "action a send new Sig() to rig.controller;"},
		{name: "send to an element", member: "action a send new Sig() to rig;", want: "action a send new Sig() to rig;"},
		{name: "accept", member: "action a accept s : Sig;", want: "action a accept s : Sig;"},
		{name: "accept after", member: "action a accept after 1 [SI::s];", want: "action a accept after 1[SI::second];"},
		{name: "send with a body", member: "action a send new Sig() to rig { attribute k; }", want: "to rig {\n            attribute k;"},
		{name: "accept with a body", member: "action a accept s : Sig { attribute k; }", want: "accept s : Sig {\n            attribute k;"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			back := interchangeRoundTrip(t, strings.ReplaceAll(model, "%MEMBER%", row.member))
			if !strings.Contains(back, row.want) {
				t.Errorf("the notation read back lacks %q\n%s", row.want, back)
			}
		})
	}
}
