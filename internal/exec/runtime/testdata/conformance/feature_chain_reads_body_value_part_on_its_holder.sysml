package test {
	private import ScalarValues::*;

	part def Vehicle { attribute offset : Integer default = 4; part mount; }

	// A part a body declares is an occurrence within the object the body's value is
	// read on, so its values read that object's features as it redefines them.
	part def VehicleB :> Vehicle {
		mount = {
			part pin { attribute d : Integer = offset + 1; }
			attribute reach : Integer = offset + 1;
			attribute besidePin : Integer = pin.d;
			part arm { attribute len : Integer = pin.d + 10; }
		};
		part plain { attribute d : Integer = offset + 1; }
	}
	part vehicleB : VehicleB;
	part vehicleC : VehicleB { attribute :>> offset = 20; }

	part rig {
		attribute onDefault : Integer = vehicleB.mount.pin.d;
		attribute onRedefined : Integer = vehicleC.mount.pin.d;
		attribute memberOnRedefined : Integer = vehicleC.mount.reach;
		attribute siblingOnRedefined : Integer = vehicleC.mount.besidePin;
		attribute siblingPartOnDefault : Integer = vehicleB.mount.arm.len;
		attribute siblingPartOnRedefined : Integer = vehicleC.mount.arm.len;
		attribute outsideBody : Integer = vehicleC.plain.d;
	}
}
