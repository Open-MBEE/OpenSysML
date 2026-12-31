package test {
	private import ScalarValues::*;

	part def Vehicle { part mount; }

	// A member of a nested body is another feature than its namesake in the body
	// around it, so the outer one's value may read it: no feature depends on itself.
	part vehicle : Vehicle {
		mount = {
			attribute width : Integer = inner.total + 1;
			attribute inner = { attribute width : Integer = 5; attribute total : Integer = width; };
		};
	}

	part rig {
		attribute outer : Integer = vehicle.mount.width;
		attribute nested : Integer = vehicle.mount.inner.total;
	}
}
