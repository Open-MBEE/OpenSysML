// A transition's effect assignment ends in an action body too (SysML 8.2.2.18.3
// TransitionAssignmentActionUsage); the `{` after the value opens the assignment's
// body, and the transition goes on to its `then` and its own terminator or body.
package AssignmentBodyEffects {
	state def Machine {
		attribute level : ScalarValues::Integer;

		state idle;
		state ready;

		transition first idle do assign level := 1 { } then ready;
		transition first ready do assign level := 2 {
			doc /* Back to rest. */
		} then idle;
		transition first idle do assign level := 3 {
			action settle;
		} then ready {
			doc /* The transition's own body. */
		}
		transition first ready do assign level := 4 then idle;
	}
}
