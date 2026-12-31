package test {
	private import ScalarValues::*;

	part def Vehicle { part mount; }

	// A feature valued with a body holds the body's Evaluation, whose public
	// members a chain through the feature reads.
	part vehicle : Vehicle {
		attribute offset : Integer = 4;
		mount = {
			part pin { attribute d : Integer = 3; }
			attribute width : Integer = 2;
			attribute reach : Integer = width + offset;
			attribute open : Integer;
			private attribute hidden : Integer = 1;
		};
		viaOther = mount;
	}

	part rig {
		attribute direct : Integer = vehicle.mount.pin.d;
		attribute valued : Integer = vehicle.mount.width;
		attribute fromEnclosing : Integer = vehicle.mount.reach;
		attribute throughOther : Integer = vehicle.viaOther.pin.d;
		attribute unvalued : Integer = vehicle.mount.open;
	}
}
