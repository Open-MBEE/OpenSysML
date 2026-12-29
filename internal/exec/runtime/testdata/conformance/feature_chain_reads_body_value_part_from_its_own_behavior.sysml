package test {
	private import ScalarValues::*;

	part def Vehicle { part mount; }

	// A part a body declares is made once: a behavior it starts reads it through the
	// body as the object being made, which is no feature value depending on itself.
	part vehicle : Vehicle {
		mount = {
			part pin {
				attribute d : Integer = 3;
				attribute seen : Integer := 0;
				perform action go { assign seen := vehicle.mount.pin.d; }
			}
		};
	}

	part rig {
		attribute throughBody : Integer = vehicle.mount.pin.seen;
	}
}
