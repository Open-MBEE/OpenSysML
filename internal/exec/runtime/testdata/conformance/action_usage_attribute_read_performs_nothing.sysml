package test {
	private import ScalarValues::*;

	action def Initial { attribute x : Integer := 0; assign x := 3; }
	action def Bound { attribute x : Integer = 0; assign x := 3; }

	// Reading a feature of an action usage reads what the model binds to it: the
	// read performs nothing, so no assignment of the body has written it.
	part rig {
		action initial : Initial;
		action bound : Bound;

		attribute fromInitial : Integer = initial.x;
		attribute fromBound : Integer = bound.x;
	}
}
