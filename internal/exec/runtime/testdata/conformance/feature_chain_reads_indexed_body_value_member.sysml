package test {
	private import ScalarValues::*;

	part def Vehicle { part mount; }

	// One value of a feature selected by `#` is a value of that feature, so a
	// chain past the selection reads the members the feature's body declares.
	part vehicle : Vehicle {
		mount = {
			part pin { attribute d : Integer = 3; }
			attribute width : Integer = 2;
		};
	}

	part rig {
		attribute selected : Integer = vehicle.mount#(1).width;
		attribute selectedPart : Integer = vehicle.mount#(1).pin.d;
		attribute unselected : Integer = vehicle.mount.width;
	}
}
