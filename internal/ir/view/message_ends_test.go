package view

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// drawnMessages are the messages of a rendering as `lifeline.event -> lifeline.event: label`.
func drawnMessages(rendering *Rendering) []string {
	participants, names := rendering.participants(), map[string]string{}
	for _, lifeline := range rendering.Roots {
		names[lifeline.ID] = lifeline.Name
		for _, proxy := range lifeline.Children {
			names[proxy.ID] = lifeline.Name + "." + proxy.Name
		}
	}
	var rows []string
	for _, edge := range rendering.Edges {
		if edge.Kind == EdgeMessage && participants[edge.From] != "" && participants[edge.To] != "" {
			rows = append(rows, names[edge.From]+" -> "+names[edge.To]+": "+edge.Label)
		}
	}
	return rows
}

// A message that names no events of its own runs between the events its lifelines hold of it
// (SysML v2.1 §7.9.5, §8.4.12.2), and one whose ends are not determined is reported.
func TestSequenceRenderingReadsMessageEndsGivenByEvents(t *testing.T) {
	tests := []struct {
		name, body string
		rows       []string
		notice     string
	}{
		{name: "event shorthand", body: `
			part client { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping of Ping;`,
			rows: []string{"client.ping.sourceEvent -> server.ping.targetEvent: ping of Ping"}},
		{name: "message without a payload", body: `
			part client { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping;`,
			rows: []string{"client.ping.sourceEvent -> server.ping.targetEvent: ping"}},
		{name: "named events", body: `
			part client { event occurrence sent references ping.sourceEvent; }
			part server { event occurrence got ::> ping.targetEvent; }
			message ping of Ping;`,
			rows: []string{"client.sent -> server.got: ping of Ping"}},
		{name: "source and target participants", body: `
			part client { event ping.source[1]; }
			part server { event ping.target[1]; }
			message ping of Ping;`,
			rows: []string{"client.ping.source -> server.ping.target: ping of Ping"}},
		{name: "successions order the messages", body: `
			part client { event ping.sourceEvent; then event pong.targetEvent; }
			part server { event ping.targetEvent; then event pong.sourceEvent; }
			message pong of Ping;
			message ping of Ping;`,
			rows: []string{"client.ping.sourceEvent -> server.ping.targetEvent: ping of Ping",
				"server.pong.sourceEvent -> client.pong.targetEvent: pong of Ping"}},
		{name: "event of the lifeline's definition", body: `
			part def Client { event ping.sourceEvent; }
			part client : Client;
			part server { part inner { event ping.targetEvent; } }
			message ping of Ping;`,
			rows: []string{"client.ping.sourceEvent -> server.ping.targetEvent: ping of Ping"}},
		{name: "parameters of the message's body", body: `
			part client { event occurrence sent; }
			part server { event occurrence got; }
			message ping of Ping { in :>> sourceEvent references client.sent; in :>> targetEvent = server.got; }`,
			rows: []string{"client.sent -> server.got: ping of Ping"}},
		{name: "ends of the subsetted message", body: `
			part client { event occurrence sent; }
			part server { event occurrence got; }
			message ping of Ping from client.sent to server.got;
			message again :> ping;`,
			rows: []string{"client.sent -> server.got: ping of Ping", "client.sent -> server.got: again"}},
		{name: "its own ends come first", body: `
			part client { event occurrence sent; }
			part server { event occurrence got; }
			part other { event ping.sourceEvent; }
			message ping of Ping from client.sent to server.got;`,
			rows: []string{"client.sent -> server.got: ping of Ping"}},
		{name: "one end only", body: `
			part client { event ping.sourceEvent; }
			part server;
			message ping of Ping;`,
			notice: "message ping states no target; no message is drawn"},
		{name: "no end", body: `
			part client;
			part server;
			message ping;`,
			notice: "message ping states no source and target; no message is drawn"},
		{name: "one end on two lifelines", body: `
			part client { event ping.sourceEvent; }
			part other { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping of Ping;`,
			notice: "message ping has its source event on more than one lifeline (client, other); no message is drawn"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				occurrence def Seq {`+tt.body+`
				}
				view v : SequenceView { expose Seq; }
			}`)
			if got := drawnMessages(rendering); !slices.Equal(got, tt.rows) {
				t.Errorf("messages = %q, want %q (notices %q)", got, tt.rows, rendering.Notices)
			}
			if tt.notice == "" && len(rendering.Notices) > 0 || tt.notice != "" && !slices.Contains(rendering.Notices, tt.notice) {
				t.Errorf("notices = %q, want %q", rendering.Notices, tt.notice)
			}
		})
	}
}

// A message redefining an inherited one keeps its events, on the lifelines redefining the inherited ones.
func TestSequenceRenderingReadsRedefinedMessageEnds(t *testing.T) {
	rendering := renderSource(t, "P::v", `package P {
		private import StandardViewDefinitions::*;
		item def Ping;
		occurrence def Base {
			part client { event occurrence sent; }
			part server { event occurrence got; }
			message ping of Ping from client.sent to server.got;
		}
		occurrence def Derived :> Base {
			part :>> client;
			part :>> server;
			message pinged :>> ping;
		}
		view v : SequenceView { expose Derived; }
	}`)
	if got, want := drawnMessages(rendering), []string{"client.sent -> server.got: pinged"}; !slices.Equal(got, want) {
		t.Errorf("messages = %q, want %q (notices %q)", got, want, rendering.Notices)
	}
}

// An end named through a nested feature is on the lifeline redefining the outermost one, which holds the
// event itself or the one redefining it.
func TestSequenceRenderingReadsRedefinedMessageEndsOfNestedFeatures(t *testing.T) {
	tests := []struct{ name, client, row string }{
		{"inherited event", `part :>> client;`, "client.sent -> server.got: pinged"},
		{"redefined event", `part :>> client { part :>> inner { event occurrence dispatched :>> sent; } }`,
			"client.dispatched -> server.got: pinged"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				occurrence def Base {
					part client { part inner { event occurrence sent; } }
					part server { event occurrence got; }
					message ping of Ping from client.inner.sent to server.got;
				}
				occurrence def Derived :> Base {
					`+tt.client+`
					part :>> server;
					message pinged :>> ping;
				}
				view v : SequenceView { expose Derived; }
			}`)
			if got, want := drawnMessages(rendering), []string{tt.row}; !slices.Equal(got, want) {
				t.Errorf("messages = %q, want %q (notices %q)", got, want, rendering.Notices)
			}
		})
	}
}

