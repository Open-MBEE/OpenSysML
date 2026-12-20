// Selecting a variant realizes the connection usage it declares, so each object routes over
// the variant it selected whatever multiplicity that declares, and over no variant it did
// not select (SysML v2 §7.20).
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
