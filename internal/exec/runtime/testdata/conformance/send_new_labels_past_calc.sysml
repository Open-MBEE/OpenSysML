// A constructor's positional arguments bind the public features of the type in
// order (KerML 8.3.4.8.3), and a calc written between two attributes is one: it
// holds a position no value binds, so the attributes around it are bound by label.
package test {
	private import ScalarValues::*;

	item def Frame {
		attribute x : Integer;
		calc doubled { x * 2 }
		attribute y : Integer;
	}

	port def Link;

	part def Probe {
		port link : Link;

		exhibit state beacon {
			entry; then sending;

			state sending {
				entry action downlink {
					send new Frame(x = 1, y = 7) via link;
				}
			}
		}
	}

	part def Station {
		port dish : Link;
		attribute packed : Integer = 0;

		exhibit state listen {
			entry; then standingBy;

			state standingBy;

			state logged;

			transition first standingBy
				accept f : Frame via dish
				do assign packed := f.x + 10 * f.y
				then logged;
		}
	}

	part def Site {
		part probe : Probe;
		part station : Station;

		connect probe.link to station.dish;
	}

	part site : Site;
}