// An interconnection draws the same messages between the events the parts hold (§8.2.3.16 message).
func TestInterconnectionRenderingReadsMessageEndsGivenByEvents(t *testing.T) {
	const events = `
		part def Sys {
			part client { event occurrence sent references ping.sourceEvent; }
			part server { event occurrence got references ping.targetEvent; }
			message ping of Ping;
		}`
	tests := []struct {
		name, body, label string
		notices           int
	}{
		{name: "events", body: events, label: "of Ping"},
		{name: "one end in the message's body", label: "of Ping", body: `
		part def Sys {
			part client { event occurrence sent; }
			part server { event occurrence got references ping.targetEvent; }
			message ping of Ping { in :>> sourceEvent = client.sent; }
		}`},
		{name: "redefined message", label: "pinged", body: strings.Replace(events, "Sys", "Base", 1) + `
		part def Sys :> Base { part :>> client; part :>> server; message pinged :>> ping; }`},
		{name: "ends of the redefined message", label: "pinged", body: `
		part def Base {
			part client { event occurrence sent; }
			part server { event occurrence got; }
			message ping of Ping from client.sent to server.got;
		}
		part def Sys :> Base { part :>> client; part :>> server; message pinged :>> ping; }`},
		{name: "message nested beside the parts holding its events", label: "of Ping", body: `
		part def Sys {
			part client { event inner.ping.sourceEvent; }
			part server { event inner.ping.targetEvent; }
			part inner { message ping of Ping; }
		}`},
		{name: "message nested with one of its events", label: "of Ping", body: `
		part def Sys {
			part sub { event occurrence sent references ping.sourceEvent; message ping of Ping; }
			part server { event occurrence got references sub.ping.targetEvent; }
		}`},
		{name: "end named by an alias of the message's body", label: "of Ping", body: `
		part def Sys {
			part client { event occurrence sent; }
			part server { event occurrence got; }
			part d { event occurrence got; }
			message ping of Ping {
				alias d for server;
				in event occurrence :>> sourceEvent = client.sent;
				in event occurrence :>> targetEvent = d.got;
			}
		}`},
		{name: "one end only", body: strings.Replace(events, " references ping.targetEvent", "", 1), notices: 1},
		{name: "no end and no payload", body: `
		part def Sys { part client; part server; message ping; }`, notices: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;`+tt.body+`
				view v : InterconnectionView { expose Sys; }
			}`)
			if len(rendering.Notices) != tt.notices {
				t.Errorf("notices = %q, want %d", rendering.Notices, tt.notices)
			}
			if tt.label == "" {
				if len(rendering.Edges) != 0 {
					t.Errorf("edges = %+v, want none", rendering.Edges)
				}
				return
			}
			if len(rendering.Edges) != 1 {
				t.Fatalf("edges = %+v, want the one message (notices %q)", rendering.Edges, rendering.Notices)
			}
			parts, edge := rendering.Roots[0].Children, rendering.Edges[0]
			if edge.From != parts[0].Children[0].ID || edge.To != parts[1].Children[0].ID || edge.Label != tt.label {
				t.Errorf("message %q runs %s -> %s, want %q from sent to got", edge.Label, edge.From, edge.To, tt.label)
			}
		})
	}
}

// An event names the message of one part (`s1.ping.targetEvent`), not that of another part of the same type.
func TestInterconnectionRenderingReadsMessageEndsPerPart(t *testing.T) {
	tests := []struct {
		name, events string
		ends         []int
		notices      int
	}{
		{"an event for each", `event s1.ping.targetEvent; event s2.ping.targetEvent;`, []int{0, 1}, 0},
		{"an event for one", `event s1.ping.targetEvent;`, []int{0}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				part def Sub { event occurrence sent references ping.sourceEvent; message ping of Ping; }
				part def Sys { part s1 : Sub; part s2 : Sub; part server { `+tt.events+` } }
				view v : InterconnectionView { expose Sys; }
			}`)
			parts := rendering.Roots[0].Children
			var want, got [][2]string
			for _, i := range tt.ends {
				want = append(want, [2]string{parts[i].Children[0].ID, parts[2].Children[i].ID})
			}
			for _, edge := range rendering.Edges {
				got = append(got, [2]string{edge.From, edge.To})
			}
			if !slices.Equal(got, want) || len(rendering.Notices) != tt.notices {
				t.Errorf("edges = %v, want %v; notices = %q, want %d", got, want, rendering.Notices, tt.notices)
			}
		})
	}
}

