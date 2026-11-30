// An assignment ends in an action body (SysML.xtext AssignmentNode), bare or
// written on an action usage; the body declares the assignment's own members.
package AssignmentBodies {
	part def Tank {
		attribute level : ScalarValues::Integer;
	}

	part tank : Tank;

	action fill {
		assign tank.level := 1 {
			doc /* The first fill. */
		}
		action top assign tank.level := 2 {
			action settle;
		}
		assign tank.level := 3 { }
		assign tank.level := 4;
		// The value is an expression, a feature chain included; the body follows it.
		assign tank.level := tank.level { }
		assign tank.level := tank.level + 1 { }
	}
}
