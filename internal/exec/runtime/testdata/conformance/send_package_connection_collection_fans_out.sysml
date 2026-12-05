// A connection a package declares reaches every object of a receiving usage it declares of
// several, as a part's own connection to its collection does: one send, one message per member.
package test {
	private import ScalarValues::*;

	item def Ping;

	port def Wire {
		in item request : Ping;
	}

	part systems [2] {
		port inp : Wire;

		exhibit state m {
			attribute heard : Integer = 0;
			entry; then waiting;

			state waiting;

			state counted;

			transition first waiting
				accept Ping via inp
				do assign heard := heard + 1
				then counted;
		}
	}

	part operator {
		port outp : ~Wire;
		attribute delivered : Integer[*] nonunique = systems.m.heard;

		perform action go {
			first start;
			then action p send new Ping() via outp;
			then done;
		}
	}

	interface link connect operator.outp to systems.inp;
}
