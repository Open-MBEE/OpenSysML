package view

import (
	"slices"
	"strings"
	"testing"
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
