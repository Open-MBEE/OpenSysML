//go:build !sysml_lsp_core

package lsp

import (
	"strings"
	"testing"
)

// A flow whose actions and nested actions two performers perform, each in its swimlane, and
// which a third performs whole.
const swimlaneMembersModel = `package Model {
	package Structure {
		private import Behaviour::*;
		part <'SYS'> 'System A' {
			part <'SUB'> 'Subsystem A1' {
				perform 'Action A'::'Action A1';
				perform 'Action A'::'Action A2';
			}
			part 'Actor A1' {
				perform 'Action A'::'Action A3';
			}
			perform 'Action A';
		}
	}
	package Behaviour {
		item def 'Item A';
		action 'Action A' {
			action 'Action A1' {
				action 'Action A1a' accept : 'Item A' via Structure::'System A'.'Subsystem A1'.'Item A';
				action 'Action A1b';
				action 'Action A1c';
				succession first 'Action A1b' then 'Action A1c';
				message item_1 of 'Item A' from 'Action A1a' to 'Action A1b';
			}
			action 'Action A2' {
			}
			first 'Action A1' then 'Action A2';
			first 'Action A2' then 'Action A3';
			action 'Action A3';
		}
		view 'View A' : StandardViewDefinitions::ActionFlowView {
			expose Behaviour::'Action A';
		}
	}
}
`

const swimlaneMembersView = "Model::Behaviour::'View A'"

// A performer owns neither its swimlane's actions nor what they hold, and the flow owns no
// performer: each is placed by its own name, never as a member of the node it is drawn in.
func TestRenderPlacesSwimlaneMembersByTheirOwnNames(t *testing.T) {
	s, docURI := renderServer(t, "lanes.sysml", swimlaneMembersModel)
	drawn := render(t, s, docURI, swimlaneMembersView)
	if lanes := swimlanes(drawn); len(lanes) != 2 {
		t.Fatalf("%d swimlanes, want two", len(lanes))
	}
	const flow = "Model::Behaviour::'Action A'"
	for name, fqn := range map[string]string{
		"'System A'":                "Model::Structure::'System A'",
		"'System A'.'Subsystem A1'": "Model::Structure::'System A'::'Subsystem A1'",
		"'System A'.'Actor A1'":     "Model::Structure::'System A'::'Actor A1'",
		"'Action A1'":               flow + "::'Action A1'",
		"'Action A1a'":              flow + "::'Action A1'::'Action A1a'",
		"'Action A1b'":              flow + "::'Action A1'::'Action A1b'",
		"'Action A1c'":              flow + "::'Action A1'::'Action A1c'",
		"'Action A2'":               flow + "::'Action A2'",
		"'Action A3'":               flow + "::'Action A3'",
	} {
		if n := nodeNamed(t, drawn, name); n.FQN != fqn || n.PlacedAs != nil {
			t.Errorf("%s is named %s and placed as %+v, want %s and by that name", name, n.FQN, n.PlacedAs, fqn)
		}
	}
}

// A drag of an action in a swimlane, or of an action nested in one, writes a Layout about
// the action, which places its node where the text is read anew.
func TestApplyModelEditDragsAnActionInASwimlane(t *testing.T) {
	for _, name := range []string{"'Action A1'", "'Action A1b'", "'Action A3'"} {
		t.Run(name, func(t *testing.T) {
			s, docURI := renderServer(t, "lanes.sysml", swimlaneMembersModel)
			drawn := render(t, s, docURI, swimlaneMembersView)
			dragged := nodeNamed(t, drawn, name)
			out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(dragged, swimlaneMembersView, 77))
			if out.Stale || out.Refused != nil || out.Edit == nil {
				t.Fatalf("result = %+v, want an edit", out)
			}
			applied := applyWorkspaceEdit(t, swimlaneMembersModel, out.Edit, docURI)
			if !strings.Contains(applied, "Layout about "+dragged.FQN+" { x = 77; y = 5; }") {
				t.Errorf("want a Layout about %s in:\n%s", dragged.FQN, applied)
			}
			again, againURI := renderServer(t, "lanes.sysml", applied)
			if x := placedX(nodeNamed(t, render(t, again, againURI, swimlaneMembersView), name)); x != 77 {
				t.Errorf("%s is at x = %v after the drag, want 77", name, x)
			}
		})
	}
}
