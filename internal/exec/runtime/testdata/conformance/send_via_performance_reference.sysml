// A state definition nested in a part definition cannot name the part's port by
// bare name, so it declares `ref part owner : Unit` and the exhibit binds it
// (`ref part redefines owner = this`). The machine's `send … via owner.ctl`
// leaves the port of the unit `owner` holds and crosses the connection on it,
// and the hub's `accept … via owner.inp` receives at the port of its own.
package test {
	private import ScalarValues::*;
	item def Cmd;
	port def Cp { out item cmd : Cmd; }

	part def Unit {
		port ctl : Cp;
		state def Machine {
			ref part owner : Unit;
			entry; then idle;
			state idle;
			state sent;
			transition first idle
				do send new Cmd() via owner.ctl
				then sent;
		}
		exhibit state m : Machine { ref part redefines owner = this; }
	}

	part def Hub {
		port inp : ~Cp;
		state def Counter {
			ref part owner : Hub;
			attribute heard : Integer = 0;
			entry; then waiting;
			state waiting;
			state counted;
			transition first waiting accept Cmd via owner.inp
				do assign heard := heard + 1
				then counted;
		}
		exhibit state n : Counter { ref part redefines owner = this; }
	}

	part def Bench {
		part r : Hub;
		part u : Unit;
		connect u.ctl to r.inp;
	}
}