// A message names the lifeline it is on (`client.inner.sent`): another one redefining it does not take the message.
func TestSequenceRenderingKeepsAMessageOnTheLifelineItNames(t *testing.T) {
	rendering := renderSource(t, "P::v", `package P {
		private import StandardViewDefinitions::*;
		item def Ping;
		part def Inner { event occurrence sent; }
		part def Client { part inner : Inner; }
		occurrence def Base {
			part client : Client;
			part server { event occurrence got; }
			message ping of Ping from client.inner.sent to server.got;
		}
		occurrence def Derived :> Base { part backup :>> client; }
		view v : SequenceView { expose Base::*; expose Derived::backup; }
	}`)
	if got, want := drawnMessages(rendering), []string{"P::Base::client -> got: ping of Ping"}; !slices.Equal(got, want) {
		t.Errorf("messages = %q, want %q (notices %q)", got, want, rendering.Notices)
	}
}

// An event names the message of the part its chain leads to, whether or not that part is shown.
func TestInterconnectionRenderingReadsMessageEndsThroughTheChain(t *testing.T) {
	const noEdge = "message P::Sub::ping joins fewer than two features; no edge is drawn"
	tests := []struct {
		name, body, exposed string
		edges               int
		notices             []string
	}{
		{"chain through a part not shown", `
			part def Mid { part s1 : Sub; }
			part def Sys { part m1 : Mid; part m2 : Mid; part server { event m2.s1.ping.targetEvent; } }`,
			`expose Sys::m1::s1; expose Sys::server;`, 0, []string{noEdge}},
		{"chain through the owner of the part shown", `
			part def Sys {
				part a { part sub { event occurrence sent references ping.sourceEvent; message ping of Ping; } }
				part server { event a.sub.ping.targetEvent; }
			}`, `expose Sys::a::sub; expose Sys::server;`, 1, nil},
		{"part holding another of its own supertype", `
			part def Mid { part s1 : Sub; part server { event s1.ping.targetEvent; } }
			part def Sys :> Mid { part m : Mid; }`, `expose Sys;`, 2, nil},
		{"part referencing the one holding the message", `
			part base { part a { event ping.sourceEvent; } part b { event ping.targetEvent; } message ping of Ping; }
			part def Sys { part s references base; }`, `expose Sys;`, 1, nil},
		{"private part", `
			part def Mid { private part s1 : Sub; part server { event s1.ping.targetEvent; } }
			part def Sys { part m : Mid; }`, `expose Sys;`, 1, nil},
		{"message subsetting one declared outside", `
			message ping of Ping;
			part def Sys { part a { event ping.sourceEvent; } part b { event ping.targetEvent; } message m2 :> ping; }`,
			`expose Sys;`, 1, nil},
		{"message subsetting another part's", `
			part def Sys { part s1 : Sub; part server { event s1.ping.targetEvent; } message m2 :> s1.ping; }`,
			`expose Sys;`, 2, nil},
		{"message subsetting another part's beside its own", `
			part def Sys :> Sub { part a { event ping.targetEvent; } part s1 : Sub; message m2 :> s1.ping; }`,
			`expose Sys;`, 1, []string{noEdge, "message P::Sys::m2 joins fewer than two features; no edge is drawn"}},
		{"message subsetting that of an alike part", `
			part def Sys {
				part s1 : Sub;
				part s2 : Sub;
				part server { event s2.ping.targetEvent; }
				message m2 :> s1.ping;
			}`, `expose Sys;`, 1, []string{noEdge, "message P::Sys::m2 joins fewer than two features; no edge is drawn"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				part def Sub { event occurrence sent references ping.sourceEvent; message ping of Ping; }
				`+tt.body+`
				view v : InterconnectionView { `+tt.exposed+` }
			}`)
			if len(rendering.Edges) != tt.edges || !slices.Equal(rendering.Notices, tt.notices) {
				t.Errorf("edges = %v, want %d; notices = %q, want %q", rendering.Edges, tt.edges, rendering.Notices, tt.notices)
			}
		})
	}
}

// An event naming the message of another occurrence (`other.ping.targetEvent`) gives this one's no end.
func TestSequenceRenderingReadsOnlyEventsOfItsOwnMessage(t *testing.T) {
	const seen = `part c { event occurrence seen references other.ping.targetEvent; }`
	tests := []struct {
		name, body, exposed string
		rows, notices       []string
	}{
		{"other occurrence alone", seen, "I", nil, []string{"message ping states no target; no message is drawn"}},
		{"beside its own", `part b { event occurrence got references ping.targetEvent; } ` + seen, "I",
			[]string{"a.sent -> b.got: ping of Ping"}, nil},
		{"named through its owner", `part b { event occurrence got references i.ping.targetEvent; }`, "O::i",
			[]string{"a.sent -> b.got: ping of Ping"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			interaction := `{
				part a { event occurrence sent references ping.sourceEvent; }
				` + tt.body + `
				message ping of Ping;
				ref occurrence other : I;
			}`
			declared := `occurrence def I ` + interaction
			if tt.exposed == "O::i" {
				declared = `occurrence def I; occurrence def O { occurrence i ` + interaction + ` }`
			}
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				`+declared+`
				view v : SequenceView { expose `+tt.exposed+`; }
			}`)
			if got := drawnMessages(rendering); !slices.Equal(got, tt.rows) || !slices.Equal(rendering.Notices, tt.notices) {
				t.Errorf("messages = %q, want %q; notices = %q, want %q", got, tt.rows, rendering.Notices, tt.notices)
			}
		})
	}
}

