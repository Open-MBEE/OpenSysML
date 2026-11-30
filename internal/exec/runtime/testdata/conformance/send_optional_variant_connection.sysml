// Selecting a variant picks the connection usage it declares, and nothing binds that
// usage: one whose multiplicity admits none holds no connector, so the object selecting
// it sends over a port joined to nothing, while the object selecting the variant that
// must hold one is routed over it (SysML v2 §7.20, KerML §7.4.12).
package OptionalVariantRouting {
	item def Ping;

	port def PingPort {
		in item ping : Ping;
	}

	part def Router {
		port outPort : PingPort;
		port inPort : PingPort;
		port bypass : PingPort;

		variation interface link {
			variant interface direct [0..*] connect outPort to inPort;
			variant interface indirect connect outPort to bypass;
		}

		state Route {
			entry; then start;
			state start;

			state sending {
				entry send new Ping() via outPort;
			}
			state arrived;
			state diverted;

			succession first start then sending;

			transition first sending
				accept Ping via inPort
				then arrived;

			transition first sending
				accept Ping via bypass
				then diverted;
		}
	}

	part alpha : Router {
		ref :>> link = link::direct;
	}

	part beta : Router {
		ref :>> link = link::indirect;
	}
}
