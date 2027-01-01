// A transition's accept names its payload by a short name alone and subsets the event it
// takes: the effect reads the very occurrence sent under that short name, by either spelling.
package test {
	private import ScalarValues::*;

	part def Monitor {
		attribute alert : Integer = 5;
		attribute alarm : Integer = 8;
		attribute level : Integer = 0;

		exhibit state watching {
			entry; then idle;

			state idle;
			transition first idle accept <w> :> alert do assign level := w then alerting;
			state alerting;
			transition first alerting accept <x> subsets alarm do assign level := level + x then cleared;
			state cleared;
		}
	}

	part def Site {
		part monitor : Monitor;

		perform action drive {
			first start;
			then action warn {
				send monitor.alert to monitor;
			}
			then action raise {
				send monitor.alarm to monitor;
			}
			then done;
		}
	}
}
