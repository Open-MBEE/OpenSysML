// A step of the analysis performs an action whose two writes no succession orders while
// another step of the analysis is able to act: the writes are made in either order.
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
		action other;
		race.n
	}

	action def Use {
		out attribute r : Integer := 0;
		assign r := An();
	}
}
