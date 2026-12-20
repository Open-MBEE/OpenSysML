// Nothing selects a variant of Route::link, which no object owns, so neither variant's
// connection is realized and the send is unroutable.
package Demo {
	item def Ping;
	port def PingPort { in item ping : Ping; }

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
		succession first begin then sending;
		transition first sending accept Ping via inPort then arrived;
		transition first sending accept Ping via bypass then diverted;
	}
}