// A message subsetting another occurrence's (`:> i.ping`) takes its ends from the events naming that one.
func TestSequenceRenderingReadsEventsOfASubsettedMessage(t *testing.T) {
	tests := []struct {
		name, exposed, body string
		rows, notices       []string
	}{
		{"named by the same chain", "Sys", `occurrence i : I; occurrence j : I; message m :> i.ping;
			part a { event occurrence sent references i.ping.sourceEvent; }
			part b { event occurrence got references i.ping.targetEvent; }`, []string{"a.sent -> b.got: m"}, nil},
		{"named through an alike occurrence", "Sys", `occurrence i : I; occurrence j : I; message m :> i.ping;
			part a { event occurrence sent references i.ping.sourceEvent; }
			part b { event occurrence got references j.ping.targetEvent; }`,
			nil, []string{"message m states no target; no message is drawn"}},
		{"beside its own", "Sys::own", `occurrence own :> I {
				part a { event occurrence sent references ping.sourceEvent; }
				part b { event occurrence got references ping.targetEvent; }
				occurrence i : I;
				message m :> i.ping;
			}`, nil, []string{"message m states no source and target; no message is drawn"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				occurrence def I { message ping of Ping; }
				occurrence def Sys { `+tt.body+` }
				view v : SequenceView { expose `+tt.exposed+`; }
			}`)
			if got := drawnMessages(rendering); !slices.Equal(got, tt.rows) || !slices.Equal(rendering.Notices, tt.notices) {
				t.Errorf("messages = %q, want %q; notices = %q, want %q", got, tt.rows, rendering.Notices, tt.notices)
			}
		})
	}
}

// The events a lifeline holds by its own type name that lifeline's message, not the one drawn.
func TestSequenceRenderingLeavesOutEventsOfALifelinesOwnMessage(t *testing.T) {
	const target = `part b { event occurrence got references ping.targetEvent; }`
	tests := []struct {
		name, base, derived string
		rows, notices       []string
	}{
		{"beside the message's own", `part a { event occurrence sent references ping.sourceEvent; } ` + target,
			`part :>> a; part :>> b;`, []string{"a.sent -> b.got: pinged"}, nil},
		{"alone", target, `part a { event occurrence sent references pinged.sourceEvent; }`,
			nil, []string{"message pinged states no target; no message is drawn"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				occurrence def Base { `+tt.base+` message ping of Ping; }
				occurrence def Derived :> Base { `+tt.derived+` message pinged :>> ping; ref occurrence other : Base; }
				view v : SequenceView { expose Derived; }
			}`)
			if got := drawnMessages(rendering); !slices.Equal(got, tt.rows) || !slices.Equal(rendering.Notices, tt.notices) {
				t.Errorf("messages = %q, want %q; notices = %q, want %q", got, tt.rows, rendering.Notices, tt.notices)
			}
		})
	}
}

