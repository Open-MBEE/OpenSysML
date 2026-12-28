package test {
	private import ScalarValues::*;

	// A flow connecting no ends is the occurrence the `then` sequences from
	// (SysML v2 7.17.4): a step that does nothing, and the next one follows it.
	action run {
		attribute log : Integer = 0;

		flow f;
		then action b { assign log := log * 10 + 2; }
	}
}
