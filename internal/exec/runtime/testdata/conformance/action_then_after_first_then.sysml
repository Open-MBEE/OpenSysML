// `first c then j;` is a succession, not an occurrence, so the `then` after it runs
// from `j`, the nearest occurrence before it (SysML v2 §7.17.4, §7.13.5).
package test {
	private import ScalarValues::*;

	action run {
		out attribute log : Integer := 0;
		first start;
		then action c { assign log := log * 10 + 1; }
		action j { assign log := log * 10 + 2; }
		first c then j;
		then action d { assign log := log * 10 + 3; }
	}
}
