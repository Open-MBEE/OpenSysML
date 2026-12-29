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

// An interconnection draws the same message between the events the parts hold (§8.2.3.16 message).
func TestInterconnectionRenderingReadsMessageEndsGivenByEvents(t *testing.T) {
	const model = `package P {
		private import StandardViewDefinitions::*;
		item def Ping;
		part def Sys {
			part client { event occurrence sent references ping.sourceEvent; }
			part server { event occurrence got references ping.targetEvent; }
			message ping of Ping;
		}
		view v : InterconnectionView { expose Sys; }
	}`
	rendering := renderSource(t, "P::v", model)
	if len(rendering.Edges) != 1 || len(rendering.Notices) != 0 {
		t.Fatalf("edges = %+v, notices = %q, want the one message", rendering.Edges, rendering.Notices)
	}
	parts := rendering.Roots[0].Children
	if edge := rendering.Edges[0]; edge.From != parts[0].Children[0].ID || edge.To != parts[1].Children[0].ID {
		t.Errorf("message runs %s -> %s, want sent -> got", edge.From, edge.To)
	}
	rendering = renderSource(t, "P::v", strings.Replace(model, " references ping.targetEvent", "", 1))
	if len(rendering.Edges) != 0 || len(rendering.Notices) != 1 {
		t.Errorf("edges = %+v, notices = %q, want the message with one end reported", rendering.Edges, rendering.Notices)
	}
}
