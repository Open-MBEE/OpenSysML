// A state's entry and exit behaviors read a loop's named body in `until`: a step of a
// body stating its flow, a step of one that states none, and a feature the body declares.
package test {
	private import ScalarValues::*;

	state def Machine {
		attribute level : Integer = 0;
		attribute metered : Integer = 0;
		attribute ticks : Integer = 0;

		entry; then running;

		state running {
			entry action {
				loop action charging {
					assign level := level + 1;
					then action meter { out v : Integer = level; }
				} until charging.meter.v >= 4;
			}
			exit action {
				loop action metering {
					action meter {
						assign metered := metered + 1;
						out v : Integer = metered;
					}
				} until metering.meter.v >= 2;
				loop action ticking {
					attribute doubled : Integer := 0;
					first start;
					then assign ticks := ticks + 1;
					then assign doubled := ticks * 2;
				} until ticking.doubled >= 6;
			}
		}
		succession first running then done;
	}
}
