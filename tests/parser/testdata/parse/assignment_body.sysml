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
		// A name ending the value is not invoked with the body: the body's `in` is the assignment's parameter.
		assign tank.level := tank.level {
			in item sample;
		}
		assign tank.level := tank.level + tank.level {
			in item sample;
		}
		action named assign tank.level := tank.level {
			in item sample;
		}
		// A body that yields a result is the argument its name is invoked with, in a conditional too.
		assign tank.level := pick { in i : ScalarValues::Integer; i };
		assign tank.level := if tank.level > 0 ? pick { in i : ScalarValues::Integer; i } else 0;
		assign tank.level := pick { in i : ScalarValues::Integer; i } {
			doc /* The assignment's own body. */
		}
		// A body that ends in documentation or a member yields no result, so it is the assignment's.
		assign tank.level := tank.level { in item sample; doc /* The assignment's own body. */ }
		assign tank.level := tank.level { in item sample; action log { action write; } }
		assign tank.level := pick { in i : ScalarValues::Integer; pick { in j : ScalarValues::Integer; j } };
		// The value goes on after a body with no result, so that body is the invocation's.
		assign tank.level := pick { in i : ScalarValues::Integer; };
		assign tank.level := if tank.level > 0 ? pick { in i : ScalarValues::Integer; } else 0;
	}
}
