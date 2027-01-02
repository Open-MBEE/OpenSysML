// A loop's `until` reads the features and the nodes of its named body by the body's
// name, as the iteration just run left them, past same-named ones around the loop.
package test {
	private import ScalarValues::*;

	action charger {
		out attribute passes : Integer := 0;
		out attribute metered : Integer := 0;
		out attribute rounds : Integer := 0;
		out attribute laps : Integer := 0;
		out attribute seen : Integer := 0;

		first start;

		then action monitor { out charge : Integer = 1000; }

		// The one step of the body, read through the body rather than the step before the loop.
		then loop action charging {
			action monitor {
				assign passes := passes + 1;
				out charge : Integer = 50 * passes;
			}
		} until charging.monitor.charge >= 150;

		// A body stating its own successions, its feature and its step both read.
		then loop action metering {
			attribute level : Integer := 0;
			first start;
			then assign metered := metered + 1;
			then assign level := metered * 2;
			then action probe { out reading : Integer = level; }
		} until metering.level >= 4 and metering.probe.reading >= 4;

		// A nested loop's condition reads its own body and the one around it.
		then loop action outer {
			attribute round : Integer := 0;
			first start;
			then assign rounds := rounds + 1;
			then assign round := rounds;
			then loop action inner {
				attribute lap : Integer := 0;
				first start;
				then assign laps := laps + 1;
				then assign lap := laps;
			} until inner.lap >= outer.round * 2;
		} until outer.round >= 3;

		// A statement of a body reads the step before it, by its name or through the body.
		then if true action branch {
			action step { out v : Integer = 3; }
			assign seen := step.v + branch.step.v;
		}

		then done;
	}
}
