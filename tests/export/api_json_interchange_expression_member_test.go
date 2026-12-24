package export_test

import (
	"strings"
	"testing"
)

// The Membership an expression owns names the element the expression is about: a body's
// parameter read in the body, the type a constructor instantiates, the element a metadata
// access reads. Each reads back from interchange, which records no spelling.
func TestExpressionMembersReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    private import ControlFunctions::*;
    attribute def Ping { attribute strength : ScalarValues::Real; }
    part def Component { attribute rate : ScalarValues::Real; }
    part camera;
    part def W {
        part parts : Component[*];
        %MEMBER%
    }
}
`
	for _, row := range []struct{ name, member, want string }{
		{name: "body parameter", member: "attribute doubled = collect(parts.rate, { in r : ScalarValues::Real; r * 2 });", want: "r * 2"},
		{name: "body parameter chained", member: "attribute any = exists(parts, { in p : Component; p.rate > 1 });", want: "p.rate > 1"},
		{name: "constructor", member: "attribute ping = new Ping(3.0);", want: "new Ping(3.0)"},
		{name: "metadata access", member: "attribute annotations [*] = camera.metadata;", want: "camera.metadata"},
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
