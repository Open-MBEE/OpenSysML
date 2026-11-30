package passes

import "testing"

// A send or assignment body is an action's, bare or written on an action usage or a transition's
// effect, so a succession written in it reaches the members declared beside it.
func TestSuccessionBetweenMembersOfASendOrAssignmentBody(t *testing.T) {
	src := `package R {
	part def P;
	part def S;
	action def A {
		in part t : P;
		attribute x : ScalarValues::Integer;
		assign x := 3 { action a; action c; fork f; first a then f; first f then c; }
		send new S() to t { action a; action c; fork f; first a then f; first f then c; }
		action q assign x := 3 { action a; action c; first a then c; }
		action r send new S() to t { action a; action c; first a then c; }
		state def St {
			state s1;
			state s2;
			transition first s1 do assign x := 4 { action a; action c; first a then c; } then s2;
		}
	}
}`
	if errs := w8cLibraryErrorsIn(t, "t.sysml", src); len(errs) != 0 {
		t.Errorf("got errors %q, want none", errs)
	}
}

// A comment between an action usage's name and the statement it is written as leaves the statement
// that usage's own, so a send's payload still names the parameter the body declares.
func TestCommentBeforeAnActionNodeStatement(t *testing.T) {
	src := `package R {
	part def P;
	attribute def Sig { attribute v : ScalarValues::Integer; }
	action def A {
		in part tgt : P;
		attribute x : ScalarValues::Integer;
		action s1 /* note */ send p to tgt { in p : Sig; }
		action s2
			// note
			send p to tgt { in p : Sig; }
		action s3 /* note */ assign x := 1 { action a; action c; first a then c; }
	}
}`
	if errs := w8cLibraryErrorsIn(t, "t.sysml", src); len(errs) != 0 {
		t.Errorf("got errors %q, want none", errs)
	}
}