// A message subsetting another occurrence's takes the ends that one states there, not on the alike occurrences.
func TestRenderingReadsStatedEndsOfASubsettedMessageInItsOccurrence(t *testing.T) {
	const model = `package P {
		private import StandardViewDefinitions::*;
		item def Ping;
		occurrence def I {
			part a { event occurrence sent; }
			part b { event occurrence got; }
			message ping of Ping from a.sent to b.got;
		}
		occurrence def Sys :> I { part :>> a; part :>> b; occurrence i : I; occurrence j : I; message m :> j.ping; }
		view sequence : SequenceView { expose Sys; }
		view interconnection : InterconnectionView { expose Sys::m; expose Sys::i; }
		view both : InterconnectionView { expose Sys::m; expose Sys::i; expose Sys::j; }
	}`
	if got, want := drawnMessages(renderSource(t, "P::sequence", model)), []string{"j -> j: m"}; !slices.Equal(got, want) {
		t.Errorf("sequence messages = %q, want %q", got, want)
	}
	for view, roots := range map[string][]int{"P::interconnection": {0}, "P::both": {0, 1, 1}} {
		rendering := renderSource(t, view, model)
		var got, want []string
		for _, edge := range rendering.Edges {
			got = append(got, edge.From+" "+edge.To)
		}
		for _, i := range roots {
			parts := rendering.Roots[i].Children
			want = append(want, parts[0].Children[0].ID+" "+parts[1].Children[0].ID)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s edges = %q, want %q (notices %q)", view, got, want, rendering.Notices)
		}
	}
}

// A message subsetting another part's is drawn on that part's events, also where its own part holds alike ones.
func TestInterconnectionRenderingDrawsASubsettedMessageOnThePartItNames(t *testing.T) {
	rendering := renderSource(t, "P::v", `package P {
		private import StandardViewDefinitions::*;
		item def Ping;
		part def I {
			part a { event occurrence sent references ping.sourceEvent; }
			part b { event occurrence got references ping.targetEvent; }
			message ping of Ping;
		}
		part def Sys :> I { part :>> a; part :>> b; part j : I; message m :> j.ping; }
		view v : InterconnectionView { expose Sys; }
	}`)
	at := func(name string) *Node {
		for _, node := range rendering.Roots[0].Children {
			if node.Name == name {
				return node
			}
		}
		t.Fatalf("no node %s", name)
		return nil
	}
	j := at("j").Children
	want := map[[2]string]int{
		{at("a").Children[0].ID, at("b").Children[0].ID}: 1,
		{j[0].Children[0].ID, j[1].Children[0].ID}:       2,
	}
	got := map[[2]string]int{}
	for _, edge := range rendering.Edges {
		got[[2]string{edge.From, edge.To}]++
	}
	if !maps.Equal(got, want) {
		t.Errorf("edges = %v, want %v (notices %q)", got, want, rendering.Notices)
	}
}

