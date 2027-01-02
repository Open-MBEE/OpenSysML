// The one step of the analysis performs an action whose two writes no succession orders:
// the invocation is evaluated in one piece, the writes in either order.
package test {
	private import ScalarValues::*;

	action def Race {
		out n : Integer default = 0;
		action x { assign n := 1; }
		action y { assign n := 2; }
	}

	analysis def An {
		return : Integer;
		action race : Race;
		race.n
	}

	action def Use {
		out attribute r : Integer := 0;
		assign r := An();
	}
}
