// A variant selected with no selecting object applies to the variation declaring it:
// Config::link shares only its name and a variant's name with Route::link, so the send is unroutable.
package Demo {
	item def Ping;
	port def PingPort { in item ping : Ping; }

	package Other {
		variation attribute def LinkKind {
			variant attribute direct;
			variant attribute indirect;
		}
	}
	package Config {
		attribute link : Other::LinkKind = Other::LinkKind::direct;
	}

	state def Route {
		port outPort : PingPort;
		port inPort : PingPort;
		port bypass : PingPort;

		variation interface link {
			variant interface direct connect outPort to inPort;
			variant interface indirect connect outPort to bypass;
		}

		entry; then begin;
		state begin;
		state sending { entry send new Ping() via outPort; }
		state arrived;
		state diverted;
		transition first begin if Config::link == Other::LinkKind::direct then sending;
		transition first sending accept Ping via inPort then arrived;
		transition first sending accept Ping via bypass then diverted;
	}
}