// The ends a subsetted message states are read where its occurrence holds them, outside it where they are external.
func TestSequenceRenderingPlacesStatedEndsOfASubsettedMessage(t *testing.T) {
	const external = `part x { event occurrence sent; } part y { event occurrence got; }
		occurrence def I { message ping of Ping from x.sent to y.got; }
		occurrence def Sys { occurrence i : I; message m :> i.ping; }`
	tests := []struct {
		name, body, exposed string
		rows, notices       []string
	}{
		{"external", external, `expose Sys; expose x; expose y;`, []string{"sent -> got: m"}, nil},
		{"external and not shown", external, `expose Sys;`, nil, []string{
			"message m attaches to x.sent, which is on no lifeline the rendering shows; no message is drawn"}},
		{"one external", `part x { event occurrence sent; }
			occurrence def I { part b { event occurrence got; } message ping of Ping from x.sent to b.got; }
			occurrence def Sys { occurrence i : I; message m :> i.ping; }`,
			`expose Sys; expose x;`, []string{"sent -> i: m"}, nil},
		{"held further out than the message", `occurrence def K {
				part x { event occurrence sent; }
				part y { event occurrence got; }
				occurrence i { message ping of Ping { in :>> sourceEvent = x.sent; in :>> targetEvent = y.got; } }
			}
			occurrence def Sys :> K { part :>> x; part :>> y; occurrence k : K; message m :> k.i.ping; }`,
			`expose Sys;`, []string{"k -> k: m"}, nil},
		{"held by one of two alike occurrences", `occurrence def K {
				part x { event occurrence sent; }
				part y { event occurrence got; }
				occurrence i { message ping of Ping { in :>> sourceEvent = x.sent; in :>> targetEvent = y.got; } }
			}
			occurrence def Sys { occurrence k1 : K; occurrence k2 : K; message m :> k2.i.ping; message n from k2.x.sent to k2.y.got; }`,
			`expose Sys;`, []string{"k2 -> k2: m", "k2 -> k2: n"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				`+tt.body+`
				view v : SequenceView { `+tt.exposed+` }
			}`)
			if got := drawnMessages(rendering); !slices.Equal(got, tt.rows) || !slices.Equal(rendering.Notices, tt.notices) {
				t.Errorf("messages = %q, want %q; notices = %q, want %q", got, tt.rows, rendering.Notices, tt.notices)
			}
		})
	}
}

// An end a message states stays with the occurrence holding it, also where that one's parts are not drawn.
func TestInterconnectionRenderingKeepsStatedEndsInTheirOccurrence(t *testing.T) {
	tests := []struct{ name, model, from, to string }{
		{"below the depth bound", `
			part def I {
				part a { event occurrence sent; }
				part b { event occurrence got; }
				message ping of Ping from a.sent to b.got;
			}
			part def K { part i : I; }
			part def Sys { part k : K; part j : I; message m :> k.i.ping; }
			view v : InterconnectionView { attribute depth = 2; expose Sys; }`, "k.i", "k.i"},
		{"held further out than the message", `
			part def K {
				part x { event occurrence sent; }
				part y { event occurrence got; }
				part i { message ping of Ping { in :>> sourceEvent = x.sent; in :>> targetEvent = y.got; } }
			}
			part def Sys { part k1 : K; part k2 : K; message m :> k2.i.ping; }
			view v : InterconnectionView { expose Sys; }`, "k2.x.sent", "k2.y.got"},
		{"external", `
			part def I { message ping of Ping from o.x.sent to o.y.got; }
			part o { part x { event occurrence sent; } part y { event occurrence got; } }
			part def Sys { part i : I; message m :> i.ping; }
			view v : InterconnectionView { expose o; expose Sys; }`, "x.sent", "y.got"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;`+tt.model+`
			}`)
			names := map[string]string{}
			var walk func(prefix string, nodes []*Node)
			walk = func(prefix string, nodes []*Node) {
				for _, node := range nodes {
					names[node.ID] = prefix + node.Name
					walk(prefix+node.Name+".", node.Children)
				}
			}
			walk("", rendering.Roots[0].Children)
			var got []string
			for _, edge := range rendering.Edges {
				if edge.Label == "m" {
					got = append(got, names[edge.From]+" "+names[edge.To])
				}
			}
			if want := []string{tt.from + " " + tt.to}; !slices.Equal(got, want) {
				t.Errorf("edges of m = %q, want %q (notices %q)", got, want, rendering.Notices)
			}
		})
	}
}

