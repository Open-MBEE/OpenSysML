package view

import (
	"slices"
	"testing"
)

// An occurrence declaring no lifeline and no message of its own has the ones it inherits (KerML 7.3.2.3): a
// sequence view of it draws the interaction of the definition it specializes or is typed by.
func TestSequenceRenderingReadsAnInteractionOnlyInherited(t *testing.T) {
	want := []string{"client.asked -> server.heard: ask of Ping", "server.told -> client.answered: answer of Ping"}
	for _, exposed := range []string{"Plain", "Der", "Further", "seq", "narrowed"} {
		t.Run(exposed, func(t *testing.T) {
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				occurrence def Plain {
					part client { event occurrence answered; event occurrence asked; }
					part server { event occurrence heard; then event occurrence told; }
					message answer of Ping from server.told to client.answered;
					message ask of Ping from client.asked to server.heard;
				}
				occurrence def Der :> Plain;
				occurrence def Further :> Der { attribute note; }
				occurrence seq : Plain;
				occurrence narrowed :> seq;
				view v : SequenceView { expose `+exposed+`; }
			}`)
			if got := drawnMessages(rendering); !slices.Equal(got, want) || len(rendering.Notices) != 0 {
				t.Errorf("messages = %q, want %q (notices %q)", got, want, rendering.Notices)
			}
			var lifelines []string
			for _, root := range rendering.Roots {
				lifelines = append(lifelines, root.Name)
			}
			if !slices.Equal(lifelines, []string{"client", "server"}) {
				t.Errorf("lifelines = %q, want client and server", lifelines)
			}
		})
	}
}

// An occurrence inheriting no message stays one lifeline: the parts of its type are not its interaction.
func TestSequenceRenderingKeepsAnOccurrenceInheritingNoMessageALifeline(t *testing.T) {
	rendering := renderSource(t, "P::v", `package P {
		private import StandardViewDefinitions::*;
		occurrence def Plain { part client { event occurrence sent; } part server; }
		occurrence seq : Plain;
		view v : SequenceView { expose seq; }
	}`)
	if len(rendering.Roots) != 1 || rendering.Roots[0].Name != "P::seq" {
		t.Errorf("%d roots, the first %q, want the one lifeline seq", len(rendering.Roots), rendering.Roots[0].Name)
	}
}

// An event redefining one that references a message's event (`event occurrence other :>> sent`) references it
// too, as it subsets the one it redefines (KerML 7.3.4.5): the message attaches to it under its new name.
func TestInterconnectionRenderingReadsAMessageEndOfARedefiningEvent(t *testing.T) {
	tests := []struct{ name, redefining, event string }{
		{"renamed", `event occurrence other :>> sent;`, "other"},
		{"renamed twice over", `event occurrence other :>> sent;`, "last"},
		{"under its own name", `event occurrence :>> sent;`, "sent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outer := ""
			if tt.event == "last" {
				outer = `part s0 : Sub { part :>> client { ` + tt.redefining + ` } }`
				tt.redefining = `event occurrence last :>> other;`
			}
			typing := map[bool]string{true: ":> s0", false: ": Sub"}[outer != ""]
			rendering := renderSource(t, "P::v", `package P {
				private import StandardViewDefinitions::*;
				item def Ping;
				part def Sub { part client { event occurrence sent references ping.sourceEvent; } message ping of Ping; }
				`+outer+`
				part def Sys {
					part s1 `+typing+` { part :>> client { `+tt.redefining+` } }
					part server { event occurrence got references s1.ping.targetEvent; }
				}
				view v : InterconnectionView { expose Sys; }
			}`)
			if len(rendering.Edges) != 1 || len(rendering.Notices) != 0 {
				t.Fatalf("edges = %+v, want the one message (notices %q)", rendering.Edges, rendering.Notices)
			}
			parts := rendering.Roots[0].Children
			sent, got := parts[0].Children[0].Children[0], parts[1].Children[0]
			if edge := rendering.Edges[0]; sent.Name != tt.event || edge.From != sent.ID || edge.To != got.ID {
				t.Errorf("message runs %s -> %s, want from %s (%s) to got (%s)", edge.From, edge.To, sent.Name, sent.ID, got.ID)
			}
		})
	}
}
