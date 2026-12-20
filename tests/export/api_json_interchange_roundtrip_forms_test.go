package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// interchangeRoundTrip writes src in the -interchange form, which records no spelling, reads the
// notation back and requires that notation to write the same document again, under either id form.
func interchangeRoundTrip(t *testing.T, src string) string {
	t.Helper()
	var notation string
	for name, options := range map[string]convert.Options{
		"qualified ids": {Interchange: true},
		"uuids":         {Interchange: true, ID: export.IDUUID},
	} {
		document, err := convert.ConvertWith("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: to the interchange form: %v", name, err)
		}
		back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: the notation read back does not convert: %v\n%s", name, err, back)
		}
		if !bytes.Equal(document, again) {
			t.Errorf("%s: the notation read back states a different model\n%s", name, back)
		}
		if notation != "" && notation != string(back) {
			t.Errorf("the id forms read back differently\n%s\n%s", notation, back)
		}
		notation = string(back)
	}
	return notation
}

// A connection, binding or allocation that declares nothing reads back from interchange after its
// verb, and ends that are chains or named references stay in the head.
func TestConnectorEndsReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    part def A { port p; port r; }
    connection def Link { end l; end r; }
    part def W {
        part a : A;
        part b : A;
        attribute x;
        attribute y;
        %MEMBER%
    }
}
`
	for _, row := range []struct{ name, member, want string }{
		{name: "connect", member: "connect a to b;"},
		{name: "connect qualified ends", member: "connect P::W::a to P::W::b;", want: "connect a to b;"},
		{name: "connect chains", member: "connect a.p to b.r;"},
		{name: "declared connection", member: "connection k connect a.r to b.p;"},
		{name: "n-ary connect", member: "connect (a, b, a.p);"},
		{name: "n-ary connect of chains", member: "connect (a.p, b.p, b.r);"},
		{name: "named ends", member: "connection k : Link connect l ::> a to r ::> b;"},
		{name: "bind", member: "bind x = y;"},
		{name: "declared binding", member: "binding n bind a.p = b.p;"},
		{name: "interface", member: "interface connect a.p to b.r;", want: "interface a.p to b.r;"},
		{name: "allocate", member: "allocate a to b;"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			back := interchangeRoundTrip(t, strings.ReplaceAll(model, "%MEMBER%", row.member))
			want := row.want
			if want == "" {
				want = row.member
			}
			if !strings.Contains(back, strings.TrimSuffix(want, ";")) {
				t.Errorf("the notation read back should state %q\n%s", want, back)
			}
		})
	}
}

// A message reads back from interchange as a `message`, its ends as the chains it names.
func TestMessageReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    item def Sig;
    part def A { port p; port r; }
    part def W {
        part a : A;
        part b : A;
        %MEMBER%
    }
}
`
	for _, row := range []struct{ member, want string }{
		// With no ends a message states nothing a flow does not: the two write one model.
		{member: "message m3;", want: "flow m3;"},
		{member: "message m4 : Sig;", want: "flow m4 : Sig;"},
		{member: "message m from a to b;"},
		{member: "message m from a.p to b.r;"},
		{member: "message m of Sig from a.p to b.r;"},
		{member: "message from a.p to b.r;"},
	} {
		t.Run(row.member, func(t *testing.T) {
			t.Parallel()
			back := interchangeRoundTrip(t, strings.ReplaceAll(model, "%MEMBER%", row.member))
			want := row.want
			if want == "" {
				want = row.member
			}
			if !strings.Contains(back, strings.TrimSuffix(want, ";")) {
				t.Errorf("the notation read back should state %q\n%s", want, back)
			}
		})
	}
}

// `first start;` written again starts a second chain of successions: read back from interchange,
// each `then` still follows the `first` it was written after.
func TestRepeatedFirstReadsBackInPlaceFromInterchange(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"start twice":  "first start; then action b; first start; then action c;",
		"member twice": "action a; first a; then action b; first a; then action c;",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			back := interchangeRoundTrip(t, "package P {\n    action def A {\n        "+body+"\n    }\n}\n")
			b, c := strings.Index(back, "action b"), strings.Index(back, "action c")
			second := strings.LastIndex(back, "first ")
			if b < 0 || c < 0 || !(b < second && second < c) {
				t.Errorf("the second `first` should stand between b and c\n%s", back)
			}
		})
	}
}

// A transition's effect and trigger read back from interchange, as do the same accepts written
// as action nodes.
func TestTransitionEffectsAndTriggersReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    attribute def Sig;
    part def Q { port q; }
    state def S {
        attribute x : ScalarValues::Integer;
        part peer : Q;
        action act;
        state a;
        state b;
        %STATE%
    }
    action def A {
        attribute x : ScalarValues::Integer;
        %ACTION%
    }
}
`
	for _, row := range []struct{ name, state, action, want string }{
		{name: "accept", state: "transition t first a accept Sig then b;"},
		{name: "guard and effect", state: "transition t first a accept Sig if x > 0 do action { } then b;", want: "if x > 0 do action then b;"},
		{name: "assign effect", state: "transition t first a do assign x := x + 1 then b;"},
		{name: "send effect", state: "transition t first a accept s : Sig do send s to peer then b;", want: "do send s to peer"},
		{name: "perform effect", state: "transition t first a do perform act then b;", want: "transition t first a do act then b;"},
		{name: "after trigger", state: "transition t first a accept after 5 [SI::s] then b;", want: "accept after 5"},
		{name: "when trigger", state: "transition t first a accept when x > 3 then b;"},
		{name: "at trigger", state: `transition t first a accept at Time::Iso8601DateTime("2026-01-01T00:00:00Z") then b;`},
		{name: "via", state: "transition t first a accept Sig via peer.q then b;", want: "accept Sig via"},
		{name: "after node", action: "accept after 5 [SI::s];", want: "accept after 5"},
		{name: "when node", action: "accept when x > 3;", want: "accept when x > 3"},
		{name: "named after node", action: "action w accept after 5 [SI::s];", want: "action w accept after 5"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			back := interchangeRoundTrip(t, strings.NewReplacer("%STATE%", row.state, "%ACTION%", row.action).Replace(model))
			want := row.want
			if want == "" {
				want = row.state + row.action
			}
			if !strings.Contains(back, want) {
				t.Errorf("the notation read back should state %q\n%s", want, back)
			}
		})
	}
}