// The parameter a clause of a message's body names is that event, whatever its position.
func TestRenderingReadsTheMessageEventAClauseNames(t *testing.T) {
	tests := []struct{ name, body, row string }{
		{"target alone", `in :>> targetEvent = c.got2;`, "a.sent -> c.got2: pinged"},
		{"target alone by reference", `in :>> targetEvent references c.got2;`, "a.sent -> c.got2: pinged"},
		{"source alone", `in :>> sourceEvent = c.sent2;`, "c.sent2 -> b.got: pinged"},
		{"target first", `in :>> targetEvent = c.got2; in :>> sourceEvent = c.sent2;`, "c.sent2 -> c.got2: pinged"},
		{"position alone", `in other = c.sent2;`, "c.sent2 -> b.got: pinged"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				occurrence def Base {
					part a { event occurrence sent; }
					part b { event occurrence got; }
					message ping of Ping from a.sent to b.got;
				}
				occurrence def Derived :> Base {
					part :>> a;
					part :>> b;
					part c { event occurrence sent2; event occurrence got2; }
					message pinged :>> ping { ` + tt.body + ` }
				}
				view v : SequenceView { expose Derived; }
				view w : InterconnectionView { expose Derived; }
			}`
			if got := drawnMessages(renderSource(t, "P::v", model)); !slices.Equal(got, []string{tt.row}) {
				t.Errorf("messages = %q, want %q", got, tt.row)
			}
			rendering := renderSource(t, "P::w", model)
			names := map[string]string{}
			for _, part := range rendering.Roots[0].Children {
				for _, event := range part.Children {
					names[event.ID] = part.Name + "." + event.Name
				}
			}
			var got []string
			for _, edge := range rendering.Edges {
				got = append(got, names[edge.From]+" -> "+names[edge.To]+": pinged")
			}
			if !slices.Equal(got, []string{tt.row}) {
				t.Errorf("edges = %q, want %q", got, tt.row)
			}
		})
	}
}

// Placing the ends of many messages costs an interconnection little next to drawing its parts.
func TestInterconnectionRenderingPlacesManyMessageEndsOnce(t *testing.T) {
	render := func(message string) (time.Duration, int) {
		model := `package P {
			private import StandardViewDefinitions::*;
			item def Ping;
			part def Leaf {
				part a { event occurrence sent references ping.sourceEvent; }
				part b { event occurrence got references ping.targetEvent; }
				message ping of Ping ` + message + `;
			}
			part def Mid { ` + alikeParts("Leaf") + ` }
			part def Top { ` + alikeParts("Mid") + ` }
			part def Sys { ` + alikeParts("Top") + ` }
			view v : InterconnectionView { expose Sys; }
		}`
		start := time.Now()
		rendering := renderSource(t, "P::v", model)
		return time.Since(start), len(rendering.Edges)
	}
	stated, want := render("from a.sent to b.got")
	given, edges := render("")
	if edges != want || edges != 729 {
		t.Fatalf("edges = %d given by events, %d stated, want 729 of each", edges, want)
	}
	if limit := 5*stated + time.Second; given > limit {
		t.Errorf("messages with ends given by events took %v, over %v; with stated ends %v", given, limit, stated)
	}
}

// alikeParts declares nine parts of def.
func alikeParts(def string) string {
	var out strings.Builder
	for i := range 9 {
		fmt.Fprintf(&out, "part p%d : %s; ", i, def)
	}
	return out.String()
}

// A part an end names itself comes before one that redefines it, whichever the view exposes first.
func TestInterconnectionRenderingKeepsAMessageOnThePartItNames(t *testing.T) {
	tests := []struct{ name, model, from string }{
		{"stated end", `
			occurrence def Base {
				part client { event occurrence sent; }
				part server { event occurrence got; }
				message ping of Ping from client.sent to server.got;
			}
			occurrence def Derived :> Base { part backup :>> client; message pinged :>> ping; }
			view v : InterconnectionView {
				expose Derived::backup; expose Base::client; expose Base::server; expose Derived::pinged;
			}`, "P::Base::client"},
		{"event", `
			part def Sub { event occurrence sent references ping.sourceEvent; message ping of Ping; }
			part def Base { part s1 : Sub; part server { event occurrence got references s1.ping.targetEvent; } }
			part def Derived :> Base { part s2 :>> s1; }
			view v : InterconnectionView { expose Derived::s2; expose Base::s1; expose Base::server; }`, "P::Base::s1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;`+tt.model+`
			}`)
			in := map[string]string{}
			for _, part := range rendering.Roots {
				for _, event := range part.Children {
					in[event.ID] = part.Name
				}
			}
			if len(rendering.Edges) != 1 || in[rendering.Edges[0].From] != tt.from || in[rendering.Edges[0].To] != "P::Base::server" {
				t.Errorf("edges = %+v on %v, want one from %s to server", rendering.Edges, in, tt.from)
			}
		})
	}
}

// An event stays on the part that owns it where that is shown, not on one that has it by redefining or subsetting
// the part, whichever the view exposes first.
func TestSequenceRenderingKeepsAnEventOnThePartOwningIt(t *testing.T) {
	const from = "event occurrence sent references ping.sourceEvent;"
	base := func(client string) string {
		return `
			occurrence def Base {
				` + client + `
				part server { event occurrence got references ping.targetEvent; }
				message ping of Ping;
			}
			occurrence def Derived :> Base { part backup :>> client; part standby :>> server; }
			occurrence def Further :> Derived { part spare :>> backup; }
			occurrence def Sub :> Base { part sub :> client; }`
	}
	owned := base("part client { " + from + " }")
	typed := base("part def Client { " + from + " } part client : Client;")
	const drawn, inherited = "client.sent -> server.got: ping of Ping", "P::Derived::backup.sent -> P::Derived::standby.got: ping of Ping"
	tests := []struct{ name, model, expose, want string }{
		{"redefined, exposed last", owned, "expose Derived::backup; expose Base;", drawn},
		{"redefined, exposed first", owned, "expose Base; expose Derived::backup;", drawn},
		{"subsetted, exposed last", owned, "expose Sub::sub; expose Base;", drawn},
		{"subsetted, exposed first", owned, "expose Base; expose Sub::sub;", drawn},
		{"redefined twice", owned, "expose Further::spare; expose Derived::backup; expose Base;", drawn},
		{"redefined and subsetted", owned, "expose Derived::backup; expose Sub::sub; expose Base;", drawn},
		{"typed by the definition owning it", typed, "expose Base;", drawn},
		{"typed and redefined", typed, "expose Derived::backup; expose Base;", drawn},
		{"owner not shown", owned, "expose Derived::backup; expose Derived::standby; expose Base::ping;", inherited},
		{"a second event of the subsetting part", base("part client { " + from + " } part other :> client { event occurrence again references ping.sourceEvent; }"),
			"expose Base;", "message ping has its source event on more than one lifeline (client, other); no message is drawn"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;`+tt.model+`
				view v : SequenceView { `+tt.expose+` }
			}`)
			got := drawnMessages(rendering)
			if len(got) == 0 {
				got = rendering.Notices
			}
			if want := []string{tt.want}; !slices.Equal(got, want) {
				t.Errorf("messages or notices = %q, want %q", got, want)
			}
		})
	}
}

// A message redefining another is on the parts the other one names where a sequence shows them, its ends stated or
// given by events alike; an interconnection draws it between the parts of the occurrence holding it.
func TestRenderingPlacesARedefiningMessage(t *testing.T) {
	for name, base := range map[string]string{
		"events": `
			part client { event occurrence sent references ping.sourceEvent; }
			part server { event occurrence got references ping.targetEvent; }
			message ping of Ping;`,
		"stated ends": `
			part client { event occurrence sent; }
			part server { event occurrence got; }
			message ping of Ping from client.sent to server.got;`,
	} {
		t.Run(name, func(t *testing.T) {
			src := `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				occurrence def Base {` + base + `
				}
				occurrence def Derived :> Base { part backup :>> client; message p2 :>> ping; }
				view b : SequenceView { expose Derived; expose Base; }
				view c : InterconnectionView { expose Derived; expose Base; }
			}`
			sequence := renderSource(t, "P::b", src)
			want := []string{"client.sent -> server.got: ping of Ping", "client.sent -> server.got: p2"}
			if got := drawnMessages(sequence); !slices.Equal(got, want) {
				t.Errorf("messages = %q, want %q (notices %q)", got, want, sequence.Notices)
			}
			rendering, in := renderSource(t, "P::c", src), map[string]string{}
			for _, root := range rendering.Roots {
				for _, part := range root.Children {
					for _, event := range part.Children {
						in[event.ID] = root.Name + " " + part.Name
					}
				}
			}
			var got []string
			for _, edge := range rendering.Edges {
				got = append(got, in[edge.From]+" -> "+in[edge.To]+": "+edge.Label)
			}
			want = []string{"P::Derived backup -> P::Derived server: p2", "P::Base client -> P::Base server: of Ping"}
			if !slices.Equal(got, want) {
				t.Errorf("edges = %q, want %q", got, want)
			}
		})
	}
}
